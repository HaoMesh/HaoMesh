UPDATE shares SET format='clash' WHERE format='stash';
UPDATE shares SET format='surge' WHERE format='surfboard';
UPDATE shares SET format='v2ray' WHERE format='loon';
ALTER TABLE shares DROP CONSTRAINT IF EXISTS shares_format_check;
ALTER TABLE shares ADD CONSTRAINT shares_format_check CHECK (format = ANY (ARRAY[
    'auto','clash','singbox','surge','base64','links','v2ray'
]));