package jobs

import (
	"context"
	"log"

	"kubeintel/internal/db"
	"kubeintel/internal/prometheus"
)

type NodeJob struct {
	Client      *prometheus.Client
	Repo        *db.NodeRepo
	ClusterRepo *db.ClusterRepo
}

func (j *NodeJob) Run(ctx context.Context) error {
	query := `kube_node_info`

	results, err := j.Client.Query(ctx, query)
	if err != nil {
		return err
	}

	nodeMap := make(map[string]db.NodeInput)

	clusterMap, err := j.ClusterRepo.GetClusterMap(ctx)
	if err != nil {
		return err
	}

	for _, r := range results {
		m := r.Metric

		cluster := m["cluster"]
		node := m["node"]
		provider := m["cloud"]

		if cluster == "" || node == "" || provider == "" {
			continue
		}

		clusterId, ok := clusterMap[cluster]
		if !ok {
			continue
		}

		key := cluster + ":" + node

		nodeMap[key] = db.NodeInput{
			ClusterId: clusterId,
			Name:      node,
		}
	}

	log.Println("Nodes extracted:", len(nodeMap))

	for _, n := range nodeMap {
		if err := j.Repo.Upsert(ctx, n); err != nil {
			return err
		}
	}

	return nil
}
