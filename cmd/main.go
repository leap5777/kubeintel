package main

import (
	"context"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"kubeintel/internal/api"
	"kubeintel/internal/costengine"
	"kubeintel/internal/db"
	"kubeintel/internal/ingestion"
	"kubeintel/internal/jobs"
	"kubeintel/internal/pricing"
	"kubeintel/internal/prometheus"
	"kubeintel/internal/util"
)

const defaultLookbackDays = 15

func main() {
	cfg := db.Config{
		Host:     "localhost",
		Port:     5433,
		User:     "postgres",
		Password: "root",
		DBName:   "kubeintel",
	}

	pool, err := db.NewPool(cfg)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	// Start HTTP API server
	router := api.NewRouter(pool)
	srv := &http.Server{Addr: ":8080", Handler: router}
	go func() {
		log.Printf("API server listening on :8080")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("API server error: %v", err)
		}
	}()

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	redisClient := pricing.NewRedisClient("localhost:6379")
	if redisClient != nil {
		defer redisClient.Close()
	}

	pricingSvc := pricing.NewService(pricing.NewFetcher(), pricing.NewRepository(pool), redisClient)
	pricingSvc.FetchOnce(ctx)

	sourceRepo := &db.PrometheusSourceRepo{Pool: pool}
	sources, err := sourceRepo.AllEnabled(ctx)
	if err != nil {
		log.Fatalf("failed to load prometheus sources: %v", err)
	}
	if len(sources) == 0 {
		log.Fatal("no enabled prometheus sources found in prometheus_sources table")
	}

	labelRepo := &db.LabelRepo{Pool: pool}
	cloudAccountRepo := &db.CloudAccountRepo{Pool: pool}
	clusterRepo := &db.ClusterRepo{Pool: pool}
	namespaceRepo := &db.NamespaceRepo{Pool: pool}
	workloadRepo := &db.WorkloadRepo{Pool: pool}
	nodeRepo := &db.NodeRepo{Pool: pool}
	namespaceMetricsRepo := &db.NamespaceMetricsRepo{Pool: pool}
	workloadMetricsRepo := &db.WorkloadMetricsRepo{Pool: pool}
	nodeMetricsRepo := &db.NodeMetricsRepo{Pool: pool}
	pvMetricsRepo := &db.PVMetricsRepo{Pool: pool}
	pvLabelRepo := &db.PVLabelRepo{Pool: pool}
	lbMetricsRepo := &db.LBMetricsRepo{Pool: pool}
	lbLabelRepo := &db.LBLabelRepo{Pool: pool}
	clusterLabelRepo := &db.ClusterLabelRepo{Pool: pool}

	yesterday := time.Now().UTC().AddDate(0, 0, -1)

	for _, src := range sources {
		log.Printf("ingestion start: source=%s type=%s url=%s", src.Name, src.SourceType, src.URL)

		auth := prometheus.Auth{Type: prometheus.AuthType(src.AuthType)}
		switch auth.Type {
		case prometheus.AuthBearer:
			if src.BearerToken != nil {
				auth.BearerToken = *src.BearerToken
			}
		case prometheus.AuthBasic:
			if src.Username != nil {
				auth.Username = *src.Username
			}
			if src.Password != nil {
				auth.Password = *src.Password
			}
		}

		client := prometheus.NewClientFromAuth(src.URL, auth)

		// ── Step 1: detect region + cloud provider, derive timezone ──────────
		tz := src.Timezone
		if src.Region == nil || *src.Region == "" {
			region, provider, err := client.DetectEndpointInfo(ctx)
			if err != nil {
				log.Printf("warn: endpoint detection failed for %s: %v", src.Name, err)
			} else if region != "" {
				tz = util.RegionToIANA(region)
				log.Printf("detected region=%s provider=%s timezone=%s source=%s",
					region, provider, tz, src.Name)
				if err := sourceRepo.UpdateDetectedInfo(ctx, src.ID, region, provider, tz); err != nil {
					log.Printf("warn: failed to persist detected info for %s: %v", src.Name, err)
				}
			}
		}
		if tz == "" {
			tz = "UTC"
		}

		// Compute yesterday's UTC window now — needed for both cluster validation
		// and the entity DAG / per-day loop below.
		ydayStart, ydayEnd, err := util.DayWindow(yesterday, tz)
		if err != nil {
			log.Printf("warn: DayWindow failed for tz=%s: %v — falling back to UTC", tz, err)
			ydayStart, ydayEnd, _ = util.DayWindow(yesterday, "UTC")
		}

		// ── Step 2: resolve cluster name for single-cluster sources ───────────
		// Priority order:
		//   a) cluster_id already stored → look up name from DB (fastest path)
		//   b) cluster_id not stored → generate "{provider}-{region}-{salt}"
		//      verified unique in the DB, pass as ClusterName fallback so the
		//      entity DAG can create the cluster record under that name.
		// For 'federated' sources the cluster label in metrics is authoritative.
		clusterName := ""
		if src.SourceType == "single" {
			if src.ClusterID != nil {
				name, err := clusterRepo.GetClusterNameByID(ctx, *src.ClusterID)
				if err != nil {
					log.Printf("warn: could not resolve cluster name for source %s: %v", src.Name, err)
				} else {
					// Validate: check that at least one node from this Prometheus
					// endpoint exists in the DB under the resolved cluster name.
					// If not, the stored cluster_id points to the wrong cluster
					// (e.g. linked to a different source's cluster by mistake).
					nodeMap, _ := nodeRepo.GetNodeMapByClusterName(ctx, name)
					promNodes, _ := client.QueryRange(ctx, `kube_node_info`, ydayStart, ydayEnd, "1h")
					matched := false
					for _, r := range promNodes {
						if _, ok := nodeMap[r.Metric["node"]]; ok {
							matched = true
							break
						}
					}
					if matched {
						clusterName = name
						log.Printf("cluster validated: name=%s source=%s", clusterName, src.Name)
					} else {
						log.Printf("warn: stored cluster_id for source %s resolves to %q but no matching nodes found — clearing and regenerating", src.Name, name)
						// Clear the wrong link so it gets regenerated below.
						_ = sourceRepo.UpdateClusterID(ctx, src.ID, "")
					}
				}
			}

			if clusterName == "" {
				provider := "cluster"
				if src.CloudProvider != nil && *src.CloudProvider != "" && *src.CloudProvider != "unknown" {
					provider = *src.CloudProvider
				}
				region := "unknown"
				if src.Region != nil && *src.Region != "" {
					region = *src.Region
				}
				generated, err := util.GenerateClusterName(ctx, provider, region, clusterRepo.NameExists)
				if err != nil {
					log.Printf("warn: could not generate cluster name for source %s: %v", src.Name, err)
				} else {
					clusterName = generated
					log.Printf("generated cluster name=%s for source %s", clusterName, src.Name)
				}
			}
		}

		// ── Step 3: build the 15-day window ending at yesterday ──────────────
		// Always cover the last 15 days. Each job independently checks its
		// own table and skips days where data already exists.
		fromDay := yesterday.AddDate(0, 0, -(defaultLookbackDays - 1))
		var days []time.Time
		for d := fromDay; !d.After(yesterday); d = d.AddDate(0, 0, 1) {
			days = append(days, d)
		}
		log.Printf("source %s: window %s → %s (%d days)",
			src.Name,
			days[0].Format("2006-01-02"),
			days[len(days)-1].Format("2006-01-02"),
			len(days))

		// Resolved fallback values for entity jobs — derived from endpoint detection.
		detectedProvider := ""
		if src.CloudProvider != nil {
			detectedProvider = *src.CloudProvider
		}
		detectedRegion := ""
		if src.Region != nil {
			detectedRegion = *src.Region
		}
		// Synthetic account id: "{provider}-{region}" — ensures cloud_accounts and
		// clusters rows are created even when provider_id in metrics omits account_id.
		syntheticAccount := detectedRegion
		if detectedProvider != "" && detectedRegion != "" {
			syntheticAccount = detectedProvider + "-" + detectedRegion
		}

		// ── Step 4: entity DAG — runs once against today's window ────────────
		entityDAG := ingestion.DAG{
			Nodes: map[string]*ingestion.Node{
				"cloud_accounts": {
					Name:         "cloud_accounts",
					Dependencies: []string{},
					Run: (&jobs.CloudAccountJob{
						Repo: cloudAccountRepo, Client: client,
						Start: ydayStart, End: ydayEnd,
						ClusterName:      clusterName,
						FallbackProvider: detectedProvider,
						FallbackRegion:   syntheticAccount,
					}).Run,
				},
				"clusters": {
					Name:         "clusters",
					Dependencies: []string{"cloud_accounts"},
					Run: (&jobs.ClusterJob{
						Repo: clusterRepo, Client: client,
						Start: ydayStart, End: ydayEnd,
						ClusterName:      clusterName,
						FallbackProvider: detectedProvider,
						FallbackRegion:   detectedRegion,
						FallbackAccount:  syntheticAccount,
					}).Run,
				},
				"namespaces": {
					Name:         "namespaces",
					Dependencies: []string{"clusters"},
					Run: (&jobs.NamespaceJob{
						Repo: namespaceRepo, Client: client, ClusterRepo: clusterRepo,
						Start: ydayStart, End: ydayEnd,
						ClusterName: clusterName,
					}).Run,
				},
				"workloads": {
					Name:         "workloads",
					Dependencies: []string{"namespaces"},
					Run: (&jobs.WorkloadJob{
						Repo: workloadRepo, Client: client, NamespaceRepo: namespaceRepo,
						Start: ydayStart, End: ydayEnd,
						ClusterName: clusterName,
					}).Run,
				},
				"nodes": {
					Name:         "nodes",
					Dependencies: []string{"clusters"},
					Run: (&jobs.NodeJob{
						Repo: nodeRepo, Client: client, ClusterRepo: clusterRepo,
						Start: ydayStart, End: ydayEnd,
						ClusterName: clusterName,
					}).Run,
				},
			},
		}
		entityDAG.Execute(ctx)

		// For single-cluster sources: store the cluster_id for the cluster
		// we actually discovered/created so future runs skip regeneration.
		// Look up specifically by clusterName — never take a random first entry.
		if src.SourceType == "single" && clusterName != "" {
			clusterMap, err := clusterRepo.GetClusterMap(ctx)
			if err == nil {
				if id, ok := clusterMap[clusterName]; ok {
					if err := sourceRepo.UpdateClusterID(ctx, src.ID, id); err != nil {
						log.Printf("warn: failed to store cluster_id for source %s: %v", src.Name, err)
					}
				}
			}
		}

		// ── Step 5: per-day metrics + labels ─────────────────────────────────
		for _, day := range days {
			select {
			case <-ctx.Done():
				log.Printf("interrupted, stopping ingestion for source %s", src.Name)
				goto nextSource
			default:
			}

			dayStart, dayEnd, err := util.DayWindow(day, tz)
			if err != nil {
				log.Printf("warn: DayWindow failed for day=%s tz=%s: %v", day.Format("2006-01-02"), tz, err)
				continue
			}
			log.Printf("ingesting day=%s window=[%s → %s]",
				day.Format("2006-01-02"),
				dayStart.Format(time.RFC3339), dayEnd.Format(time.RFC3339))

			if err := (&jobs.NamespaceMetricsJob{
				Repo: namespaceMetricsRepo, Client: client, NamespaceRepo: namespaceRepo,
				Start: dayStart, End: dayEnd, ClusterName: clusterName,
			}).Run(ctx); err != nil {
				log.Printf("warn: namespace_metrics day=%s: %v", day.Format("2006-01-02"), err)
			}

			if err := (&jobs.WorkloadMetricsJob{
				Repo: workloadMetricsRepo, Client: client, WorkloadRepo: workloadRepo,
				Start: dayStart, End: dayEnd, ClusterName: clusterName,
			}).Run(ctx); err != nil {
				log.Printf("warn: workload_metrics day=%s: %v", day.Format("2006-01-02"), err)
			}

			if err := (&jobs.NodeMetricsJob{
				Client: client, Repo: nodeMetricsRepo,
				NodeRepo: nodeRepo, ClusterRepo: clusterRepo,
				Start: dayStart, End: dayEnd, ClusterName: clusterName,
			}).Run(ctx); err != nil {
				log.Printf("warn: node_metrics day=%s: %v", day.Format("2006-01-02"), err)
			}

			if err := (&jobs.PVMetricsJob{
				Client: client, Repo: pvMetricsRepo, LabelRepo: pvLabelRepo,
				ClusterRepo: clusterRepo, NamespaceRepo: namespaceRepo,
				Start: dayStart, End: dayEnd, ClusterName: clusterName,
			}).Run(ctx); err != nil {
				log.Printf("warn: pv_metrics day=%s: %v", day.Format("2006-01-02"), err)
			}

			if err := (&jobs.LBMetricsJob{
				Client: client, Repo: lbMetricsRepo, LabelRepo: lbLabelRepo,
				ClusterRepo: clusterRepo, NamespaceRepo: namespaceRepo,
				Start: dayStart, End: dayEnd, ClusterName: clusterName,
			}).Run(ctx); err != nil {
				log.Printf("warn: lb_metrics day=%s: %v", day.Format("2006-01-02"), err)
			}

			if err := (&jobs.ClusterLabelJob{
				Client: client, Repo: clusterLabelRepo,
				ClusterRepo: clusterRepo, NodeRepo: nodeRepo,
				Start: dayStart, End: dayEnd, ClusterName: clusterName,
				FallbackRegion:        detectedRegion,
				FallbackCloudProvider: detectedProvider,
			}).Run(ctx); err != nil {
				log.Printf("warn: cluster_labels day=%s: %v", day.Format("2006-01-02"), err)
			}

			if err := (&jobs.LabelJob{
				Client: client, Timezone: tz, Date: day,
				WorkloadRepo: workloadRepo, NamespaceRepo: namespaceRepo,
				NodeRepo: nodeRepo, LabelRepo: labelRepo,
				ClusterName: clusterName,
			}).Run(ctx); err != nil {
				log.Printf("warn: label_job day=%s: %v", day.Format("2006-01-02"), err)
			}
		}

		// ── Step 6: cost engine — compute costs per day from ingested metrics ──
		{
		engine := &costengine.Engine{Pool: pool, PricingSvc: pricingSvc}
		clusterMap, err := clusterRepo.GetClusterMap(ctx)
		var costClusterID string
		if err != nil {
			log.Printf("warn: cost engine: could not get cluster map: %v", err)
		} else if id, ok := clusterMap[clusterName]; ok {
			costClusterID = id
		} else {
			log.Printf("warn: cost engine: cluster %q not found", clusterName)
		}
		for _, day := range days {
			select {
			case <-ctx.Done():
				goto nextSource
			default:
			}
			if costClusterID == "" {
				break
			}
			dayUTC := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
			if err := engine.Run(ctx, costClusterID, dayUTC, detectedRegion, detectedProvider); err != nil {
				log.Printf("warn: cost engine day=%s: %v", day.Format("2006-01-02"), err)
			}
		}
		}

		if err := sourceRepo.MarkScraped(ctx, src.ID); err != nil {
			log.Printf("warn: failed to update last_scraped_at for source %s: %v", src.Name, err)
		}

	nextSource:
	}

	log.Printf("ingestion complete; API server running on :8080 — waiting for shutdown signal")
	<-ctx.Done()
	log.Printf("shutting down API server")
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutCancel()
	srv.Shutdown(shutCtx)
}
