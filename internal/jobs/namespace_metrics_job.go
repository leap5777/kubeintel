package jobs

import (
	"context"
	"log"
	"strconv"
	"time"

	"kubeintel/internal/db"
	"kubeintel/internal/prometheus"
)

type NamespaceMetricsJob struct {
	Client        *prometheus.Client
	Repo          *db.NamespaceMetricsRepo
	NamespaceRepo *db.NamespaceRepo
}

func (j *NamespaceMetricsJob) Run(ctx context.Context) error {

	// ✅ Clean queries (no unnecessary labels)
	cpuUsedQuery := `sum(rate(container_cpu_usage_seconds_total[5m])) by (cluster, namespace)`
	cpuReqQuery := `sum(kube_pod_container_resource_requests{resource="cpu", unit="core"}) by (cluster, namespace)`
	memUsedQuery := `sum(container_memory_working_set_bytes{container!="",pod!=""}) by (cluster, namespace)`
	memReqQuery := `sum(kube_pod_container_resource_requests{resource="memory", unit="byte"}) by (cluster, namespace)`

	cpuUsedResults, err := j.Client.Query(ctx, cpuUsedQuery)
	if err != nil {
		return err
	}

	cpuReqResults, err := j.Client.Query(ctx, cpuReqQuery)
	if err != nil {
		return err
	}

	memUsedResults, err := j.Client.Query(ctx, memUsedQuery)
	if err != nil {
		return err
	}

	memReqResults, err := j.Client.Query(ctx, memReqQuery)
	if err != nil {
		return err
	}

	// 🔹 namespace lookup
	namespaceMap, err := j.NamespaceRepo.GetNamespaceMap(ctx)
	if err != nil {
		return err
	}

	metricsMap := make(map[string]*db.NamespaceMetricsInput)
	now := time.Now()

	// 🔹 helper
	getOrCreate := func(key, namespaceID string) *db.NamespaceMetricsInput {
		if metricsMap[key] == nil {
			metricsMap[key] = &db.NamespaceMetricsInput{
				NamespaceId: namespaceID,
				Timestamp:   now,
			}
		}
		return metricsMap[key]
	}

	// 🔷 CPU USED
	for _, r := range cpuUsedResults {
		m := r.Metric

		cluster := m["cluster"]
		namespace := m["namespace"]
		if cluster == "" || namespace == "" {
			continue
		}

		key := cluster + ":" + namespace

		namespaceID, ok := namespaceMap[key]
		if !ok {
			continue
		}

		val := parseFloatSafe(r.Value)

		entry := getOrCreate(key, namespaceID)
		entry.CPUUsed = val
	}

	// 🔷 CPU REQUESTED
	for _, r := range cpuReqResults {
		m := r.Metric

		cluster := m["cluster"]
		namespace := m["namespace"]
		if cluster == "" || namespace == "" {
			continue
		}

		key := cluster + ":" + namespace

		namespaceID, ok := namespaceMap[key]
		if !ok {
			continue
		}

		val := parseFloatSafe(r.Value)

		entry := getOrCreate(key, namespaceID)
		entry.CPURequested = val
	}

	// 🔷 MEMORY USED
	for _, r := range memUsedResults {
		m := r.Metric

		cluster := m["cluster"]
		namespace := m["namespace"]
		if cluster == "" || namespace == "" {
			continue
		}

		key := cluster + ":" + namespace

		namespaceID, ok := namespaceMap[key]
		if !ok {
			continue
		}

		val := parseFloatSafe(r.Value) / (1024 * 1024 * 1024) // bytes → GB

		entry := getOrCreate(key, namespaceID)
		entry.MemoryUsedGB = val
	}

	// 🔷 MEMORY REQUESTED
	for _, r := range memReqResults {
		m := r.Metric

		cluster := m["cluster"]
		namespace := m["namespace"]
		if cluster == "" || namespace == "" {
			continue
		}

		key := cluster + ":" + namespace

		namespaceID, ok := namespaceMap[key]
		if !ok {
			continue
		}

		val := parseFloatSafe(r.Value) / (1024 * 1024 * 1024)

		entry := getOrCreate(key, namespaceID)
		entry.MemoryRequestedGb = val
	}

	log.Println("Namespace metrics:", len(metricsMap))

	for _, m := range metricsMap {
		if err := j.Repo.Upsert(ctx, *m); err != nil {
			return err
		}
	}

	return nil
}

func parseFloatSafe(value []interface{}) float64 {
	if len(value) < 2 {
		return 0
	}

	str, ok := value[1].(string)
	if !ok {
		return 0
	}

	f, err := strconv.ParseFloat(str, 64)
	if err != nil {
		return 0
	}

	return f
}
