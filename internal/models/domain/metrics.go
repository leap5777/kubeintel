package domain

import "time"

type NamespaceMetric struct {
	Cluster   string
	Namespace string
	Timestamp time.Time

	CPUUsed      float64
	CPURequested float64
	MemoryUsedGB float64
	MemoryReqGB  float64
	StorageGB    float64
	GPURequested float64
}

type WorkloadMetric struct {
	Cluster   string
	Namespace string
	Workload  string
	Timestamp time.Time

	CPUUsed      float64
	CPURequested float64
	MemoryUsedGB float64
	MemoryReqGB  float64
}
