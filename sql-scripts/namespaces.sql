CREATE TABLE namespaces (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    cluster_id UUID NOT NULL,
    name TEXT NOT NULL,
    created_at TIMESTAMPTZ DEFAULT NOW(),

    CONSTRAINT fk_namespace_cluster
        FOREIGN KEY(cluster_id)
        REFERENCES clusters(id)
        ON DELETE CASCADE,

    CONSTRAINT unique_namespace_per_cluster
        UNIQUE(cluster_id, name)
);
-- INSERT INTO namespaces (cluster_id, name)
-- VALUES ($1, $2)
-- ON CONFLICT (cluster_id, name)
-- DO NOTHING
-- RETURNING id;