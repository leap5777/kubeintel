package jobs

import (
	"context"
	"log"
	"time"

	"kubeintel/internal/db"
	"kubeintel/internal/prometheus"
)

type CloudAccountJob struct {
	Client           *prometheus.Client
	Repo             *db.CloudAccountRepo
	Start            time.Time
	End              time.Time
	ClusterName      string
	FallbackProvider string // detected cloud provider (e.g. "aws")
	FallbackRegion   string // detected region used to build a synthetic account id
}

func (j *CloudAccountJob) Run(ctx context.Context) error {
	if ok, err := j.Repo.HasAnyData(ctx); err == nil && ok {
		log.Println("cloud_accounts: data exists, skipping")
		return nil
	}
	results, err := j.Client.QueryRange(ctx,
		`count by (cloud, account_id, provider_id) (kube_node_info)`,
		j.Start, j.End, "1h")
	if err != nil {
		return err
	}

	accountsMap := make(map[string]db.CloudAccount)
	for _, r := range results {
		provider, accountID, ok := ExtractAccount(r.Metric)
		if !ok {
			continue
		}
		// Standard kube-state-metrics often omits account_id in provider_id;
		// fall back to a synthetic identifier so the entity chain is not broken.
		if accountID == "" {
			if j.FallbackProvider != "" {
				provider = j.FallbackProvider
			}
			accountID = j.FallbackRegion
			if accountID == "" {
				accountID = "unknown"
			}
		}
		key := provider + ":" + accountID
		accountsMap[key] = db.CloudAccount{
			Provider:  provider,
			AccountID: accountID,
			Name:      provider + "-" + accountID,
		}
	}

	// If Prometheus returned no provider_id rows at all, synthesise one entry
	// from detected endpoint info so downstream jobs have a cloud_account to join.
	if len(accountsMap) == 0 && j.FallbackProvider != "" {
		provider := j.FallbackProvider
		accountID := j.FallbackRegion
		if accountID == "" {
			accountID = "unknown"
		}
		key := provider + ":" + accountID
		accountsMap[key] = db.CloudAccount{
			Provider:  provider,
			AccountID: accountID,
			Name:      provider + "-" + accountID,
		}
		log.Printf("cloud_accounts: no provider_id in metrics, synthesised account from detected info: %s", key)
	}

	log.Printf("cloud accounts extracted: %d", len(accountsMap))
	for _, acc := range accountsMap {
		if err := j.Repo.Upsert(ctx, acc); err != nil {
			return err
		}
	}
	return nil
}

func extract(results []prometheus.Result) []db.CloudAccount {
	accountsMap := make(map[string]db.CloudAccount)
	for _, r := range results {
		provider, accountID, ok := ExtractAccount(r.Metric)
		if !ok {
			continue
		}
		key := provider + ":" + accountID
		accountsMap[key] = db.CloudAccount{
			Provider:  provider,
			AccountID: accountID,
			Name:      provider + "-" + accountID,
		}
	}
	var accounts []db.CloudAccount
	for _, acc := range accountsMap {
		accounts = append(accounts, acc)
	}
	return accounts
}
