package jobs

import (
	"context"
	"log"
	"time"

	"kubeintel/internal/db"
	"kubeintel/internal/prometheus"
)

type WorkloadMetricsJob struct {
	Client       *prometheus.Client
	Repo         *db.WorkloadMetricsRepo
	WorkloadRepo *db.WorkloadRepo
}

func (j *WorkloadMetricsJob) Run(ctx context.Context) error {

	cpuUsedQuery := `sum(rate(container_cpu_usage_seconds_total{container!="",pod!=""}[5m])) by (cluster, namespace, pod)`
	cpuReqQuery := `sum(kube_pod_container_resource_requests{resource="cpu", unit="core"}) by (cluster, namespace, pod)`
	memUsedQuery := `sum(container_memory_working_set_bytes{container!="",pod!=""}) by (cluster, namespace, pod)`
	memReqQuery := `sum(kube_pod_container_resource_requests{resource="memory", unit="byte"}) by (cluster, namespace, pod)`

	cpuUsed, _ := j.Client.Query(ctx, cpuUsedQuery)
	cpuReq, _ := j.Client.Query(ctx, cpuReqQuery)
	memUsed, _ := j.Client.Query(ctx, memUsedQuery)
	memReq, _ := j.Client.Query(ctx, memReqQuery)

	workloadMap, err := j.WorkloadRepo.GetWorkloadMap(ctx)
	if err != nil {
		return err
	}

	metricsMap := make(map[string]*db.WorkloadMetricsInput)
	now := time.Now()

	getOrCreate := func(key, workloadID string) *db.WorkloadMetricsInput {
		if metricsMap[key] == nil {
			metricsMap[key] = &db.WorkloadMetricsInput{
				WorkloadID: workloadID,
				Timestamp:  now,
			}
		}
		return metricsMap[key]
	}

	// CPU USED
	for _, r := range cpuUsed {
		m := r.Metric
		key := m["cluster"] + ":" + m["namespace"] + ":" + m["pod"]

		id, ok := workloadMap[key]
		if !ok {
			continue
		}

		getOrCreate(key, id).CPUUsed = parseFloatv2(r.Value)
	}

	// CPU REQUESTED
	for _, r := range cpuReq {
		m := r.Metric
		key := m["cluster"] + ":" + m["namespace"] + ":" + m["pod"]

		id, ok := workloadMap[key]
		if !ok {
			continue
		}

		getOrCreate(key, id).CPURequested = parseFloatv2(r.Value)
	}

	// MEMORY USED
	for _, r := range memUsed {
		m := r.Metric
		key := m["cluster"] + ":" + m["namespace"] + ":" + m["pod"]

		id, ok := workloadMap[key]
		if !ok {
			continue
		}

		getOrCreate(key, id).MemoryUsedGB =
			parseFloatv2(r.Value) / (1024 * 1024 * 1024)
	}

	// MEMORY REQUESTED
	for _, r := range memReq {
		m := r.Metric
		key := m["cluster"] + ":" + m["namespace"] + ":" + m["pod"]

		id, ok := workloadMap[key]
		if !ok {
			continue
		}

		getOrCreate(key, id).MemoryRequestedGB =
			parseFloatv2(r.Value) / (1024 * 1024 * 1024)
	}

	log.Println("Workload metrics:", len(metricsMap))

	for _, m := range metricsMap {
		if err := j.Repo.Upsert(ctx, *m); err != nil {
			return err
		}
	}

	return nil
}
