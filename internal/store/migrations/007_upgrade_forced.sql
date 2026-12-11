-- forced means the operator allowed reinstalling the same version.
-- It does not skip arch or capabilities.upgrade checks.
ALTER TABLE upgrades ADD COLUMN forced INTEGER NOT NULL DEFAULT 0;
