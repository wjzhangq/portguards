-- Tag groups, values, and per-client assignments. Location and owner are
-- seeded as single-select groups; more groups can be added later.

CREATE TABLE tag_groups (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT NOT NULL UNIQUE,
    multi      INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL
);

CREATE TABLE tag_values (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    group_id   INTEGER NOT NULL REFERENCES tag_groups(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    UNIQUE (group_id, name)
);

CREATE TABLE client_tags (
    client_id TEXT NOT NULL REFERENCES clients(id) ON DELETE CASCADE,
    value_id  INTEGER NOT NULL REFERENCES tag_values(id) ON DELETE CASCADE,
    PRIMARY KEY (client_id, value_id)
);
CREATE INDEX client_tags_value ON client_tags(value_id);

INSERT INTO tag_groups (name, multi, created_at) VALUES
    ('地点', 0, strftime('%s','now')),
    ('负责人', 0, strftime('%s','now'));
