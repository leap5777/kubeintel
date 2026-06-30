package jobs

import (
	"context"
	"log"
	"time"

	"kubeintel/internal/db"
	"kubeintel/internal/prometheus"
)

type ClusterJob struct {
	Client           *prometheus.Client
	Repo             *db.ClusterRepo
	Start            time.Time
	End              time.Time
	ClusterName      string // fallback for single-cluster sources
	FallbackProvider string // detected cloud provider
	FallbackRegion   string // detected region
	FallbackAccount  string // synthesised account id (provider-region)
}

func (j *ClusterJob) Run(ctx context.Context) error {
	if ok, err := j.Repo.HasAnyData(ctx); err == nil && ok {
		log.Println("clusters: data exists, skipping")
		return nil
	}
	results, err := j.Client.QueryRange(ctx,
		`count by (cloud, cluster, account_id, provider_id, region, environment) (kube_node_info)`,
		j.Start, j.End, "1h")
	if err != nil {
		return err
	}

	clusterMap := make(map[string]db.ClusterInput)
	for _, r := range results {
		m := r.Metric
		cluster := clusterLabel(m, j.ClusterName)
		if cluster == "" {
			continue
		}

		// Derive provider: metric label → provider_id parse → detected fallback.
		provider, accountID, _ := ExtractAccount(m)
		if provider == "" {
			provider = j.FallbackProvider
		}
		if accountID == "" {
			accountID = j.FallbackAccount
		}
		if provider == "" {
			continue
		}

		region := m["region"]
		if region == "" {
			region = j.FallbackRegion
		}

		clusterMap[cluster] = db.ClusterInput{
			Name:        cluster,
			Provider:    provider,
			AccountID:   accountID,
			Region:      region,
			Environment: m["environment"],
		}
	}

	log.Printf("clusters extracted: %d", len(clusterMap))
	for _, c := range clusterMap {
		if err := j.Repo.Upsert(ctx, c); err != nil {
			return err
		}
	}
	return nil
}
