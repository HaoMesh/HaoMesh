-- Optional per-share node display-name template. Empty means the node's
-- normal display name. Supported placeholders: {name}, {country}, {flag}, {id}.
ALTER TABLE shares ADD COLUMN IF NOT EXISTS name_template text NOT NULL DEFAULT '';
