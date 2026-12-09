CREATE TABLE users (
    itcode        TEXT PRIMARY KEY,
    is_admin      INTEGER NOT NULL DEFAULT 0,
    created_at    INTEGER NOT NULL,
    last_login_at INTEGER,
    last_login_ip TEXT NOT NULL DEFAULT ''
);

CREATE TABLE client_tokens (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    name         TEXT NOT NULL,
    token_hash   TEXT NOT NULL UNIQUE,
    status       TEXT NOT NULL,
    created_by   TEXT NOT NULL,
    created_at   INTEGER NOT NULL,
    last_used_at INTEGER
);

CREATE TABLE api_tokens (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    name         TEXT NOT NULL,
    token_hash   TEXT NOT NULL UNIQUE,
    itcode       TEXT NOT NULL,
    status       TEXT NOT NULL,
    expires_at   INTEGER,
    created_at   INTEGER NOT NULL,
    last_used_at INTEGER
);

CREATE TABLE clients (
    id               TEXT PRIMARY KEY,
    client_ip        TEXT NOT NULL UNIQUE,
    machine_id       TEXT NOT NULL DEFAULT '',
    hostname         TEXT NOT NULL DEFAULT '',
    agent_version    TEXT NOT NULL DEFAULT '',
    kernel           TEXT NOT NULL DEFAULT '',
    interfaces       TEXT NOT NULL DEFAULT '[]',
    capabilities     TEXT NOT NULL DEFAULT '{}',
    protected_ports  TEXT NOT NULL DEFAULT '[]',
    token_id         INTEGER NOT NULL DEFAULT 0,
    remote_addr      TEXT NOT NULL DEFAULT '',
    remark           TEXT NOT NULL DEFAULT '',
    self_service     INTEGER NOT NULL DEFAULT 0,
    policy           TEXT NOT NULL,
    revision         INTEGER NOT NULL DEFAULT 0,
    applied_revision INTEGER NOT NULL DEFAULT 0,
    acked_seq        INTEGER NOT NULL DEFAULT 0,
    sync_error       TEXT NOT NULL DEFAULT '',
    alert            TEXT NOT NULL DEFAULT '',
    created_at       INTEGER NOT NULL,
    last_seen_at     INTEGER
);

CREATE TABLE applications (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    itcode       TEXT NOT NULL,
    client_id    TEXT NOT NULL REFERENCES clients(id) ON DELETE CASCADE,
    port         INTEGER NOT NULL,
    target_type  TEXT NOT NULL,
    target_value TEXT NOT NULL,
    created_at   INTEGER NOT NULL,
    last_hit_at  INTEGER,
    expires_at   INTEGER NOT NULL
);
CREATE INDEX applications_itcode ON applications(itcode);
CREATE INDEX applications_client ON applications(client_id, port);
CREATE INDEX applications_expires ON applications(expires_at);

CREATE TABLE stats (
    client_id   TEXT NOT NULL,
    port        INTEGER NOT NULL,
    ts          INTEGER NOT NULL,
    boot_id     TEXT NOT NULL,
    allowed     INTEGER NOT NULL,
    dropped     INTEGER NOT NULL,
    blacklisted INTEGER NOT NULL
);
CREATE INDEX stats_lookup ON stats(client_id, port, ts);
CREATE INDEX stats_ts ON stats(ts);

CREATE TABLE audit_logs (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    ts        INTEGER NOT NULL,
    actor     TEXT NOT NULL,
    client_id TEXT NOT NULL DEFAULT '',
    action    TEXT NOT NULL,
    detail    TEXT NOT NULL DEFAULT '{}',
    ok        INTEGER NOT NULL
);
CREATE INDEX audit_ts ON audit_logs(ts);
CREATE INDEX audit_client ON audit_logs(client_id, ts);
CREATE INDEX audit_actor ON audit_logs(actor, ts);
