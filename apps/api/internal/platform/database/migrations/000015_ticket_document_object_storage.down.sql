DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM ticket_documents WHERE storage_object_key IS NOT NULL) THEN
        RAISE EXCEPTION 'ticket documents still reference object storage; restore their content before rollback';
    END IF;
END;
$$;

DROP INDEX IF EXISTS ticket_documents_storage_object_key_idx;
ALTER TABLE ticket_documents DROP CONSTRAINT IF EXISTS ticket_documents_sha256_check;
ALTER TABLE ticket_documents DROP CONSTRAINT IF EXISTS ticket_documents_size_check;
ALTER TABLE ticket_documents DROP CONSTRAINT IF EXISTS ticket_documents_storage_location_check;
ALTER TABLE ticket_documents ALTER COLUMN content SET NOT NULL;
ALTER TABLE ticket_documents DROP COLUMN IF EXISTS storage_object_key;

-- Keep fill_legacy_ticket_document_metadata and its trigger. The previous API
-- inserts only the ticket, file, and content columns; on the legacy UAT schema
-- the metadata columns predate this migration and remain NOT NULL after rollback.
