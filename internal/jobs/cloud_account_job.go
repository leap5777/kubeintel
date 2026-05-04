package jobs

import (
	"context"
	"log"

	"kubeintel/internal/db"
	"kubeintel/internal/prometheus"
)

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

// func (j *CloudAccountJob) ExtractAccount(metric map[string]string) (string, string, bool) {
// 	cloud := metric["cloud"]

// 	switch cloud {

// 	case "aws":
// 		accountID := metric["account_id"]
// 		if accountID == "" {
// 			return "", "", false
// 		}
// 		return "aws", accountID, true

// 	case "azure":
// 		providerID := metric["provider_id"]
// 		if providerID == "" {
// 			return "", "", false
// 		}

// 		// extract subscription id
// 		re := regexp.MustCompile(`/subscriptions/([^/]+)`)
// 		match := re.FindStringSubmatch(providerID)

// 		if len(match) < 2 {
// 			return "", "", false
// 		}

// 		return "azure", match[1], true
// 	}

// 	return "", "", false
// }

type CloudAccountJob struct {
	Client *prometheus.Client
	Repo   *db.CloudAccountRepo
}

func (j *CloudAccountJob) Run(ctx context.Context) error {
	query := `count by (cloud, account_id, provider_id) (kube_node_info)`

	results, err := j.Client.Query(ctx, query)
	if err != nil {
		return err
	}

	accounts := extract(results)

	log.Println("RAW results count:", len(results))
	log.Println("Extracted accounts:", len(accounts))

	for _, acc := range accounts {
		if err := j.Repo.Upsert(ctx, acc); err != nil {
			return err
		}
	}

	return nil
}
