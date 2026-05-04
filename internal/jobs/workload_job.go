package jobs

import (
	"context"
	"log"

	"kubeintel/internal/db"
	"kubeintel/internal/prometheus"
)

type WorkloadJob struct {
	Client        *prometheus.Client
	Repo          *db.WorkloadRepo
	NamespaceRepo *db.NamespaceRepo
}

func (j *WorkloadJob) Run(ctx context.Context) error {
	query := `count by (cluster, namespace, pod) (kube_pod_info)`

	results, err := j.Client.Query(ctx, query)
	if err != nil {
		return err
	}

	workloadMap := make(map[string]db.WorkloadInput)

	namespaceMap, err := j.NamespaceRepo.GetNamespaceMap(ctx)
	if err != nil {
		return err
	}

	for _, r := range results {
		m := r.Metric

		cluster := m["cluster"]
		namespace := m["namespace"]
		pod := m["pod"]

		if cluster == "" || namespace == "" || pod == "" {
			continue
		}

		key := cluster + ":" + namespace + ":" + pod

		namespaceId, ok := namespaceMap[cluster+":"+namespace]
		if !ok {
			continue
		}

		workloadMap[key] = db.WorkloadInput{
			NamespaceId: namespaceId,
			Name:        pod,
		}
	}

	log.Println("Workloads extracted:", len(workloadMap))

	for _, w := range workloadMap {
		if err := j.Repo.Upsert(ctx, w); err != nil {
			return err
		}
	}

	return nil
}
