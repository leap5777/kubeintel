package jobs

import (
	"context"
	"log"
	"time"

	"kubeintel/internal/db"
	"kubeintel/internal/prometheus"
)

type NamespaceJob struct {
	Client      *prometheus.Client
	Repo        *db.NamespaceRepo
	ClusterRepo *db.ClusterRepo
	Start       time.Time
	End         time.Time
	ClusterName string // fallback for single-cluster sources
}

func (j *NamespaceJob) Run(ctx context.Context) error {
	if ok, err := j.Repo.HasAnyData(ctx); err == nil && ok {
		log.Println("namespaces: data exists, skipping")
		return nil
	}
	results, err := j.Client.QueryRange(ctx,
		`count by (cluster, namespace, cloud) (kube_pod_info)`,
		j.Start, j.End, "1h")
	if err != nil {
		return err
	}

	clusterMap, err := j.ClusterRepo.GetClusterMap(ctx)
	if err != nil {
		return err
	}

	namespaceMap := make(map[string]db.NamespaceInput)
	for _, r := range results {
		m := r.Metric
		cluster := clusterLabel(m, j.ClusterName)
		namespace := m["namespace"]
		if cluster == "" || namespace == "" {
			continue
		}
		clusterID, ok := clusterMap[cluster]
		if !ok {
			continue
		}
		namespaceMap[cluster+":"+namespace] = db.NamespaceInput{
			ClusterId: clusterID,
			Name:      namespace,
		}
	}

	log.Printf("namespaces extracted: %d", len(namespaceMap))
	for _, ns := range namespaceMap {
		if err := j.Repo.Upsert(ctx, ns); err != nil {
			return err
		}
	}
	return nil
}
