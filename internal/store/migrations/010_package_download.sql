-- Short-lived tokens for copying a package URL and running it by hand.
-- Separate from upgrade download tokens, which stay bound to a client task.

CREATE TABLE package_download_tokens (
    hash       TEXT PRIMARY KEY,
    package_id INTEGER NOT NULL REFERENCES upgrade_packages(id) ON DELETE CASCADE,
    expires_at INTEGER NOT NULL,
    downloads  INTEGER NOT NULL DEFAULT 0
);
