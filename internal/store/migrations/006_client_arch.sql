-- Last reported client arch (protocol.md 8.6). Empty means the client
-- has not reported one and cannot be upgraded while offline.
ALTER TABLE clients ADD COLUMN arch TEXT NOT NULL DEFAULT '';
