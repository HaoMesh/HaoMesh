-- Drops the tenant inspection policy table. Concurrency is now a fixed default
-- (2) with per-batch and per-schedule overrides, so a separate policy row and
-- its anti-risk tier columns no longer have any reader.

DROP TABLE IF EXISTS inspection_policies;
