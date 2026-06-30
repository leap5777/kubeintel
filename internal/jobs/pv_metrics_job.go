package jobs

import (
	"context"
	"log"
	"time"

	"kubeintel/internal/db"
	"kubeintel/internal/prometheus"
)

// PVMetricsJob scrapes PersistentVolume capacity, storageclass, active hours,
// and namespace mapping for a calendar day and stores them in pv_daily_costs
// and pv_labels (cost column left 0 — filled by the cost engine later).
type PVMetricsJob struct {
	Client        *prometheus.Client
	Repo          *db.PVMetricsRepo
	LabelRepo     *db.PVLabelRepo
	ClusterRepo   *db.ClusterRepo
	NamespaceRepo *db.NamespaceRepo
	Start         time.Time
	End           time.Time
	ClusterName   string
}

func (j *PVMetricsJob) Run(ctx context.Context) error {
	clusterMap, err := j.ClusterRepo.GetClusterMap(ctx)
	if err != nil {
		return err
	}
	clusterID, ok := clusterMap[j.ClusterName]
	if !ok && j.ClusterName != "" {
		log.Printf("warn: pv_metrics: cluster %q not found in DB", j.ClusterName)
		return nil
	}
	// For federated sources use the first cluster found (map will have one entry per cluster)
	if clusterID == "" {
		for _, id := range clusterMap {
			clusterID = id
			break
		}
	}

	date := time.Date(j.Start.Year(), j.Start.Month(), j.Start.Day(), 0, 0, 0, 0, time.UTC)

	if ok, err := j.Repo.HasDataForDate(ctx, clusterID, date); err == nil && ok {
		log.Printf("pv_metrics: data exists for %s, skipping", date.Format("2006-01-02"))
		return nil
	}

	step := "5m"

	// PV capacity in bytes
	capResults, err := j.Client.QueryRange(ctx,
		`kube_persistentvolume_capacity_bytes`,
		j.Start, j.End, step)
	if err != nil {
		return err
	}

	// PV info: storageclass
	infoResults, err := j.Client.QueryRange(ctx,
		`kube_persistentvolume_info`,
		j.Start, j.End, "1h")
	if err != nil {
		return err
	}

	// Active hours: count samples where PV was Bound × 5m ÷ 60
	activeResults, err := j.Client.QueryRange(ctx,
		`kube_persistentvolume_status_phase{phase="Bound"}`,
		j.Start, j.End, step)
	if err != nil {
		return err
	}

	// PVC→namespace mapping
	pvcResults, err := j.Client.QueryRange(ctx,
		`kube_persistentvolumeclaim_info`,
		j.Start, j.End, "1h")
	if err != nil {
		return err
	}

	namespaceMap, err := j.NamespaceRepo.GetNamespaceMap(ctx)
	if err != nil {
		return err
	}

	type pvEntry struct {
		storageClass string
		ebsVolumeID  string
		pvcName      string
		sizeGB       float64
		activeHours  float64
		namespace    string
		phase        string
	}
	pvs := make(map[string]*pvEntry) // key = pv name

	// PV capacity
	for _, r := range capResults {
		pv := r.Metric["persistentvolume"]
		if pv == "" {
			continue
		}
		if pvs[pv] == nil {
			pvs[pv] = &pvEntry{}
		}
		pvs[pv].sizeGB = avgRangeValues(r.Values) / (1024 * 1024 * 1024)
	}

	// Storageclass, EBS volume ID from info
	for _, r := range infoResults {
		pv := r.Metric["persistentvolume"]
		if pv == "" {
			continue
		}
		if pvs[pv] == nil {
			pvs[pv] = &pvEntry{}
		}
		if sc := r.Metric["storageclass"]; sc != "" {
			pvs[pv].storageClass = sc
		}
		if eid := r.Metric["ebs_volume_id"]; eid != "" {
			pvs[pv].ebsVolumeID = eid
		}
	}

	// Active hours + phase
	for _, r := range activeResults {
		pv := r.Metric["persistentvolume"]
		if pv == "" {
			continue
		}
		if pvs[pv] == nil {
			pvs[pv] = &pvEntry{}
		}
		pvs[pv].phase = "Bound"
		var count float64
		for _, pair := range r.Values {
			if len(pair) < 2 {
				continue
			}
			if v, ok := pair[1].(string); ok && v == "1" {
				count++
			}
		}
		pvs[pv].activeHours = count * 5.0 / 60.0
	}

	// PVC→namespace + pvc name
	for _, r := range pvcResults {
		pv := r.Metric["volumename"]
		ns := r.Metric["namespace"]
		pvcName := r.Metric["persistentvolumeclaim"]
		if pv == "" {
			continue
		}
		if pvs[pv] != nil {
			if ns != "" {
				pvs[pv].namespace = ns
			}
			if pvcName != "" {
				pvs[pv].pvcName = pvcName
			}
		}
	}

	labelsExist, _ := j.LabelRepo.ExistsForDate(ctx, clusterID, date)

	n := 0
	for pvName, e := range pvs {
		if e.sizeGB == 0 {
			continue
		}

		nsID := ""
		if e.namespace != "" {
			nsKey := j.ClusterName + ":" + e.namespace
			if id, ok := namespaceMap[nsKey]; ok {
				nsID = id
			}
		}

		if err := j.Repo.Upsert(ctx, db.PVMetricsInput{
			ClusterID:    clusterID,
			NamespaceID:  nsID,
			Date:         date,
			PVName:       pvName,
			StorageClass: e.storageClass,
			SizeGB:       e.sizeGB,
			ActiveHours:  e.activeHours,
		}); err != nil {
			log.Printf("warn: pv_metrics upsert %s: %v", pvName, err)
			continue
		}

		if !labelsExist {
			if err := j.LabelRepo.Upsert(ctx, db.PVLabelInput{
				ClusterID:    clusterID,
				PVName:       pvName,
				Date:         date,
				StorageClass: e.storageClass,
				EBSVolumeID:  e.ebsVolumeID,
				PVCName:      e.pvcName,
				Namespace:    e.namespace,
				Phase:        e.phase,
			}); err != nil {
				log.Printf("warn: pv_labels upsert %s: %v", pvName, err)
			}
		}
		n++
	}
	log.Printf("pv_metrics upserted: %d", n)
	return nil
}
