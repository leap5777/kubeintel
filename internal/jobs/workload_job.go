package jobs

import (
	"context"
	"log"
	"time"

	"kubeintel/internal/db"
	"kubeintel/internal/prometheus"
)

type WorkloadJob struct {
	Client        *prometheus.Client
	Repo          *db.WorkloadRepo
	NamespaceRepo *db.NamespaceRepo
	Start         time.Time
	End           time.Time
	ClusterName   string // fallback for single-cluster sources
}

func (j *WorkloadJob) Run(ctx context.Context) error {
	if ok, err := j.Repo.HasAnyData(ctx); err == nil && ok {
		log.Println("workloads: data exists, skipping")
		return nil
	}
	results, err := j.Client.QueryRange(ctx,
		`count by (cluster, namespace, pod) (kube_pod_info)`,
		j.Start, j.End, "1h")
	if err != nil {
		return err
	}

	namespaceMap, err := j.NamespaceRepo.GetNamespaceMap(ctx)
	if err != nil {
		return err
	}

	workloadMap := make(map[string]db.WorkloadInput)
	for _, r := range results {
		m := r.Metric
		cluster := clusterLabel(m, j.ClusterName)
		namespace := m["namespace"]
		pod := m["pod"]
		if cluster == "" || namespace == "" || pod == "" {
			continue
		}
		namespaceID, ok := namespaceMap[cluster+":"+namespace]
		if !ok {
			continue
		}
		workloadMap[cluster+":"+namespace+":"+pod] = db.WorkloadInput{
			NamespaceId: namespaceID,
			Name:        pod,
		}
	}

	log.Printf("workloads extracted: %d", len(workloadMap))
	for _, w := range workloadMap {
		if err := j.Repo.Upsert(ctx, w); err != nil {
			return err
		}
	}
	return nil
}
