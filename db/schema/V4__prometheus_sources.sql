-- Stores every Prometheus endpoint the ingestion pipeline can scrape.
-- Auth credentials are stored in plain text here; encrypt at rest via
-- Postgres column encryption or a secrets manager if required.

CREATE TABLE prometheus_sources (
    id              UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),

    -- Human-readable identifier e.g. "prod-ap-south-1", "staging-us-east-1"
    name            TEXT        NOT NULL,

    -- Full base URL including port, no trailing slash
    -- e.g. "http://13.126.6.96:9091"
    url             TEXT        NOT NULL,

    -- Optional link to the cluster this Prometheus scrapes.
    -- NULL means unknown / not yet associated.
    cluster_id      UUID,

    -- ── Authentication ────────────────────────────────────────────────────────
    -- auth_type drives which credential fields are used:
    --   'none'   → no Authorization header sent
    --   'bearer' → Authorization: Bearer <bearer_token>
    --   'basic'  → Authorization: Basic base64(<username>:<password>)
    auth_type       TEXT        NOT NULL DEFAULT 'none',
    bearer_token    TEXT,           -- populated when auth_type = 'bearer'
    username        TEXT,           -- populated when auth_type = 'basic'
    password        TEXT,           -- populated when auth_type = 'basic'

    -- ── State ─────────────────────────────────────────────────────────────────
    enabled         BOOLEAN     NOT NULL DEFAULT TRUE,
    last_scraped_at TIMESTAMPTZ,            -- updated after every successful ingestion run

    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    -- Each URL must be unique — prevents duplicate ingestion runs
    CONSTRAINT uq_prometheus_source_url UNIQUE (url),

    -- auth_type must be one of the three supported modes
    CONSTRAINT chk_prometheus_auth_type
        CHECK (auth_type IN ('none', 'bearer', 'basic')),

    -- bearer_token must be set when auth_type = 'bearer'
    CONSTRAINT chk_prometheus_bearer_token
        CHECK (auth_type <> 'bearer' OR bearer_token IS NOT NULL),

    -- both username and password must be set when auth_type = 'basic'
    CONSTRAINT chk_prometheus_basic_creds
        CHECK (auth_type <> 'basic' OR (username IS NOT NULL AND password IS NOT NULL)),

    CONSTRAINT fk_prometheus_source_cluster
        FOREIGN KEY (cluster_id)
        REFERENCES clusters(id)
        ON DELETE SET NULL
);

-- Fast lookup of all enabled sources (used at startup and on each ingestion tick)
CREATE INDEX idx_prometheus_sources_enabled ON prometheus_sources (enabled)
    WHERE enabled = TRUE;
