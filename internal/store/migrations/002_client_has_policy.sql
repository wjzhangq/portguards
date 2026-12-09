-- has_policy=0 means the client connected but never uploaded its snapshot;
-- the server must not sync an empty policy to it.
ALTER TABLE clients ADD COLUMN has_policy INTEGER NOT NULL DEFAULT 1;
-- why the client went offline: "shutdown: <reason>" or "disconnected".
ALTER TABLE clients ADD COLUMN offline_reason TEXT NOT NULL DEFAULT '';
