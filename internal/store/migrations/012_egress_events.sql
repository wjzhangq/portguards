-- Outbound anomaly alerts (protocol.md 7.7). seq restarts when the
-- client daemon restarts, so rows are not unique on (client_id, seq).
-- A later chunk of the same report carries dropped=0 and must not clear
-- the overflow count stored in egress_overflow.
CREATE TABLE egress_events (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    client_id   TEXT NOT NULL,
    seq         INTEGER NOT NULL,
    kind        TEXT NOT NULL,
    dst         TEXT NOT NULL,
    dport       INTEGER NOT NULL,
    count       INTEGER NOT NULL DEFAULT 0,
    duration    INTEGER NOT NULL DEFAULT 0,
    at          INTEGER NOT NULL,
    received_at INTEGER NOT NULL
);
CREATE INDEX egress_events_client ON egress_events(client_id, at);
CREATE INDEX egress_events_received ON egress_events(received_at);

CREATE TABLE egress_overflow (
    client_id TEXT PRIMARY KEY,
    dropped   INTEGER NOT NULL,
    at        INTEGER NOT NULL
);
