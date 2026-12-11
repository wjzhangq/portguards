-- accepted is in flight: one upgrade per client until it ends.
DROP INDEX IF EXISTS upgrades_active;
CREATE UNIQUE INDEX upgrades_active ON upgrades(client_id)
    WHERE status IN ('queued', 'sent', 'accepted', 'restarting');
