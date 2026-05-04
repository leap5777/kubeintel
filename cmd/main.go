package main

import (
	"context"
	"log"

	"kubeintel/internal/db"
	"kubeintel/internal/ingestion"
	"kubeintel/internal/jobs"
	"kubeintel/internal/prometheus"
)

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

	client := prometheus.NewClient(
		"http://13.126.6.96:9091",
		"68d9e20489509cc7690061c986de97894a83eee7c032e45604ff8925c566f08b",
	)
	cloudAccountrepo := &db.CloudAccountRepo{Pool: pool}
	cloudAccountJob := &jobs.CloudAccountJob{Repo: cloudAccountrepo, Client: client}

	clusterRepo := &db.ClusterRepo{Pool: pool}
	clusterJob := &jobs.ClusterJob{Repo: clusterRepo, Client: client}

	namespaceRepo := &db.NamespaceRepo{Pool: pool}
	namespaceJob := &jobs.NamespaceJob{Repo: namespaceRepo, Client: client, ClusterRepo: clusterRepo}

	workloadRepo := &db.WorkloadRepo{Pool: pool}
	workloadJob := &jobs.WorkloadJob{Repo: workloadRepo, Client: client, NamespaceRepo: namespaceRepo}

	nodeRepo := &db.NodeRepo{Pool: pool}
	nodeJob := &jobs.NodeJob{Repo: nodeRepo, Client: client, ClusterRepo: clusterRepo}

	namespaceMetricsRepo := &db.NamespaceMetricsRepo{Pool: pool}
	namespaceMetricsJob := &jobs.NamespaceMetricsJob{Repo: namespaceMetricsRepo, Client: client, NamespaceRepo: namespaceRepo}

	workloadMetrisRepo := &db.WorkloadMetricsRepo{Pool: pool}
	workloadMetricsJob := &jobs.WorkloadMetricsJob{Repo: workloadMetrisRepo, Client: client, WorkloadRepo: workloadRepo}

	dag := ingestion.DAG{
		Nodes: map[string]*ingestion.Node{
			"cloud_accounts": {
				Name:         "cloud_accounts",
				Dependencies: []string{},
				Run:          cloudAccountJob.Run,
			},
			"clusters": {
				Name:         "clusters",
				Dependencies: []string{"cloud_accounts"},
				Run:          clusterJob.Run,
			},
			"namespaces": {
				Name:         "namespaces",
				Dependencies: []string{"clusters"},
				Run:          namespaceJob.Run,
			},
			"workloads": {
				Name:         "workloads",
				Dependencies: []string{"namespaces"},
				Run:          workloadJob.Run,
			},
			"nodes": {
				Name:         "nodes",
				Dependencies: []string{"clusters"},
				Run:          nodeJob.Run,
			},
			"namespace_metrics": {
				Name:         "namespace_metrics",
				Dependencies: []string{"namespaces"},
				Run:          namespaceMetricsJob.Run,
			},
			"workload_metrics": {
				Name:         "workload_metrics",
				Dependencies: []string{"workloads"},
				Run:          workloadMetricsJob.Run,
			},
		},
	}

	dag.Execute(context.Background())

}
