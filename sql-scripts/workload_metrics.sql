CREATE TABLE workload_metrics (
    workload_id UUID NOT NULL,
    timestamp TIMESTAMPTZ NOT NULL,

    cpu_used_cores NUMERIC,
    cpu_requested_cores NUMERIC,
    memory_used_gb NUMERIC,
    memory_requested_gb NUMERIC,

    created_at TIMESTAMPTZ DEFAULT NOW(),

    CONSTRAINT fk_workload_metrics_workload
        FOREIGN KEY(workload_id)
        REFERENCES workloads(id)
        ON DELETE CASCADE,

    CONSTRAINT workload_metrics_pk
        PRIMARY KEY(workload_id, timestamp)
);


-- INSERT INTO workload_metrics (
--     workload_id,
--     timestamp,
--     cpu_used_cores,
--     cpu_requested_cores,
--     memory_used_gb,
--     memory_requested_gb
-- )
-- VALUES ($1,$2,$3,$4,$5,$6)
-- ON CONFLICT (workload_id, timestamp)
-- DO UPDATE SET
--     cpu_used_cores = EXCLUDED.cpu_used_cores,
--     cpu_requested_cores = EXCLUDED.cpu_requested_cores,
--     memory_used_gb = EXCLUDED.memory_used_gb,
--     memory_requested_gb = EXCLUDED.memory_requested_gb;