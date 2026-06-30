package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
)

func NewRouter(pool *pgxpool.Pool) *chi.Mux {
	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(corsMiddleware)

	dashboard := &DashboardHandler{Pool: pool}
	clusters := &ClusterHandler{Pool: pool}
	efficiency := &EfficiencyHandler{Pool: pool}
	explorer := &CostExplorerHandler{Pool: pool}
	alloc := &AllocationHandler{Pool: pool}
	assets := &AssetHandler{Pool: pool}
	network := &NetworkHandler{Pool: pool}

	r.Route("/api/v1", func(r chi.Router) {
		// Dashboard
		r.Get("/dashboard/summary", dashboard.Summary)
		r.Get("/dashboard/cost-trend", dashboard.CostTrend)
		r.Get("/dashboard/top-namespaces", dashboard.TopNamespaces)

		// Clusters
		r.Get("/clusters", clusters.List)
		r.Get("/clusters/{clusterID}", clusters.Get)
		r.Get("/debug/cluster-dates", clusters.DebugDates)

		// Efficiency
		r.Get("/efficiency/summary", efficiency.Summary)
		r.Get("/efficiency/namespaces", efficiency.Namespaces)

		// Cost Explorer
		r.Get("/cost-explorer/namespaces", explorer.Namespaces)
		r.Get("/cost-explorer/workloads", explorer.Workloads)
		r.Get("/cost-explorer/workloads/{workloadID}", explorer.WorkloadDetail)

		// Cost Allocations
		r.Get("/allocations/keys", alloc.Keys)
		r.Get("/allocations", alloc.Breakdown)

		// Assets
		r.Get("/assets/summary", assets.Summary)
		r.Get("/assets", assets.List)

		// Network
		r.Get("/network/summary", network.Summary)
		r.Get("/network/by-namespace", network.ByNamespace)
	})

	return r
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "http://localhost:5173")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == "OPTIONS" {
			w.WriteHeader(204)
			return
		}
		next.ServeHTTP(w, r)
	})
}
