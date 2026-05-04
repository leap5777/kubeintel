CREATE TABLE namespace_metrics (
    namespace_id UUID NOT NULL,
    timestamp TIMESTAMPTZ NOT NULL,

    cpu_used_cores NUMERIC,
    cpu_requested_cores NUMERIC,
    memory_used_gb NUMERIC,
    memory_requested_gb NUMERIC,
    storage_gb NUMERIC,
    gpu_requested NUMERIC,

    created_at TIMESTAMPTZ DEFAULT NOW(),

    CONSTRAINT fk_namespace_metrics_namespace
        FOREIGN KEY(namespace_id)
        REFERENCES namespaces(id)
        ON DELETE CASCADE,

    CONSTRAINT namespace_metrics_pk
        PRIMARY KEY(namespace_id, timestamp)
);

-- INSERT INTO namespace_metrics (
--     namespace_id,
--     timestamp,
--     cpu_used_cores,
--     cpu_requested_cores,
--     memory_used_gb,
--     memory_requested_gb,
--     storage_gb,
--     gpu_requested
-- )
-- VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
-- ON CONFLICT (namespace_id, timestamp)
-- DO UPDATE SET
--     cpu_used_cores = EXCLUDED.cpu_used_cores,
--     cpu_requested_cores = EXCLUDED.cpu_requested_cores,
--     memory_used_gb = EXCLUDED.memory_used_gb,
--     memory_requested_gb = EXCLUDED.memory_requested_gb,
--     storage_gb = EXCLUDED.storage_gb,
--     gpu_requested = EXCLUDED.gpu_requested;