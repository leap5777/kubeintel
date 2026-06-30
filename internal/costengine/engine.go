package costengine

import (
	"context"
	"log"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"kubeintel/internal/pricing"
)

// Engine reads ingested metrics from DB and computes daily costs for every
// entity (nodes, PVs, LBs, workloads, namespaces, cluster).
type Engine struct {
	Pool       *pgxpool.Pool
	PricingSvc *pricing.Service
	NetCfg     *NetworkCostConfig // nil → DefaultNetworkCostConfig
}

// NodeRow holds data loaded from node_metrics + node_labels for one node.
type NodeRow struct {
	NodeID       string
	NodeName     string
	InstanceType string
	AZ           string
	CapacityType string // ON_DEMAND | SPOT
	CPUCores     float64
	RAMGB        float64
	DiskGB       float64
	ActiveHours  float64
}

// WorkloadRow holds data loaded from workload_metrics + workloads + namespaces.
type WorkloadRow struct {
	WorkloadID   string
	WorkloadName string
	NamespaceID  string
	CPUUsed      float64
	CPUReq       float64
	MemUsedGB    float64
	MemReqGB     float64
	ActiveHours  float64
	NodeName     string
	NetworkTxGB  float64
	NetworkRxGB  float64
}

// PVRow holds a pv_daily_costs row (cost=0, to be filled here).
type PVRow struct {
	ID           string
	PVName       string
	NamespaceID  string
	Storageclass string
	SizeGB       float64
	ActiveHours  float64
}

// LBRow holds a lb_daily_costs row (cost=0, to be filled here).
type LBRow struct {
	ID          string
	ServiceName string
	NamespaceID string
	LBType      string
	ActiveHours float64
}

// nodePricing is the derived per-node rate used to price workloads.
type nodePricing struct {
	hourlyRate     float64
	cpuRatePerCore float64
	ramRatePerGB   float64
	activeHours    float64
}

// mergeLabels merges label maps left-to-right; later maps override earlier ones.
// Nil maps are skipped. The result is always a fresh map.
func mergeLabels(bases ...map[string]string) map[string]string {
	out := make(map[string]string)
	for _, b := range bases {
		for k, v := range b {
			out[k] = v
		}
	}
	return out
}

// Run computes and persists costs for clusterID on the given UTC date.
// region is the AWS region (e.g. "ap-south-1") and provider is the cloud
// provider ("aws") — both are used as cluster-level base tags.
func (e *Engine) Run(ctx context.Context, clusterID string, date time.Time, region, provider string) error {
	dateStr := date.Format("2006-01-02")
	log.Printf("[costengine] start: cluster=%s date=%s region=%s", clusterID, dateStr, region)

	nc := NewNetworkClassifier(e.NetCfg)

	nodes, err := e.loadNodes(ctx, clusterID, date)
	if err != nil {
		return err
	}
	workloads, err := e.loadWorkloads(ctx, clusterID, date)
	if err != nil {
		return err
	}
	pvs, err := e.loadPVs(ctx, clusterID, date)
	if err != nil {
		return err
	}
	lbs, err := e.loadLBs(ctx, clusterID, date)
	if err != nil {
		return err
	}

	// ── Label maps (priority order: cluster < namespace < node < pod) ───────
	clusterBase := map[string]string{}
	if region != "" {
		clusterBase["region"] = region
	}
	if provider != "" {
		clusterBase["provider"] = provider
	}

	podLabels, err := e.loadPodLabels(ctx, clusterID, date)
	if err != nil {
		log.Printf("[costengine] warn: pod labels load failed date=%s: %v", dateStr, err)
		podLabels = make(map[string]map[string]string)
	}
	nsLabels, err := e.loadNamespaceLabels(ctx, clusterID)
	if err != nil {
		log.Printf("[costengine] warn: namespace labels load failed date=%s: %v", dateStr, err)
		nsLabels = make(map[string]map[string]string)
	}
	nodeJsonbLabels, err := e.loadNodeLabelMap(ctx, clusterID)
	if err != nil {
		log.Printf("[costengine] warn: node labels load failed date=%s: %v", dateStr, err)
		nodeJsonbLabels = make(map[string]map[string]string)
	}

	// ── EKS control-plane fee ───────────────────────────────────────────────
	eksRate := eksClusterFeeDefault
	if r, ok := e.PricingSvc.LookupEKS(); ok {
		eksRate = r
	}

	// ── Node costs ──────────────────────────────────────────────────────────
	nodeRates := make(map[string]nodePricing, len(nodes))
	var maxActiveHrs float64

	for _, n := range nodes {
		rate, _ := e.PricingSvc.LookupEC2(region, n.InstanceType)
		cpu := n.CPUCores
		if cpu == 0 {
			cpu = 1
		}
		ram := n.RAMGB
		if ram == 0 {
			ram = 1
		}
		np := nodePricing{
			hourlyRate:     rate,
			cpuRatePerCore: rate * cpuWeight / cpu,
			ramRatePerGB:   rate * ramWeight / ram,
			activeHours:    n.ActiveHours,
		}
		nodeRates[n.NodeName] = np
		if n.ActiveHours > maxActiveHrs {
			maxActiveHrs = n.ActiveHours
		}

		diskRate := ebsRate("gp3")
		diskCost := n.DiskGB * diskRate * n.ActiveHours
		totalCost := rate*n.ActiveHours + diskCost
		if err := e.upsertNodeDailyCost(ctx, clusterID, n, date, rate, diskCost, totalCost); err != nil {
			log.Printf("[costengine] warn node_daily_costs %s: %v", n.NodeName, err)
		}
		if err := e.upsertAsset(ctx, clusterID, date, "node", n.NodeName, rate, n.ActiveHours, totalCost, map[string]any{
			"instance_type": n.InstanceType,
			"az":            n.AZ,
			"cpu_cores":     n.CPUCores,
			"ram_gb":        n.RAMGB,
			"disk_gb":       n.DiskGB,
			"disk_cost":     diskCost,
			"capacity_type": n.CapacityType,
		}); err != nil {
			log.Printf("[costengine] warn asset node %s: %v", n.NodeName, err)
		}
	}

	// ── EKS cluster fee ─────────────────────────────────────────────────────
	eksCost := eksRate * maxActiveHrs
	if err := e.upsertAsset(ctx, clusterID, date, "eks_cluster", clusterID, eksRate, maxActiveHrs, eksCost, map[string]any{
		"usage_type": "perCluster",
		"region":     region,
	}); err != nil {
		log.Printf("[costengine] warn asset eks_cluster: %v", err)
	}

	// ── Tag aggregation ─────────────────────────────────────────────────────
	// label_key → label_value → cost breakdown
	type tagEntry struct {
		compute, storage, lb, network float64
		count                         int
	}
	tagAgg := make(map[string]map[string]*tagEntry)

	addToTag := func(labels map[string]string, compute, storage, lb, network float64, count int) {
		for k, v := range labels {
			if tagAgg[k] == nil {
				tagAgg[k] = make(map[string]*tagEntry)
			}
			if tagAgg[k][v] == nil {
				tagAgg[k][v] = &tagEntry{}
			}
			tagAgg[k][v].compute += compute
			tagAgg[k][v].storage += storage
			tagAgg[k][v].lb += lb
			tagAgg[k][v].network += network
			tagAgg[k][v].count += count
		}
	}

	// ── Workload costs ──────────────────────────────────────────────────────
	type nsCosts struct {
		compute, storage, lb, network float64
		txGB, rxGB                    float64
		workloadCount                 int
	}
	nsAgg := make(map[string]*nsCosts)

	for _, w := range workloads {
		np := nodeRates[w.NodeName]
		cpuAlloc := max64(w.CPUReq, w.CPUUsed)
		ramAlloc := max64(w.MemReqGB, w.MemUsedGB)
		cpuCost := cpuAlloc * np.cpuRatePerCore * w.ActiveHours
		ramCost := ramAlloc * np.ramRatePerGB * w.ActiveHours
		netCost := nc.FlatEgressCost(w.NetworkTxGB)
		total := cpuCost + ramCost + netCost

		if err := e.upsertWorkloadDailyCost(ctx, w, date, cpuCost, ramCost, netCost, total); err != nil {
			log.Printf("[costengine] warn workload_daily_costs %s: %v", w.WorkloadName, err)
		}

		if w.NamespaceID != "" {
			if nsAgg[w.NamespaceID] == nil {
				nsAgg[w.NamespaceID] = &nsCosts{}
			}
			nsAgg[w.NamespaceID].compute += cpuCost + ramCost
			nsAgg[w.NamespaceID].network += netCost
			nsAgg[w.NamespaceID].txGB += w.NetworkTxGB
			nsAgg[w.NamespaceID].rxGB += w.NetworkRxGB
			nsAgg[w.NamespaceID].workloadCount++
		}

		// Merged labels: cluster < namespace < node < pod
		merged := mergeLabels(clusterBase, nsLabels[w.NamespaceID], nodeJsonbLabels[w.NodeName], podLabels[w.WorkloadID])
		addToTag(merged, cpuCost+ramCost, 0, 0, netCost, 1)
	}

	// ── PV costs ─────────────────────────────────────────────────────────────
	var pvTotal float64
	for _, pv := range pvs {
		rate := ebsRate(pv.Storageclass)
		cost := pv.SizeGB * rate * pv.ActiveHours
		pvTotal += cost
		if err := e.updatePVCost(ctx, pv.ID, rate, cost); err != nil {
			log.Printf("[costengine] warn pv_daily_costs %s: %v", pv.PVName, err)
		}
		if err := e.upsertAsset(ctx, clusterID, date, "pv", pv.PVName, rate, pv.ActiveHours, cost, map[string]any{
			"storageclass": pv.Storageclass,
			"size_gb":      pv.SizeGB,
		}); err != nil {
			log.Printf("[costengine] warn asset pv %s: %v", pv.PVName, err)
		}
		if pv.NamespaceID != "" {
			if nsAgg[pv.NamespaceID] == nil {
				nsAgg[pv.NamespaceID] = &nsCosts{}
			}
			nsAgg[pv.NamespaceID].storage += cost
		}

		// Tag attribution: cluster < namespace
		pvLabels := mergeLabels(clusterBase, nsLabels[pv.NamespaceID], map[string]string{
			"storageclass": pv.Storageclass,
		})
		addToTag(pvLabels, 0, cost, 0, 0, 0)
	}

	// ── LB costs ─────────────────────────────────────────────────────────────
	var lbTotal float64
	for _, lb := range lbs {
		rate := lbRate(lb.LBType)
		cost := rate * lb.ActiveHours
		lbTotal += cost
		if err := e.updateLBCost(ctx, lb.ID, rate, cost); err != nil {
			log.Printf("[costengine] warn lb_daily_costs %s: %v", lb.ServiceName, err)
		}
		if err := e.upsertAsset(ctx, clusterID, date, "lb", lb.ServiceName, rate, lb.ActiveHours, cost, map[string]any{
			"lb_type": lb.LBType,
		}); err != nil {
			log.Printf("[costengine] warn asset lb %s: %v", lb.ServiceName, err)
		}
		if lb.NamespaceID != "" {
			if nsAgg[lb.NamespaceID] == nil {
				nsAgg[lb.NamespaceID] = &nsCosts{}
			}
			nsAgg[lb.NamespaceID].lb += cost
		}

		// Tag attribution: cluster < namespace
		lbLabels := mergeLabels(clusterBase, nsLabels[lb.NamespaceID], map[string]string{
			"lb_type": lb.LBType,
		})
		addToTag(lbLabels, 0, 0, cost, 0, 0)
	}

	// ── Namespace costs ──────────────────────────────────────────────────────
	for nsID, agg := range nsAgg {
		total := agg.compute + agg.storage + agg.lb + agg.network
		if err := e.upsertNamespaceDailyCost(ctx, nsID, date, agg.compute, agg.storage, agg.lb, agg.network, total, agg.workloadCount, agg.txGB, agg.rxGB); err != nil {
			log.Printf("[costengine] warn namespace_daily_costs ns=%s: %v", nsID, err)
		}
	}

	// ── Tag-based costs ──────────────────────────────────────────────────────
	for k, vals := range tagAgg {
		for v, agg := range vals {
			total := agg.compute + agg.storage + agg.lb + agg.network
			if err := e.upsertTagDailyCost(ctx, clusterID, date, k, v, agg.compute, agg.storage, agg.lb, agg.network, total, agg.count); err != nil {
				log.Printf("[costengine] warn tag_daily_costs key=%s val=%s: %v", k, v, err)
			}
		}
	}

	// ── Cluster costs ────────────────────────────────────────────────────────
	// Derive cluster totals bottom-up from namespace aggregates so that
	// SUM(namespace_daily_costs.total_cost) == cluster_daily_costs.total_cost - eks_fee.
	var clusterComputeCost, clusterStorageCost, clusterLBCost, clusterNetCost float64
	var nodeTotalCPU, nodeTotalRAM float64
	var nodeCount int
	for _, n := range nodes {
		nodeTotalCPU += n.CPUCores
		nodeTotalRAM += n.RAMGB
		nodeCount++
	}
	for _, agg := range nsAgg {
		clusterComputeCost += agg.compute
		clusterStorageCost += agg.storage
		clusterLBCost += agg.lb
		clusterNetCost += agg.network
	}
	clusterTotal := eksCost + clusterComputeCost + clusterStorageCost + clusterLBCost + clusterNetCost
	if err := e.upsertClusterDailyCost(ctx, clusterID, date, eksRate, eksCost, clusterComputeCost, clusterStorageCost, clusterLBCost, clusterNetCost, clusterTotal, nodeCount, nodeTotalCPU, nodeTotalRAM); err != nil {
		log.Printf("[costengine] warn cluster_daily_costs: %v", err)
	}

	log.Printf("[costengine] done: cluster=%s date=%s nodes=%d workloads=%d pvs=%d lbs=%d tags=%d total=$%.4f",
		clusterID, dateStr, len(nodes), len(workloads), len(pvs), len(lbs), len(tagAgg), clusterTotal)
	return nil
}

func max64(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
