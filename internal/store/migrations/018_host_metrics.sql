-- Per-client host-metrics interval and the latest snapshot (protocol.md 7.12).

ALTER TABLE clients ADD COLUMN metrics_interval_secs INTEGER NOT NULL DEFAULT 0;

CREATE TABLE host_metrics (
    client_id       TEXT PRIMARY KEY REFERENCES clients(id) ON DELETE CASCADE,
    collected_at    INTEGER NOT NULL,
    received_at     INTEGER NOT NULL,
    load1           REAL NOT NULL,
    load5           REAL NOT NULL,
    load15          REAL NOT NULL,
    cpu_usage       REAL,
    mem_total       INTEGER NOT NULL,
    mem_available   INTEGER NOT NULL,
    mem_usage       REAL,
    swap_total      INTEGER NOT NULL,
    swap_free       INTEGER NOT NULL,
    disk_hardware   INTEGER NOT NULL,
    disk_fs_size    INTEGER NOT NULL,
    disk_fs_used    INTEGER NOT NULL,
    disk_fs_avail   INTEGER NOT NULL,
    disk_usage      REAL,
    disk_read_bps   REAL,
    disk_write_bps  REAL,
    net_rx_bytes    INTEGER NOT NULL,
    net_tx_bytes    INTEGER NOT NULL,
    net_rx_bps      REAL,
    net_tx_bps      REAL,
    net_rx_today    INTEGER NOT NULL,
    net_tx_today    INTEGER NOT NULL,
    net_day         TEXT NOT NULL DEFAULT '',
    gpu_mem_total   INTEGER,
    gpu_mem_used    INTEGER,
    gpu_usage       REAL,
    detail          TEXT NOT NULL
);
