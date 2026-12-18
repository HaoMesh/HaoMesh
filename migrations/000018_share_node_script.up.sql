-- Optional Goja post-processing script for a share's rendered document.
ALTER TABLE shares ADD COLUMN IF NOT EXISTS node_script TEXT NOT NULL DEFAULT '';