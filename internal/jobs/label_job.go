package jobs

import (
	"context"
	"log"
	"strconv"
	"time"

	"kubeintel/internal/db"
	"kubeintel/internal/prometheus"
	"kubeintel/internal/util"
)

// LabelJob fetches Kubernetes label metrics from Prometheus for a single
// calendar day (timezone-adjusted to the correct UTC window) and stores
// them in pod_labels, namespace_labels, and node_labels.
type LabelJob struct {
	Client        *prometheus.Client
	Timezone      string // IANA name, e.g. "Asia/Kolkata"
	Date          time.Time
	WorkloadRepo  *db.WorkloadRepo
	NamespaceRepo *db.NamespaceRepo
	NodeRepo      *db.NodeRepo
	LabelRepo     *db.LabelRepo
	ClusterName   string // fallback for single-cluster sources
}

func (j *LabelJob) Run(ctx context.Context) error {
	start, end, err := util.DayWindow(j.Date, j.Timezone)
	if err != nil {
		return err
	}
	log.Printf("label scrape: date=%s tz=%s utc=[%s → %s]",
		j.Date.Format("2006-01-02"), j.Timezone,
		start.Format(time.RFC3339), end.Format(time.RFC3339))

	date := time.Date(j.Date.Year(), j.Date.Month(), j.Date.Day(), 0, 0, 0, 0, time.UTC)
	step := "5m"

	if err := j.scrapePodLabels(ctx, start, end, date, step); err != nil {
		log.Printf("warn: pod labels: %v", err)
	}
	if err := j.scrapeNamespaceLabels(ctx, start, end, date, step); err != nil {
		log.Printf("warn: namespace labels: %v", err)
	}
	if err := j.scrapeNodeLabels(ctx, start, end, date, step); err != nil {
		log.Printf("warn: node labels: %v", err)
	}
	return nil
}

// ── Pod labels + owner ────────────────────────────────────────────────────────

func (j *LabelJob) scrapePodLabels(ctx context.Context, start, end time.Time, date time.Time, step string) error {
	if ok, err := j.LabelRepo.PodLabelsExistForDate(ctx, date); err == nil && ok {
		log.Printf("pod_labels: data exists for %s, skipping", date.Format("2006-01-02"))
		return nil
	}
	podLabelsResults, err := j.Client.QueryRange(ctx, `kube_pod_labels`, start, end, step)
	if err != nil {
		return err
	}
	podOwnerResults, err := j.Client.QueryRange(ctx,
		`kube_pod_owner{owner_is_controller="true"}`, start, end, step)
	if err != nil {
		return err
	}

	workloadMap, err := j.WorkloadRepo.GetWorkloadMap(ctx)
	if err != nil {
		return err
	}

	type entry struct {
		labels    map[string]string
		ownerKind string
		ownerName string
	}
	rows := make(map[string]*entry) // key = "cluster:namespace:pod"

	for _, r := range podLabelsResults {
		m := r.Metric
		key := clusterLabel(m, j.ClusterName) + ":" + m["namespace"] + ":" + m["pod"]
		if _, ok := workloadMap[key]; !ok {
			continue
		}
		if rows[key] == nil {
			rows[key] = &entry{labels: make(map[string]string)}
		}
		for k, v := range m {
			if len(k) > 6 && k[:6] == "label_" {
				rows[key].labels[k[6:]] = v
			}
		}
	}

	for _, r := range podOwnerResults {
		m := r.Metric
		key := clusterLabel(m, j.ClusterName) + ":" + m["namespace"] + ":" + m["pod"]
		if _, ok := workloadMap[key]; !ok {
			continue
		}
		if rows[key] == nil {
			rows[key] = &entry{labels: make(map[string]string)}
		}
		// take the last seen value across range samples
		if m["owner_kind"] != "" {
			rows[key].ownerKind = m["owner_kind"]
		}
		if m["owner_name"] != "" {
			rows[key].ownerName = m["owner_name"]
		}
	}

	n := 0
	for key, e := range rows {
		wID := workloadMap[key]
		if err := j.LabelRepo.UpsertPod(ctx, db.PodLabelInput{
			WorkloadID: wID,
			Date:       date,
			OwnerKind:  e.ownerKind,
			OwnerName:  e.ownerName,
			Labels:     e.labels,
		}); err != nil {
			log.Printf("warn: upsert pod_labels %s: %v", key, err)
			continue
		}
		n++
	}
	log.Printf("pod_labels upserted: %d", n)
	return nil
}

// ── Namespace labels ──────────────────────────────────────────────────────────

func (j *LabelJob) scrapeNamespaceLabels(ctx context.Context, start, end time.Time, date time.Time, step string) error {
	if ok, err := j.LabelRepo.NamespaceLabelsExistForDate(ctx, date); err == nil && ok {
		log.Printf("namespace_labels: data exists for %s, skipping", date.Format("2006-01-02"))
		return nil
	}
	results, err := j.Client.QueryRange(ctx, `kube_namespace_labels`, start, end, step)
	if err != nil {
		return err
	}

	namespaceMap, err := j.NamespaceRepo.GetNamespaceMap(ctx)
	if err != nil {
		return err
	}

	rows := make(map[string]map[string]string) // key → labels

	for _, r := range results {
		m := r.Metric
		key := clusterLabel(m, j.ClusterName) + ":" + m["namespace"]
		if _, ok := namespaceMap[key]; !ok {
			continue
		}
		if rows[key] == nil {
			rows[key] = make(map[string]string)
		}
		for k, v := range m {
			if len(k) > 6 && k[:6] == "label_" {
				rows[key][k[6:]] = v
			}
		}
	}

	n := 0
	for key, labels := range rows {
		nsID := namespaceMap[key]
		if err := j.LabelRepo.UpsertNamespace(ctx, db.NamespaceLabelInput{
			NamespaceID: nsID,
			Date:        date,
			Labels:      labels,
		}); err != nil {
			log.Printf("warn: upsert namespace_labels %s: %v", key, err)
			continue
		}
		n++
	}
	log.Printf("namespace_labels upserted: %d", n)
	return nil
}

// ── Node labels ───────────────────────────────────────────────────────────────

func (j *LabelJob) scrapeNodeLabels(ctx context.Context, start, end time.Time, date time.Time, step string) error {
	if ok, err := j.LabelRepo.NodeLabelsExistForDate(ctx, date); err == nil && ok {
		log.Printf("node_labels: data exists for %s, skipping", date.Format("2006-01-02"))
		return nil
	}
	results, err := j.Client.QueryRange(ctx, `kube_node_labels`, start, end, step)
	if err != nil {
		return err
	}

	// For single-cluster sources the 'cluster' label is often absent from metrics.
	// Use a node-only map keyed by node name to avoid composite-key mismatches.
	type nodeKey = string // just the node name when ClusterName is set, else "cluster:node"
	var nodeMap map[nodeKey]string

	if j.ClusterName != "" {
		nodeMap, err = j.NodeRepo.GetNodeMapByClusterName(ctx, j.ClusterName)
	} else {
		nodeMap, err = j.NodeRepo.GetNodeMap(ctx)
	}
	if err != nil {
		return err
	}
	log.Printf("node map size: %d (clusterName=%q)", len(nodeMap), j.ClusterName)

	lookupKey := func(m map[string]string) string {
		if j.ClusterName != "" {
			return m["node"]
		}
		return clusterLabel(m, "") + ":" + m["node"]
	}

	type entry struct {
		az           string
		region       string
		instanceType string
		capacityType string
		nodegroup    string
		labels       map[string]string
	}
	rows := make(map[string]*entry)

	for _, r := range results {
		m := r.Metric
		key := lookupKey(m)
		if _, ok := nodeMap[key]; !ok {
			continue
		}
		if rows[key] == nil {
			rows[key] = &entry{labels: make(map[string]string)}
		}
		e := rows[key]

		// extract well-known topology/capacity labels as first-class fields
		e.az = firstNonEmpty(e.az, m["label_topology_kubernetes_io_zone"])
		e.region = firstNonEmpty(e.region, m["label_topology_kubernetes_io_region"])
		e.instanceType = firstNonEmpty(e.instanceType, m["label_node_kubernetes_io_instance_type"])
		e.capacityType = firstNonEmpty(e.capacityType, m["label_eks_amazonaws_com_capacity_type"])
		e.nodegroup = firstNonEmpty(e.nodegroup, m["label_eks_amazonaws_com_nodegroup"])

		// all label_ prefixed keys into the JSONB bag
		for k, v := range m {
			if len(k) > 6 && k[:6] == "label_" {
				e.labels[k[6:]] = v
			}
		}
	}

	n := 0
	for key, e := range rows {
		nodeID := nodeMap[key]
		if err := j.LabelRepo.UpsertNode(ctx, db.NodeLabelInput{
			NodeID:       nodeID,
			Date:         date,
			AZ:           e.az,
			Region:       e.region,
			InstanceType: e.instanceType,
			CapacityType: e.capacityType,
			Nodegroup:    e.nodegroup,
			Labels:       e.labels,
		}); err != nil {
			log.Printf("warn: upsert node_labels %s: %v", key, err)
			continue
		}
		n++
	}
	log.Printf("node_labels upserted: %d", n)
	return nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// avgRangeValues averages the numeric values in a Prometheus range series.
func avgRangeValues(values [][]any) float64 {
	var sum float64
	var count int
	for _, pair := range values {
		if len(pair) < 2 {
			continue
		}
		s, ok := pair[1].(string)
		if !ok {
			continue
		}
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			continue
		}
		sum += v
		count++
	}
	if count == 0 {
		return 0
	}
	return sum / float64(count)
}
