-- Adds the transparent source category. Transparent proxies (those that add
-- X-Forwarded-For / Via and expose the upstream address) get a category of
-- their own instead of sharing `wild` with high-anonymity free nodes.

ALTER TABLE sources DROP CONSTRAINT IF EXISTS sources_category_check;
ALTER TABLE sources ADD CONSTRAINT sources_category_check
    CHECK (category = ANY (ARRAY['paid_subscription'::text, 'public_free'::text, 'wild'::text, 'transparent'::text, 'unclassified'::text]));

ALTER TABLE nodes DROP CONSTRAINT IF EXISTS nodes_source_category_check;
ALTER TABLE nodes ADD CONSTRAINT nodes_source_category_check
    CHECK (source_category = ANY (ARRAY['paid_subscription'::text, 'public_free'::text, 'wild'::text, 'transparent'::text, 'unclassified'::text]));
