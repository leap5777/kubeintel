CREATE TABLE nodes (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    cluster_id UUID NOT NULL,
    name TEXT NOT NULL,
    instance_type TEXT,
    created_at TIMESTAMPTZ DEFAULT NOW(),

    CONSTRAINT fk_node_cluster
        FOREIGN KEY(cluster_id)
        REFERENCES clusters(id)
        ON DELETE CASCADE,

    CONSTRAINT unique_node_per_cluster
        UNIQUE(cluster_id, name)
);