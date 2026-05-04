CREATE TABLE workloads (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    namespace_id UUID NOT NULL,
    name TEXT NOT NULL,
    type TEXT DEFAULT 'pod',
    created_at TIMESTAMPTZ DEFAULT NOW(),

    CONSTRAINT fk_workload_namespace
        FOREIGN KEY(namespace_id)
        REFERENCES namespaces(id)
        ON DELETE CASCADE,

    CONSTRAINT unique_workload_per_namespace
        UNIQUE(namespace_id, name)
);

-- INSERT INTO workloads (namespace_id, name)
-- VALUES ($1, $2)
-- ON CONFLICT (namespace_id, name)
-- DO NOTHING
-- RETURNING id;