package jobs

import (
	"context"
	"log"
	"time"

	"kubeintel/internal/db"
	"kubeintel/internal/prometheus"
)

type NodeJob struct {
	Client      *prometheus.Client
	Repo        *db.NodeRepo
	ClusterRepo *db.ClusterRepo
	Start       time.Time
	End         time.Time
	ClusterName string // fallback for single-cluster sources
}

func (j *NodeJob) Run(ctx context.Context) error {
	if ok, err := j.Repo.HasAnyData(ctx); err == nil && ok {
		log.Println("nodes: data exists, skipping")
		return nil
	}
	results, err := j.Client.QueryRange(ctx,
		`kube_node_info`,
		j.Start, j.End, "1h")
	if err != nil {
		return err
	}

	clusterMap, err := j.ClusterRepo.GetClusterMap(ctx)
	if err != nil {
		return err
	}

	nodeMap := make(map[string]db.NodeInput)
	for _, r := range results {
		m := r.Metric
		cluster := clusterLabel(m, j.ClusterName)
		node := m["node"]
		if cluster == "" || node == "" {
			continue
		}
		clusterID, ok := clusterMap[cluster]
		if !ok {
			continue
		}
		nodeMap[cluster+":"+node] = db.NodeInput{
			ClusterId: clusterID,
			Name:      node,
		}
	}

	log.Printf("nodes extracted: %d", len(nodeMap))
	for _, n := range nodeMap {
		if err := j.Repo.Upsert(ctx, n); err != nil {
			return err
		}
	}
	return nil
}
