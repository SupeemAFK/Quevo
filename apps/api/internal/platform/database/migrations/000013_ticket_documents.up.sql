ALTER TABLE services ADD COLUMN IF NOT EXISTS document_guidance TEXT NOT NULL DEFAULT '';

-- These IDs belong to the optional demo catalog. Existing tickets retain their
-- current state and only future joins are subject to the document requirement.
UPDATE services
SET document_guidance = CASE id
    WHEN '10000000-0000-4000-8000-000000000010' THEN 'Attach the photo ID or proof of address requested by the branch.'
    WHEN '10000000-0000-4000-8000-000000000012' THEN 'Attach proof of income or the supporting document requested by the loan officer.'
END
WHERE btrim(document_guidance) = ''
  AND branch_id = '10000000-0000-4000-8000-000000000001'
  AND id IN ('10000000-0000-4000-8000-000000000010', '10000000-0000-4000-8000-000000000012');

CREATE TABLE IF NOT EXISTS ticket_documents (
    id UUID PRIMARY KEY,
    ticket_id UUID NOT NULL REFERENCES tickets(id) ON DELETE RESTRICT,
    file_name TEXT NOT NULL CHECK (length(file_name) BETWEEN 1 AND 180),
    media_type TEXT NOT NULL CHECK (media_type IN ('application/pdf', 'image/png', 'image/jpeg')),
    content BYTEA NOT NULL CHECK (octet_length(content) BETWEEN 1 AND 10485760)
);

CREATE INDEX IF NOT EXISTS ticket_documents_ticket_id_idx ON ticket_documents (ticket_id, id);

-- The earlier banking schema required uploader, size, and digest metadata.
-- Keep those columns and populate them when the current API attaches a file.
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_attribute
        WHERE attrelid = 'ticket_documents'::regclass AND attname = 'uploaded_by' AND NOT attisdropped
    ) THEN
        CREATE OR REPLACE FUNCTION fill_legacy_ticket_document_metadata() RETURNS trigger
        LANGUAGE plpgsql AS $metadata$
        BEGIN
            IF NEW.uploaded_by IS NULL THEN
                SELECT customer_id INTO NEW.uploaded_by FROM tickets WHERE id = NEW.ticket_id;
            END IF;
            NEW.byte_size := COALESCE(NEW.byte_size, octet_length(NEW.content));
            NEW.sha256 := COALESCE(NEW.sha256, encode(sha256(NEW.content), 'hex'));
            RETURN NEW;
        END;
        $metadata$;

        CREATE OR REPLACE TRIGGER ticket_documents_fill_legacy_metadata
            BEFORE INSERT ON ticket_documents FOR EACH ROW
            EXECUTE FUNCTION fill_legacy_ticket_document_metadata();
    END IF;
END;
$$;
