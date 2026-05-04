package jobs

import (
	"context"
	"log"

	"kubeintel/internal/db"
	"kubeintel/internal/prometheus"
)

type NamespaceJob struct {
	Client      *prometheus.Client
	Repo        *db.NamespaceRepo
	ClusterRepo *db.ClusterRepo
}

func (j *NamespaceJob) Run(ctx context.Context) error {
	query := `count by (cluster, namespace, cloud) (kube_pod_info)`

	results, err := j.Client.Query(ctx, query)
	if err != nil {
		return err
	}

	namespaceMap := make(map[string]db.NamespaceInput)

	clusterMap, err := j.ClusterRepo.GetClusterMap(ctx)
	if err != nil {
		return err
	}

	for _, r := range results {
		m := r.Metric

		cluster := m["cluster"]
		namespace := m["namespace"]

		if cluster == "" || namespace == "" {
			continue
		}

		key := cluster + ":" + namespace

		clusterId, ok := clusterMap[cluster]
		if !ok {
			continue
		}

		namespaceMap[key] = db.NamespaceInput{
			ClusterId: clusterId,
			Name:      namespace,
		}
	}

	log.Println("Namespaces extracted:", len(namespaceMap))

	for _, ns := range namespaceMap {
		if err := j.Repo.Upsert(ctx, ns); err != nil {
			return err
		}
	}

	return nil
}
