-- Allow the egern native format in the shares format constraint.
ALTER TABLE shares DROP CONSTRAINT IF EXISTS shares_format_check;
ALTER TABLE shares ADD CONSTRAINT shares_format_check CHECK (format = ANY (ARRAY[
    'auto','clash','singbox','surge','base64','links','v2ray','stash','surfboard','loon','quantumultx','egern'
]));