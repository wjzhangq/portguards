-- Remember an administrator-forced upgrade so a later dispatch does not
-- reject the client for a missing arch, version, or upgrade capability.
ALTER TABLE upgrades ADD COLUMN forced INTEGER NOT NULL DEFAULT 0;
