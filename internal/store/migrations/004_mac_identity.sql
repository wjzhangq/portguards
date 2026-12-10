-- Clients are identified by the MAC of the NIC used to reach the server and
-- must be approved by an admin. Client tokens are removed (protocol.md 3).
-- Runs with foreign_keys OFF so rebuilding clients does not cascade.
CREATE TABLE clients_new (
    id               TEXT PRIMARY KEY,
    mac              TEXT NOT NULL DEFAULT '',
    approval         TEXT NOT NULL DEFAULT 'pending',
    approved_by      TEXT NOT NULL DEFAULT '',
    approved_at      INTEGER,
    client_ip        TEXT NOT NULL DEFAULT '',
    machine_id       TEXT NOT NULL DEFAULT '',
    hostname         TEXT NOT NULL DEFAULT '',
    agent_version    TEXT NOT NULL DEFAULT '',
    kernel           TEXT NOT NULL DEFAULT '',
    interfaces       TEXT NOT NULL DEFAULT '[]',
    capabilities     TEXT NOT NULL DEFAULT '{}',
    protected_ports  TEXT NOT NULL DEFAULT '[]',
    remote_addr      TEXT NOT NULL DEFAULT '',
    remark           TEXT NOT NULL DEFAULT '',
    self_service     INTEGER NOT NULL DEFAULT 0,
    policy           TEXT NOT NULL,
    has_policy       INTEGER NOT NULL DEFAULT 1,
    revision         INTEGER NOT NULL DEFAULT 0,
    applied_revision INTEGER NOT NULL DEFAULT 0,
    acked_seq        INTEGER NOT NULL DEFAULT 0,
    ssh_acked_seq    INTEGER NOT NULL DEFAULT 0,
    ssh_dropped      INTEGER NOT NULL DEFAULT 0,
    sync_error       TEXT NOT NULL DEFAULT '',
    alert            TEXT NOT NULL DEFAULT '',
    offline_reason   TEXT NOT NULL DEFAULT '',
    created_at       INTEGER NOT NULL,
    last_seen_at     INTEGER
);

-- Existing clients stay approved; their MAC is bound on the next hello
-- from the same client_ip.
INSERT INTO clients_new (id, approval, client_ip, machine_id, hostname, agent_version, kernel, interfaces,
    capabilities, protected_ports, remote_addr, remark, self_service, policy, has_policy, revision,
    applied_revision, acked_seq, sync_error, alert, offline_reason, created_at, last_seen_at)
SELECT id, 'approved', client_ip, machine_id, hostname, agent_version, kernel, interfaces,
    capabilities, protected_ports, remote_addr, remark, self_service, policy, has_policy, revision,
    applied_revision, acked_seq, sync_error, alert, offline_reason, created_at, last_seen_at
FROM clients;

DROP TABLE clients;
ALTER TABLE clients_new RENAME TO clients;
CREATE UNIQUE INDEX clients_mac ON clients(mac) WHERE mac <> '';
CREATE INDEX clients_ip ON clients(client_ip);

DROP TABLE client_tokens;

CREATE TABLE ssh_events (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    client_id       TEXT NOT NULL,
    seq             INTEGER NOT NULL,
    at              INTEGER NOT NULL,
    result          TEXT NOT NULL,
    user            TEXT NOT NULL DEFAULT '',
    src_ip          TEXT NOT NULL DEFAULT '',
    src_port        INTEGER NOT NULL DEFAULT 0,
    method          TEXT NOT NULL DEFAULT '',
    key_fingerprint TEXT NOT NULL DEFAULT '',
    reason          TEXT NOT NULL DEFAULT '',
    sshd_pid        INTEGER NOT NULL DEFAULT 0,
    received_at     INTEGER NOT NULL,
    UNIQUE (client_id, seq, at, sshd_pid)
);
CREATE INDEX ssh_events_client ON ssh_events(client_id, at);
CREATE INDEX ssh_events_received ON ssh_events(received_at);
