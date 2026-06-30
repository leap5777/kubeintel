package jobs

import (
	"context"
	"log"
	"time"

	"kubeintel/internal/db"
	"kubeintel/internal/prometheus"
)

// NodeMetricsJob scrapes node capacity (CPU/RAM) and active hours for a
// calendar day and stores them in node_metrics. This data drives node cost
// calculation: hourly_rate × active_hours, split 50/50 CPU/RAM.
type NodeMetricsJob struct {
	Client      *prometheus.Client
	Repo        *db.NodeMetricsRepo
	NodeRepo    *db.NodeRepo
	ClusterRepo *db.ClusterRepo
	Start       time.Time
	End         time.Time
	ClusterName string
}

func (j *NodeMetricsJob) Run(ctx context.Context) error {
	date := time.Date(j.Start.Year(), j.Start.Month(), j.Start.Day(), 0, 0, 0, 0, time.UTC)

	if ok, err := j.Repo.HasDataForDate(ctx, date); err == nil && ok {
		log.Printf("node_metrics: data exists for %s, skipping", date.Format("2006-01-02"))
		return nil
	}

	step := "5m"

	// Allocatable CPU cores per node
	cpuResults, err := j.Client.QueryRange(ctx,
		`avg_over_time(kube_node_status_allocatable{resource="cpu"}[5m])`,
		j.Start, j.End, step)
	if err != nil {
		return err
	}

	// Allocatable RAM bytes per node
	ramResults, err := j.Client.QueryRange(ctx,
		`avg_over_time(kube_node_status_allocatable{resource="memory"}[5m])`,
		j.Start, j.End, step)
	if err != nil {
		return err
	}

	// Active hours: count samples where node was Ready × 5m interval ÷ 60
	activeResults, err := j.Client.QueryRange(ctx,
		`kube_node_status_condition{condition="Ready",status="true"}`,
		j.Start, j.End, step)
	if err != nil {
		return err
	}

	// Build node map keyed by node name
	var nodeMap map[string]string
	if j.ClusterName != "" {
		nodeMap, err = j.NodeRepo.GetNodeMapByClusterName(ctx, j.ClusterName)
	} else {
		nodeMap, err = j.NodeRepo.GetNodeMap(ctx)
	}
	if err != nil {
		return err
	}

	lookupKey := func(m map[string]string) string {
		if j.ClusterName != "" {
			return m["node"]
		}
		return clusterLabel(m, "") + ":" + m["node"]
	}

	// Node local disk size from cAdvisor (container_fs_limit_bytes).
	// device=~"/dev/(nvme|sd|xvd).*" covers NVMe, SATA, and Xen virtual disks.
	// Different Prometheus / cAdvisor versions use different selectors for the node-level series:
	//   container="" — standard upstream cAdvisor
	//   id="/"       — root cgroup selector used by some Prometheus Operator setups
	// Try each in turn; the first non-empty result wins.
	diskQueries := []string{
		`sum by (node) (max by (node, device) (container_fs_limit_bytes{device=~"/dev/(nvme|sd|xvd).*",container=""}))`,
		`sum by (node) (max by (node, device) (container_fs_limit_bytes{device=~"/dev/(nvme|sd|xvd).*",id="/"}))`,
		`sum by (node) (max by (node, device) (container_fs_limit_bytes{device=~"/dev/(nvme|sd|xvd).*"}))`,
	}
	var diskResults []prometheus.RangeResult
	for _, q := range diskQueries {
		r, qErr := j.Client.QueryRange(ctx, q, j.Start, j.End, "1h")
		if qErr != nil {
			log.Printf("warn: node_metrics: disk query failed: %v", qErr)
			continue
		}
		if len(r) > 0 {
			diskResults = r
			log.Printf("node_metrics: disk series=%d labels=%v", len(r), r[0].Metric)
			break
		}
	}
	if len(diskResults) == 0 {
		log.Printf("warn: node_metrics: container_fs_limit_bytes unavailable for date=%s — disk_gb will be 0", date.Format("2006-01-02"))
	}

	type entry struct {
		cpuCores      float64
		ramGB         float64
		diskGB        float64
		activeSamples float64
	}
	rows := make(map[string]*entry)

	for _, r := range cpuResults {
		key := lookupKey(r.Metric)
		if _, ok := nodeMap[key]; !ok {
			continue
		}
		if rows[key] == nil {
			rows[key] = &entry{}
		}
		rows[key].cpuCores = avgRangeValues(r.Values)
	}

	for _, r := range ramResults {
		key := lookupKey(r.Metric)
		if _, ok := nodeMap[key]; !ok {
			continue
		}
		if rows[key] == nil {
			rows[key] = &entry{}
		}
		// Convert bytes → GB
		rows[key].ramGB = avgRangeValues(r.Values) / (1024 * 1024 * 1024)
	}

	for _, r := range activeResults {
		key := lookupKey(r.Metric)
		if _, ok := nodeMap[key]; !ok {
			continue
		}
		if rows[key] == nil {
			rows[key] = &entry{}
		}
		// Count samples with value=1, multiply by 5m step → hours
		var count float64
		for _, pair := range r.Values {
			if len(pair) < 2 {
				continue
			}
			if v, ok := pair[1].(string); ok && v == "1" {
				count++
			}
		}
		rows[key].activeSamples = count * 5.0 / 60.0 // samples × 5min ÷ 60 = hours
	}

	for _, r := range diskResults {
		key := lookupKey(r.Metric)
		if _, ok := nodeMap[key]; !ok {
			continue
		}
		if rows[key] == nil {
			rows[key] = &entry{}
		}
		rows[key].diskGB = avgRangeValues(r.Values) / (1024 * 1024 * 1024)
	}

	n := 0
	for key, e := range rows {
		nodeID := nodeMap[key]
		if err := j.Repo.Upsert(ctx, db.NodeMetricsInput{
			NodeID:      nodeID,
			Date:        date,
			CPUCores:    e.cpuCores,
			RAMGB:       e.ramGB,
			DiskGB:      e.diskGB,
			ActiveHours: e.activeSamples,
		}); err != nil {
			log.Printf("warn: node_metrics upsert %s: %v", key, err)
			continue
		}
		n++
	}
	log.Printf("node_metrics upserted: %d", n)
	return nil
}
