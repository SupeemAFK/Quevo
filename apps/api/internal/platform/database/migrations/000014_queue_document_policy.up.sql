-- The old banking schema allowed guidance even when uploads were optional.
-- Enable the current join rule only for the two services in the demo catalog.
ALTER TABLE services ADD COLUMN join_documents_required BOOLEAN NOT NULL DEFAULT false
    CHECK (NOT join_documents_required OR btrim(document_guidance) <> '');

UPDATE services
SET join_documents_required = true
WHERE btrim(document_guidance) <> ''
  AND branch_id = '10000000-0000-4000-8000-000000000001'
  AND id IN ('10000000-0000-4000-8000-000000000010', '10000000-0000-4000-8000-000000000012');
