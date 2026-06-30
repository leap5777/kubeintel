-- Add region and cloud_provider to prometheus_sources.
-- Both are detected automatically from the Prometheus endpoint on first scrape
-- and stored here so subsequent runs skip the detection query.
--
-- region        — AWS/GCP/Azure region code, e.g. "ap-south-1", "us-central1"
-- cloud_provider— "aws" | "gcp" | "azure" | "unknown"

ALTER TABLE prometheus_sources
    ADD COLUMN IF NOT EXISTS region         TEXT,
    ADD COLUMN IF NOT EXISTS cloud_provider TEXT;
