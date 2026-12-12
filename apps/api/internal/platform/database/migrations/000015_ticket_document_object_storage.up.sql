-- Keep document bytes in private object storage while retaining searchable,
-- authorization-relevant metadata in PostgreSQL. Existing BYTEA documents stay
-- in place and continue to be served by the API.
ALTER TABLE ticket_documents ADD COLUMN IF NOT EXISTS uploaded_by UUID;
ALTER TABLE ticket_documents ADD COLUMN IF NOT EXISTS byte_size BIGINT;
ALTER TABLE ticket_documents ADD COLUMN IF NOT EXISTS sha256 CHAR(64);
ALTER TABLE ticket_documents ADD COLUMN IF NOT EXISTS storage_object_key TEXT;
ALTER TABLE ticket_documents ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ NOT NULL DEFAULT now();

UPDATE ticket_documents d
SET uploaded_by = COALESCE(d.uploaded_by, t.customer_id),
    byte_size = COALESCE(d.byte_size, octet_length(d.content)),
    sha256 = COALESCE(d.sha256, encode(sha256(d.content), 'hex'))
FROM tickets t
WHERE t.id = d.ticket_id
  AND d.content IS NOT NULL
  AND (d.uploaded_by IS NULL OR d.byte_size IS NULL OR d.sha256 IS NULL);

ALTER TABLE ticket_documents ALTER COLUMN uploaded_by SET NOT NULL;
ALTER TABLE ticket_documents ALTER COLUMN byte_size SET NOT NULL;
ALTER TABLE ticket_documents ALTER COLUMN sha256 SET NOT NULL;
ALTER TABLE ticket_documents ALTER COLUMN content DROP NOT NULL;

-- The migration runs before Cloud Run replaces the previous API revision.
-- Keep its insert contract working while it still writes bytes to `content`.
-- This trigger also remains after the down migration, where the metadata
-- columns are retained for databases that had them before this migration.
CREATE OR REPLACE FUNCTION fill_legacy_ticket_document_metadata() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.uploaded_by IS NULL THEN
        SELECT customer_id INTO NEW.uploaded_by FROM tickets WHERE id = NEW.ticket_id;
    END IF;
    NEW.byte_size := COALESCE(NEW.byte_size, octet_length(NEW.content));
    NEW.sha256 := COALESCE(NEW.sha256, encode(sha256(NEW.content), 'hex'));
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS ticket_documents_fill_legacy_metadata ON ticket_documents;
CREATE TRIGGER ticket_documents_fill_legacy_metadata
    BEFORE INSERT ON ticket_documents FOR EACH ROW
    EXECUTE FUNCTION fill_legacy_ticket_document_metadata();

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint c
        WHERE c.conrelid = 'ticket_documents'::regclass AND c.contype = 'f'
          AND c.confrelid = 'users'::regclass
          AND c.conkey = ARRAY[(SELECT attnum FROM pg_attribute
              WHERE attrelid = 'ticket_documents'::regclass AND attname = 'uploaded_by')]
    ) THEN
        ALTER TABLE ticket_documents ADD CONSTRAINT ticket_documents_uploader_fk
            FOREIGN KEY (uploaded_by) REFERENCES users(id) ON DELETE RESTRICT;
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conrelid = 'ticket_documents'::regclass
          AND conname = 'ticket_documents_storage_location_check'
    ) THEN
        ALTER TABLE ticket_documents ADD CONSTRAINT ticket_documents_storage_location_check
            CHECK ((content IS NOT NULL) <> (storage_object_key IS NOT NULL));
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint c WHERE c.conrelid = 'ticket_documents'::regclass
          AND c.contype = 'c' AND pg_get_constraintdef(c.oid) ILIKE '%byte_size%'
    ) THEN
        ALTER TABLE ticket_documents ADD CONSTRAINT ticket_documents_size_check
            CHECK (byte_size BETWEEN 1 AND 10485760);
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conrelid = 'ticket_documents'::regclass
          AND conname = 'ticket_documents_sha256_check'
    ) THEN
        ALTER TABLE ticket_documents ADD CONSTRAINT ticket_documents_sha256_check
            CHECK (sha256 ~ '^[0-9a-f]{64}$');
    END IF;
END;
$$;

CREATE UNIQUE INDEX IF NOT EXISTS ticket_documents_storage_object_key_idx
    ON ticket_documents (storage_object_key) WHERE storage_object_key IS NOT NULL;
