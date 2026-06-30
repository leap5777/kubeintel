package jobs

import (
	"context"
	"log"
	"regexp"
	"time"

	"kubeintel/internal/db"
	"kubeintel/internal/prometheus"
)

// LBMetricsJob scrapes Kubernetes LoadBalancer services — hostname, active
// hours, namespace — and stores them in lb_daily_costs (cost = 0 until the
// cost engine runs its pass).
type LBMetricsJob struct {
	Client        *prometheus.Client
	Repo          *db.LBMetricsRepo
	LabelRepo     *db.LBLabelRepo
	ClusterRepo   *db.ClusterRepo
	NamespaceRepo *db.NamespaceRepo
	Start         time.Time
	End           time.Time
	ClusterName   string
}

func (j *LBMetricsJob) Run(ctx context.Context) error {
	clusterMap, err := j.ClusterRepo.GetClusterMap(ctx)
	if err != nil {
		return err
	}
	clusterID, ok := clusterMap[j.ClusterName]
	if !ok && j.ClusterName != "" {
		log.Printf("warn: lb_metrics: cluster %q not found in DB", j.ClusterName)
		return nil
	}
	if clusterID == "" {
		for _, id := range clusterMap {
			clusterID = id
			break
		}
	}

	date := time.Date(j.Start.Year(), j.Start.Month(), j.Start.Day(), 0, 0, 0, 0, time.UTC)

	if ok, err := j.Repo.HasDataForDate(ctx, clusterID, date); err == nil && ok {
		log.Printf("lb_metrics: data exists for %s, skipping", date.Format("2006-01-02"))
		return nil
	}

	step := "5m"

	// Active hours: count 5m samples where service type=LoadBalancer existed × 5/60
	activeResults, err := j.Client.QueryRange(ctx,
		`kube_service_spec_type{type="LoadBalancer"}`,
		j.Start, j.End, step)
	if err != nil {
		return err
	}

	// Hostname for LB type detection
	ingressResults, err := j.Client.QueryRange(ctx,
		`kube_service_status_load_balancer_ingress`,
		j.Start, j.End, "1h")
	if err != nil {
		return err
	}

	namespaceMap, err := j.NamespaceRepo.GetNamespaceMap(ctx)
	if err != nil {
		return err
	}

	type lbEntry struct {
		namespace   string
		hostname    string
		activeHours float64
	}
	lbs := make(map[string]*lbEntry) // key = service name

	for _, r := range activeResults {
		svc := r.Metric["service"]
		ns := r.Metric["namespace"]
		if svc == "" {
			continue
		}
		if lbs[svc] == nil {
			lbs[svc] = &lbEntry{namespace: ns}
		}
		var count float64
		for _, pair := range r.Values {
			if len(pair) < 2 {
				continue
			}
			if v, ok := pair[1].(string); ok && v == "1" {
				count++
			}
		}
		lbs[svc].activeHours = count * 5.0 / 60.0
	}

	for _, r := range ingressResults {
		svc := r.Metric["service"]
		if svc == "" {
			continue
		}
		if lbs[svc] == nil {
			continue
		}
		if h := r.Metric["hostname"]; h != "" {
			lbs[svc].hostname = h
		}
	}

	labelsExist, _ := j.LabelRepo.ExistsForDate(ctx, clusterID, date)

	n := 0
	for svcName, e := range lbs {
		nsID := ""
		if e.namespace != "" {
			nsKey := j.ClusterName + ":" + e.namespace
			if id, ok := namespaceMap[nsKey]; ok {
				nsID = id
			}
		}

		lbType := detectLBType(e.hostname)

		if err := j.Repo.Upsert(ctx, db.LBMetricsInput{
			ClusterID:   clusterID,
			NamespaceID: nsID,
			Date:        date,
			ServiceName: svcName,
			LBType:      lbType,
			Hostname:    e.hostname,
			ActiveHours: e.activeHours,
		}); err != nil {
			log.Printf("warn: lb_metrics upsert %s: %v", svcName, err)
			continue
		}

		if !labelsExist {
			if err := j.LabelRepo.Upsert(ctx, db.LBLabelInput{
				ClusterID:   clusterID,
				ServiceName: svcName,
				Date:        date,
				Namespace:   e.namespace,
				Hostname:    e.hostname,
				LBType:      lbType,
			}); err != nil {
				log.Printf("warn: lb_labels upsert %s: %v", svcName, err)
			}
		}
		n++
	}
	log.Printf("lb_metrics upserted: %d", n)
	return nil
}

// detectLBType infers AWS LB type from the DNS hostname — mirrors prod_test.py logic.
func detectLBType(hostname string) string {
	if hostname == "" {
		return "alb"
	}
	// NLB: *.elb.<region>.amazonaws.com — "elb" appears before the region segment
	if regexp.MustCompile(`\.elb\.(us|eu|ap|ca|sa|me|af|il)-`).MatchString(hostname) {
		return "nlb"
	}
	// ALB first segment ends with a large integer after a dash
	first := hostname
	if idx := len(hostname); idx > 0 {
		for i, c := range hostname {
			if c == '.' {
				first = hostname[:i]
				break
			}
		}
	}
	if regexp.MustCompile(`-\d{6,}$`).MatchString(first) {
		return "alb"
	}
	return "elb"
}
