-- Initiating processes on long_conn alerts. Empty for older rows and SSH alerts.
ALTER TABLE egress_events ADD COLUMN procs TEXT NOT NULL DEFAULT '';
