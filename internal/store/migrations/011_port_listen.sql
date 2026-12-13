-- Per-port listen streak and last access, learned from ports_report.
-- A missing time is unknown, not "never". dismissed hides a closed row
-- until the port is observed listening again.

CREATE TABLE port_listen (
    client_id    TEXT NOT NULL,
    port         INTEGER NOT NULL,
    listening    INTEGER NOT NULL,
    listen_since INTEGER,
    closed_at    INTEGER,
    last_access  INTEGER,
    dismissed    INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (client_id, port)
);

-- Present after the first ports_report for a client. The first report is a
-- baseline: omitted times are not invented from that snapshot.
CREATE TABLE port_listen_baseline (
    client_id TEXT PRIMARY KEY
);
