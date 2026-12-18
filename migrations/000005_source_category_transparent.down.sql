-- Moves any transparent rows back to wild so the old four-value checks accept
-- them, then restores the previous constraints.

UPDATE nodes SET source_category = 'wild' WHERE source_category = 'transparent';
UPDATE sources SET category = 'wild' WHERE category = 'transparent';

ALTER TABLE sources DROP CONSTRAINT IF EXISTS sources_category_check;
ALTER TABLE sources ADD CONSTRAINT sources_category_check
    CHECK (category = ANY (ARRAY['paid_subscription'::text, 'public_free'::text, 'wild'::text, 'unclassified'::text]));

ALTER TABLE nodes DROP CONSTRAINT IF EXISTS nodes_source_category_check;
ALTER TABLE nodes ADD CONSTRAINT nodes_source_category_check
    CHECK (source_category = ANY (ARRAY['paid_subscription'::text, 'public_free'::text, 'wild'::text, 'unclassified'::text]));
