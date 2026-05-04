package jobs

import (
	"context"
	"log"

	"kubeintel/internal/db"
	"kubeintel/internal/prometheus"
)

type ClusterJob struct {
	Client *prometheus.Client
	Repo   *db.ClusterRepo
}

func (j *ClusterJob) Run(ctx context.Context) error {
	query := `count by (cloud, cluster, account_id, provider_id,region,environment) (kube_node_info)`

	results, err := j.Client.Query(ctx, query)
	if err != nil {
		return err
	}

	clusterMap := make(map[string]db.ClusterInput)

	for _, r := range results {
		m := r.Metric

		cluster := m["cluster"]
		provider := m["cloud"]

		if cluster == "" || provider == "" {
			continue
		}

		_, accountID, ok := ExtractAccount(m)
		if !ok {
			continue
		}

		key := cluster

		clusterMap[key] = db.ClusterInput{
			Name:        cluster,
			Provider:    provider,
			AccountID:   accountID,
			Region:      m["region"],
			Environment: m["environment"],
		}
	}

	log.Println("Clusters extracted:", len(clusterMap))

	for _, c := range clusterMap {
		if err := j.Repo.Upsert(ctx, c); err != nil {
			return err
		}
	}

	return nil
}
