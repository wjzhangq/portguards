-- Sampled port-access events (protocol.md 7.6). No sequence and no ack:
-- a later chunk of the same report carries dropped=0 and must not clear
-- the overflow count stored in access_overflow.
CREATE TABLE access_events (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    client_id   TEXT NOT NULL,
    port        INTEGER NOT NULL,
    kind        TEXT NOT NULL,
    ip          TEXT NOT NULL,
    mac         TEXT NOT NULL DEFAULT '',
    samples     INTEGER NOT NULL,
    sample_rate INTEGER NOT NULL,
    first_seen  INTEGER NOT NULL,
    last_seen   INTEGER NOT NULL,
    received_at INTEGER NOT NULL
);
CREATE INDEX access_events_client ON access_events(client_id, last_seen);
CREATE INDEX access_events_received ON access_events(received_at);

CREATE TABLE access_overflow (
    client_id TEXT PRIMARY KEY,
    dropped   INTEGER NOT NULL,
    at        INTEGER NOT NULL
);
