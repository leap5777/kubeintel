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
	Start        time.Time
	End          time.Time
	ClusterName  string
}

func (j *WorkloadMetricsJob) Run(ctx context.Context) error {
	if ok, err := j.Repo.HasDataForDate(ctx, j.Start); err == nil && ok {
		log.Printf("workload_metrics: data exists for %s, skipping", j.Start.Format("2006-01-02"))
		return nil
	}
	step := "5m"

	// CPU usage — keep node label so we can attribute cost to the right node rate
	cpuUsed, err := j.Client.QueryRange(ctx,
		`sum by (cluster, namespace, pod, node) (rate(container_cpu_usage_seconds_total{container!="",pod!=""}[5m]))`,
		j.Start, j.End, step)
	if err != nil {
		return err
	}

	cpuReq, err := j.Client.QueryRange(ctx,
		`sum by (cluster, namespace, pod, node) (kube_pod_container_resource_requests{resource="cpu",unit="core",container!=""})`,
		j.Start, j.End, step)
	if err != nil {
		return err
	}

	memUsed, err := j.Client.QueryRange(ctx,
		`sum by (cluster, namespace, pod, node) (container_memory_working_set_bytes{container!="",pod!=""})`,
		j.Start, j.End, step)
	if err != nil {
		return err
	}

	memReq, err := j.Client.QueryRange(ctx,
		`sum by (cluster, namespace, pod, node) (kube_pod_container_resource_requests{resource="memory",unit="byte",container!=""})`,
		j.Start, j.End, step)
	if err != nil {
		return err
	}

	// Active hours: count 5m samples where any container in the pod was running × 5/60
	activeResults, err := j.Client.QueryRange(ctx,
		`max by (cluster, namespace, pod) (kube_pod_container_status_running{container!=""})`,
		j.Start, j.End, step)
	if err != nil {
		return err
	}

	// Network TX bytes per pod → convert to GB
	netTx, err := j.Client.QueryRange(ctx,
		`sum by (cluster, namespace, pod) (rate(container_network_transmit_bytes_total{interface!="lo",pod!=""}[5m]))`,
		j.Start, j.End, step)
	if err != nil {
		return err
	}

	// Network RX bytes per pod → convert to GB
	netRx, err := j.Client.QueryRange(ctx,
		`sum by (cluster, namespace, pod) (rate(container_network_receive_bytes_total{interface!="lo",pod!=""}[5m]))`,
		j.Start, j.End, step)
	if err != nil {
		return err
	}

	// RS→Deployment owner chain for workload type enrichment
	rsOwner, err := j.Client.QueryRange(ctx,
		`kube_replicaset_owner`,
		j.Start, j.End, "1h")
	if err != nil {
		log.Printf("warn: workload_metrics: replicaset_owner query failed: %v", err)
	}

	workloadMap, err := j.WorkloadRepo.GetWorkloadMap(ctx)
	if err != nil {
		return err
	}

	ts := j.Start

	type entry struct {
		workloadID    string
		cpuUsed       float64
		cpuReq        float64
		memUsed       float64
		memReq        float64
		nodeName      string
		activeSamples float64 // raw sample count
		netTxBytes    float64 // avg bytes/s × window seconds → total bytes
		netRxBytes    float64
	}
	rows := make(map[string]*entry)

	getOrCreate := func(key, wID string) *entry {
		if rows[key] == nil {
			rows[key] = &entry{workloadID: wID}
		}
		return rows[key]
	}

	// window duration in seconds for rate→total conversion
	windowSec := j.End.Sub(j.Start).Seconds()

	for _, r := range cpuUsed {
		m := r.Metric
		key := clusterLabel(m, j.ClusterName) + ":" + m["namespace"] + ":" + m["pod"]
		id, ok := workloadMap[key]
		if !ok {
			continue
		}
		e := getOrCreate(key, id)
		e.cpuUsed = avgRangeValues(r.Values)
		if e.nodeName == "" {
			e.nodeName = m["node"]
		}
	}
	for _, r := range cpuReq {
		m := r.Metric
		key := clusterLabel(m, j.ClusterName) + ":" + m["namespace"] + ":" + m["pod"]
		id, ok := workloadMap[key]
		if !ok {
			continue
		}
		e := getOrCreate(key, id)
		e.cpuReq = avgRangeValues(r.Values)
		if e.nodeName == "" {
			e.nodeName = m["node"]
		}
	}
	for _, r := range memUsed {
		m := r.Metric
		key := clusterLabel(m, j.ClusterName) + ":" + m["namespace"] + ":" + m["pod"]
		id, ok := workloadMap[key]
		if !ok {
			continue
		}
		getOrCreate(key, id).memUsed = avgRangeValues(r.Values) / (1024 * 1024 * 1024)
	}
	for _, r := range memReq {
		m := r.Metric
		key := clusterLabel(m, j.ClusterName) + ":" + m["namespace"] + ":" + m["pod"]
		id, ok := workloadMap[key]
		if !ok {
			continue
		}
		getOrCreate(key, id).memReq = avgRangeValues(r.Values) / (1024 * 1024 * 1024)
	}
	for _, r := range activeResults {
		m := r.Metric
		key := clusterLabel(m, j.ClusterName) + ":" + m["namespace"] + ":" + m["pod"]
		if _, ok := workloadMap[key]; !ok {
			continue
		}
		e := rows[key]
		if e == nil {
			continue
		}
		// Count samples where value == "1" × 5min step → hours
		var count float64
		for _, pair := range r.Values {
			if len(pair) < 2 {
				continue
			}
			if v, ok := pair[1].(string); ok && v == "1" {
				count++
			}
		}
		e.activeSamples = count * 5.0 / 60.0
	}
	for _, r := range netTx {
		m := r.Metric
		key := clusterLabel(m, j.ClusterName) + ":" + m["namespace"] + ":" + m["pod"]
		if _, ok := workloadMap[key]; !ok {
			continue
		}
		e := rows[key]
		if e == nil {
			continue
		}
		// avg rate (bytes/s) × window seconds → total bytes → GB
		e.netTxBytes = avgRangeValues(r.Values) * windowSec / (1024 * 1024 * 1024)
	}
	for _, r := range netRx {
		m := r.Metric
		key := clusterLabel(m, j.ClusterName) + ":" + m["namespace"] + ":" + m["pod"]
		if _, ok := workloadMap[key]; !ok {
			continue
		}
		e := rows[key]
		if e == nil {
			continue
		}
		e.netRxBytes = avgRangeValues(r.Values) * windowSec / (1024 * 1024 * 1024)
	}

	// Log RS→Deployment chain for observability (used by cost engine later)
	rsMap := make(map[string]string) // "namespace:rs" → deployment name
	for _, r := range rsOwner {
		m := r.Metric
		if m["owner_kind"] == "Deployment" {
			rsMap[m["namespace"]+":"+m["replicaset"]] = m["owner_name"]
		}
	}
	log.Printf("workload_metrics: %d pod series, %d RS→Deployment mappings, window=[%s, %s]",
		len(rows), len(rsMap), j.Start.Format(time.RFC3339), j.End.Format(time.RFC3339))

	for _, e := range rows {
		if err := j.Repo.Upsert(ctx, db.WorkloadMetricsInput{
			WorkloadID:        e.workloadID,
			Timestamp:         ts,
			CPUUsed:           e.cpuUsed,
			CPURequested:      e.cpuReq,
			MemoryUsedGB:      e.memUsed,
			MemoryRequestedGB: e.memReq,
			NodeName:          e.nodeName,
			ActiveHours:       e.activeSamples,
			NetworkTxGB:       e.netTxBytes,
			NetworkRxGB:       e.netRxBytes,
		}); err != nil {
			return err
		}
	}

	return nil
}
