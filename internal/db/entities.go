package db

import "time"

type kbCloudAccount struct {
	ID        string
	Provider  string
	AccountID string
	Name      *string
	CreatedAt time.Time
}

type Cluster struct {
	ID             string
	Name           string
	CloudAccountID string
	Region         *string
	Environment    *string
	LastSeen       *time.Time
	Status         *string
	CreatedAt      time.Time
}

type Namespace struct {
	ID        string
	ClusterID string
	Name      string
	CreatedAt time.Time
}

type Workload struct {
	ID          string
	NamespaceID string
	Name        string
	Type        string
	CreatedAt   time.Time
}

type Node struct {
	ID           string
	ClusterID    string
	Name         string
	InstanceType *string
	CreatedAt    time.Time
}

type Asset struct {
	ID             string
	CloudAccountID string
	ClusterID      *string
	Type           string
	Name           string
	ExternalID     *string
	Metadata       []byte
	CreatedAt      time.Time
}

type NamespaceMetricDB struct {
	NamespaceID string
	Timestamp   time.Time

	CPUUsed      *float64
	CPURequested *float64
	MemoryUsedGB *float64
	MemoryReqGB  *float64
	StorageGB    *float64
	GPURequested *float64
}

type WorkloadMetricDB struct {
	WorkloadID string
	Timestamp  time.Time

	CPUUsed      *float64
	CPURequested *float64
	MemoryUsedGB *float64
	MemoryReqGB  *float64
}
