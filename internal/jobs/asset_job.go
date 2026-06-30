package jobs

import (
	"context"
	"log"

	"kubeintel/internal/db"
	"kubeintel/internal/prometheus"
)

type AssetJob struct {
	Client      *prometheus.Client
	Repo        *db.AssetRepo
	ClusterRepo *db.ClusterRepo
}

func (j *AssetJob) Run(ctx context.Context) error {

	// query := `kube_node_info`

	// results, err := j.Client.Query(ctx, query)
	// if err != nil {
	// 	return err
	// }

	// clusterMap, err := j.ClusterRepo.GetClusterMap(ctx)
	// if err != nil {
	// 	return err
	// }

	// assetMap := make(map[string]db.AssetInput)

	// for _, r := range results {
	// 	m := r.Metric

	// 	cluster := m["cluster"]
	// 	node := m["node"]
	// 	providerID := m["provider_id"]

	// 	if cluster == "" || node == "" || providerID == "" {
	// 		continue
	// 	}

	// 	clusterID, ok := clusterMap[cluster]
	// 	if !ok {
	// 		continue
	// 	}

	// 	externalID := extractExternalID(providerID)
	// 	if externalID == "" {
	// 		continue
	// 	}

	// 	key := cluster + ":" + externalID

	// 	assetMap[key] = db.AssetInput{
	// 		ClusterID:  clusterID,
	// 		Type:       "compute",
	// 		Name:       node,
	// 		ExternalID: externalID,
	// 		ProviderID: providerID,
	// 	}
	// }

	log.Println("Assets extracted:", 0) // len(assetMap))

	// for _, a := range assetMap {
	// 	if err := j.Repo.Upsert(ctx, a); err != nil {
	// 		return err
	// 	}
	// }

	return nil
}
