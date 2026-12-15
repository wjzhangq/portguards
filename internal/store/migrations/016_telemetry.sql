-- Incremental monitor samples, inbound session counts, outbound summary,
-- NFLOG health, and detected gateway / Docker topology (protocol.md 7.8-7.11, 7.3).

CREATE TABLE sample_events (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    client_id   TEXT NOT NULL,
    port        INTEGER NOT NULL,
    ip          TEXT NOT NULL,
    mac         TEXT NOT NULL DEFAULT '',
    count       INTEGER NOT NULL,
    blacklisted INTEGER NOT NULL,
    first_seen  INTEGER NOT NULL,
    last_seen   INTEGER NOT NULL,
    received_at INTEGER NOT NULL
);
CREATE INDEX sample_events_client ON sample_events(client_id, last_seen);
CREATE INDEX sample_events_received ON sample_events(received_at);

CREATE TABLE sample_overflow (
    client_id TEXT PRIMARY KEY,
    dropped   INTEGER NOT NULL,
    at        INTEGER NOT NULL
);

CREATE TABLE session_ports (
    client_id        TEXT NOT NULL,
    port             INTEGER NOT NULL,
    tcp_established  INTEGER NOT NULL,
    udp              INTEGER NOT NULL,
    sources          INTEGER NOT NULL,
    reported_at      INTEGER NOT NULL,
    PRIMARY KEY (client_id, port)
);

CREATE TABLE egress_summary (
    client_id     TEXT PRIMARY KEY,
    interval_secs INTEGER NOT NULL,
    new_tcp       INTEGER NOT NULL,
    new_udp       INTEGER NOT NULL,
    established   INTEGER NOT NULL,
    by_dport      TEXT NOT NULL,
    reported_at   INTEGER NOT NULL
);

CREATE TABLE sampling_health (
    client_id              TEXT PRIMARY KEY,
    available              INTEGER NOT NULL,
    nflog_group            INTEGER,
    access_rate            INTEGER NOT NULL,
    access_events_enabled  INTEGER NOT NULL,
    overruns               INTEGER NOT NULL,
    reported_at            INTEGER NOT NULL
);

CREATE TABLE client_topology (
    client_id     TEXT PRIMARY KEY,
    gateway_macs  TEXT NOT NULL,
    docker_nets   TEXT NOT NULL,
    reported_at   INTEGER NOT NULL
);
