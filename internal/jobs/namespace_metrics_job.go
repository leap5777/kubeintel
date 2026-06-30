package jobs

import (
	"context"
	"log"
	"time"

	"kubeintel/internal/db"
	"kubeintel/internal/prometheus"
)

type NamespaceMetricsJob struct {
	Client        *prometheus.Client
	Repo          *db.NamespaceMetricsRepo
	NamespaceRepo *db.NamespaceRepo
	Start         time.Time
	End           time.Time
	ClusterName   string // fallback for single-cluster sources
}

func (j *NamespaceMetricsJob) Run(ctx context.Context) error {
	if ok, err := j.Repo.HasDataForDate(ctx, j.Start); err == nil && ok {
		log.Printf("namespace_metrics: data exists for %s, skipping", j.Start.Format("2006-01-02"))
		return nil
	}
	step := "5m"

	cpuUsedResults, err := j.Client.QueryRange(ctx,
		`sum(rate(container_cpu_usage_seconds_total[5m])) by (cluster, namespace)`,
		j.Start, j.End, step)
	if err != nil {
		return err
	}

	cpuReqResults, err := j.Client.QueryRange(ctx,
		`sum(kube_pod_container_resource_requests{resource="cpu",unit="core"}) by (cluster, namespace)`,
		j.Start, j.End, step)
	if err != nil {
		return err
	}

	memUsedResults, err := j.Client.QueryRange(ctx,
		`sum(container_memory_working_set_bytes{container!="",pod!=""}) by (cluster, namespace)`,
		j.Start, j.End, step)
	if err != nil {
		return err
	}

	memReqResults, err := j.Client.QueryRange(ctx,
		`sum(kube_pod_container_resource_requests{resource="memory",unit="byte"}) by (cluster, namespace)`,
		j.Start, j.End, step)
	if err != nil {
		return err
	}

	netTxResults, err := j.Client.QueryRange(ctx,
		`sum by (cluster, namespace) (rate(container_network_transmit_bytes_total{interface!="lo",pod!=""}[5m]))`,
		j.Start, j.End, step)
	if err != nil {
		log.Printf("warn: namespace_metrics: network tx query failed: %v", err)
	}

	netRxResults, err := j.Client.QueryRange(ctx,
		`sum by (cluster, namespace) (rate(container_network_receive_bytes_total{interface!="lo",pod!=""}[5m]))`,
		j.Start, j.End, step)
	if err != nil {
		log.Printf("warn: namespace_metrics: network rx query failed: %v", err)
	}

	namespaceMap, err := j.NamespaceRepo.GetNamespaceMap(ctx)
	if err != nil {
		return err
	}

	// timestamp anchored to the start of the local day (UTC representation)
	ts := j.Start

	windowSec := j.End.Sub(j.Start).Seconds()

	type entry struct {
		namespaceID string
		cpuUsed     float64
		cpuReq      float64
		memUsed     float64
		memReq      float64
		netTxGB     float64
		netRxGB     float64
	}
	rows := make(map[string]*entry)

	getOrCreate := func(key, nsID string) *entry {
		if rows[key] == nil {
			rows[key] = &entry{namespaceID: nsID}
		}
		return rows[key]
	}

	for _, r := range cpuUsedResults {
		m := r.Metric
		key := clusterLabel(m, j.ClusterName) + ":" + m["namespace"]
		id, ok := namespaceMap[key]
		if !ok {
			continue
		}
		getOrCreate(key, id).cpuUsed = avgRangeValues(r.Values)
	}
	for _, r := range cpuReqResults {
		m := r.Metric
		key := clusterLabel(m, j.ClusterName) + ":" + m["namespace"]
		id, ok := namespaceMap[key]
		if !ok {
			continue
		}
		getOrCreate(key, id).cpuReq = avgRangeValues(r.Values)
	}
	for _, r := range memUsedResults {
		m := r.Metric
		key := clusterLabel(m, j.ClusterName) + ":" + m["namespace"]
		id, ok := namespaceMap[key]
		if !ok {
			continue
		}
		getOrCreate(key, id).memUsed = avgRangeValues(r.Values) / (1024 * 1024 * 1024)
	}
	for _, r := range memReqResults {
		m := r.Metric
		key := clusterLabel(m, j.ClusterName) + ":" + m["namespace"]
		id, ok := namespaceMap[key]
		if !ok {
			continue
		}
		getOrCreate(key, id).memReq = avgRangeValues(r.Values) / (1024 * 1024 * 1024)
	}

	for _, r := range netTxResults {
		m := r.Metric
		key := clusterLabel(m, j.ClusterName) + ":" + m["namespace"]
		id, ok := namespaceMap[key]
		if !ok {
			continue
		}
		getOrCreate(key, id).netTxGB = avgRangeValues(r.Values) * windowSec / (1024 * 1024 * 1024)
	}
	for _, r := range netRxResults {
		m := r.Metric
		key := clusterLabel(m, j.ClusterName) + ":" + m["namespace"]
		id, ok := namespaceMap[key]
		if !ok {
			continue
		}
		getOrCreate(key, id).netRxGB = avgRangeValues(r.Values) * windowSec / (1024 * 1024 * 1024)
	}

	log.Printf("namespace metrics: %d series, window=[%s, %s]",
		len(rows), j.Start.Format(time.RFC3339), j.End.Format(time.RFC3339))

	for _, e := range rows {
		if err := j.Repo.Upsert(ctx, db.NamespaceMetricsInput{
			NamespaceId:       e.namespaceID,
			Timestamp:         ts,
			CPUUsed:           e.cpuUsed,
			CPURequested:      e.cpuReq,
			MemoryUsedGB:      e.memUsed,
			MemoryRequestedGb: e.memReq,
			NetworkTxGB:       e.netTxGB,
			NetworkRxGB:       e.netRxGB,
		}); err != nil {
			return err
		}
	}

	return nil
}
