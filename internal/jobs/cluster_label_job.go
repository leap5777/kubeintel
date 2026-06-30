package jobs

import (
	"context"
	"log"
	"time"

	"kubeintel/internal/db"
	"kubeintel/internal/prometheus"
)

// ClusterLabelJob derives cluster-level topology metadata (region, cloud provider,
// node count) from kube_node_labels and writes one row per cluster per day to
// cluster_labels. This is reference data for the cost engine.
type ClusterLabelJob struct {
	Client      *prometheus.Client
	Repo        *db.ClusterLabelRepo
	ClusterRepo *db.ClusterRepo
	NodeRepo    *db.NodeRepo
	Start       time.Time
	End         time.Time
	ClusterName string
	// Detected values from the source — used as fallback when metric labels are absent
	FallbackRegion        string
	FallbackCloudProvider string
}

func (j *ClusterLabelJob) Run(ctx context.Context) error {
	clusterMap, err := j.ClusterRepo.GetClusterMap(ctx)
	if err != nil {
		return err
	}
	clusterID, ok := clusterMap[j.ClusterName]
	if !ok && j.ClusterName != "" {
		log.Printf("warn: cluster_labels: cluster %q not found in DB", j.ClusterName)
		return nil
	}
	if clusterID == "" {
		for _, id := range clusterMap {
			clusterID = id
			break
		}
	}

	date := time.Date(j.Start.Year(), j.Start.Month(), j.Start.Day(), 0, 0, 0, 0, time.UTC)

	if ok, err := j.Repo.ExistsForDate(ctx, clusterID, date); err == nil && ok {
		log.Printf("cluster_labels: data exists for %s, skipping", date.Format("2006-01-02"))
		return nil
	}

	// Query topology labels from nodes to derive cluster-level region + provider
	results, err := j.Client.QueryRange(ctx,
		`kube_node_labels`,
		j.Start, j.End, "1h")
	if err != nil {
		return err
	}

	region := j.FallbackRegion
	provider := j.FallbackCloudProvider
	nodeNames := make(map[string]struct{})

	for _, r := range results {
		m := r.Metric
		node := m["node"]
		if node == "" {
			continue
		}
		nodeNames[node] = struct{}{}

		if r := m["label_topology_kubernetes_io_region"]; r != "" && region == "" {
			region = r
		}
		if p := m["label_eks_amazonaws_com_capacity_type"]; p != "" && provider == "" {
			provider = "aws"
		}
		if p := m["label_cloud_google_com_gke_nodepool"]; p != "" && provider == "" {
			provider = "gcp"
		}
	}

	// Node count: cross-check with DB to get accurate number
	var nodeCount int
	if j.ClusterName != "" {
		nodeMap, err := j.NodeRepo.GetNodeMapByClusterName(ctx, j.ClusterName)
		if err == nil {
			nodeCount = len(nodeMap)
		}
	}
	if nodeCount == 0 {
		nodeCount = len(nodeNames)
	}

	if err := j.Repo.Upsert(ctx, db.ClusterLabelInput{
		ClusterID:     clusterID,
		Date:          date,
		Region:        region,
		CloudProvider: provider,
		NodeCount:     nodeCount,
	}); err != nil {
		return err
	}

	log.Printf("cluster_labels upserted: cluster=%s region=%s provider=%s nodes=%d",
		j.ClusterName, region, provider, nodeCount)
	return nil
}
