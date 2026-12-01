-- Postgres schema for when the file store is swapped out (store.Store interface).
-- Requires adding a driver (e.g. github.com/jackc/pgx/v5) and a PgStore implementation.

CREATE TABLE users (
    id                 TEXT PRIMARY KEY,           -- X user id
    username           TEXT NOT NULL,
    name               TEXT NOT NULL DEFAULT '',
    email              TEXT NOT NULL DEFAULT '',
    timezone           TEXT NOT NULL DEFAULT 'UTC',
    niche              TEXT NOT NULL DEFAULT '',
    plan               TEXT NOT NULL DEFAULT 'free',
    access_token_enc   TEXT NOT NULL DEFAULT '',
    refresh_token_enc  TEXT NOT NULL DEFAULT '',
    token_expiry       TIMESTAMPTZ,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE reports (
    id            TEXT PRIMARY KEY,
    user_id       TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    window_key    TEXT NOT NULL,
    partial       BOOLEAN NOT NULL DEFAULT false,
    shared        BOOLEAN NOT NULL DEFAULT false,
    generated_at  TIMESTAMPTZ NOT NULL,
    x_post_reads  BIGINT NOT NULL DEFAULT 0,
    x_cost_usd    NUMERIC(10,4) NOT NULL DEFAULT 0,
    body          JSONB NOT NULL,                  -- full report.Report
    UNIQUE (user_id, window_key)                   -- one report per window, enforced by the DB
);
CREATE INDEX reports_user_generated ON reports (user_id, generated_at DESC);

CREATE TABLE niche_scans (
    niche   TEXT NOT NULL,
    week    TEXT NOT NULL,
    trends  JSONB NOT NULL,
    PRIMARY KEY (niche, week)
);
