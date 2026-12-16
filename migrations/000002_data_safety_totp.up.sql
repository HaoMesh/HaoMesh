-- Track the last consumed TOTP time step so a valid 6-digit code cannot be
-- replayed within its +/-30s window (login, disable, API token re-auth).
ALTER TABLE system_settings
    ADD COLUMN IF NOT EXISTS totp_last_step bigint NOT NULL DEFAULT 0;
