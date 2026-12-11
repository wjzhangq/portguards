-- Upgrade packages, upgrade records, and download tokens (protocol.md 8.6).
-- upgrades_active allows at most one in-flight upgrade per client.

CREATE TABLE upgrade_packages (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    version     TEXT NOT NULL,
    arch        TEXT NOT NULL,
    sha256      TEXT NOT NULL,
    size        INTEGER NOT NULL,
    filename    TEXT NOT NULL DEFAULT '',
    uploaded_by TEXT NOT NULL,
    created_at  INTEGER NOT NULL,
    UNIQUE (version, arch)
);

CREATE TABLE upgrades (
    id           TEXT PRIMARY KEY,
    client_id    TEXT NOT NULL REFERENCES clients(id) ON DELETE CASCADE,
    package_id   INTEGER NOT NULL REFERENCES upgrade_packages(id),
    from_version TEXT NOT NULL DEFAULT '',
    to_version   TEXT NOT NULL,
    status       TEXT NOT NULL,
    stage        TEXT NOT NULL DEFAULT '',
    error        TEXT NOT NULL DEFAULT '',
    operator     TEXT NOT NULL,
    created_at   INTEGER NOT NULL,
    sent_at      INTEGER,
    finished_at  INTEGER
);

CREATE INDEX upgrades_client ON upgrades(client_id, created_at);
CREATE UNIQUE INDEX upgrades_active ON upgrades(client_id)
    WHERE status IN ('queued', 'sent', 'restarting');

CREATE TABLE download_tokens (
    hash        TEXT PRIMARY KEY,
    upgrade_id  TEXT NOT NULL REFERENCES upgrades(id) ON DELETE CASCADE,
    client_id   TEXT NOT NULL,
    expires_at  INTEGER NOT NULL,
    downloads   INTEGER NOT NULL DEFAULT 0
);
