ALTER TABLE services ADD COLUMN document_guidance TEXT NOT NULL DEFAULT '';

-- These IDs belong to the optional demo catalog. Existing tickets retain their
-- current state and only future joins are subject to the document requirement.
UPDATE services
SET document_guidance = CASE id
    WHEN '10000000-0000-4000-8000-000000000010' THEN 'Attach the photo ID or proof of address requested by the branch.'
    WHEN '10000000-0000-4000-8000-000000000012' THEN 'Attach proof of income or the supporting document requested by the loan officer.'
END
WHERE branch_id = '10000000-0000-4000-8000-000000000001'
  AND id IN ('10000000-0000-4000-8000-000000000010', '10000000-0000-4000-8000-000000000012');

CREATE TABLE ticket_documents (
    id UUID PRIMARY KEY,
    ticket_id UUID NOT NULL REFERENCES tickets(id) ON DELETE RESTRICT,
    file_name TEXT NOT NULL CHECK (length(file_name) BETWEEN 1 AND 180),
    media_type TEXT NOT NULL CHECK (media_type IN ('application/pdf', 'image/png', 'image/jpeg')),
    content BYTEA NOT NULL CHECK (octet_length(content) BETWEEN 1 AND 10485760)
);

CREATE INDEX ticket_documents_ticket_id_idx ON ticket_documents (ticket_id, id);
