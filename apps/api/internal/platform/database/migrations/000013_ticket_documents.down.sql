DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_attribute
        WHERE attrelid = 'ticket_documents'::regclass AND attname = 'uploaded_by' AND NOT attisdropped
    ) THEN
        DROP TRIGGER IF EXISTS ticket_documents_fill_legacy_metadata ON ticket_documents;
        DROP INDEX IF EXISTS ticket_documents_ticket_id_idx;
    ELSE
        DROP TABLE ticket_documents;
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_attribute
        WHERE attrelid = 'services'::regclass AND attname = 'allows_uploads' AND NOT attisdropped
    ) THEN
        ALTER TABLE services DROP COLUMN document_guidance;
    END IF;
END;
$$;

DROP FUNCTION IF EXISTS fill_legacy_ticket_document_metadata();
