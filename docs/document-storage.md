# Ticket document storage

Quevo stores newly uploaded ticket attachments in a private Google Cloud Storage bucket. PostgreSQL retains each document's ticket, uploader, display filename, validated media type, byte size, SHA-256 digest, and opaque object key. The original filename is never used as an object key.

The API validates each file before storage (PDF, PNG, or JPEG; at most 10 MiB per file; up to five files and 30 MiB total per request), authorizes every document read against the ticket owner, assigned operator, or branch manager, and streams bytes through the API. It does not create public object URLs. Reads verify the stored size and digest before returning content. Existing rows with bytes in PostgreSQL continue to work.

## Runtime configuration

Set `TICKET_DOCUMENTS_BUCKET` to the bucket name only, without a `gs://` prefix. Configure it separately in the GitHub `uat` and `prod` environments. The release workflows apply the value to the API Cloud Run service and verify the deployed revision's setting. The web service does not need bucket access.

Grant `Storage Object User` to the runtime service account of the API service on its environment's bucket only. The GitHub deployment service account does not need object access. Cloud Run uses Application Default Credentials; do not add service-account key files or storage secrets.

For local uploads, configure Application Default Credentials and set the bucket name in the API environment. If the variable is unset, the rest of the API remains available, but document uploads and reads for object-backed rows return service unavailable. There is no fallback that writes new file bytes into PostgreSQL.

The Playwright bank-document flow starts a local fake GCS server and points the API SDK at it with `STORAGE_EMULATOR_HOST`; it exercises the same private object API without cloud credentials or real customer files.

## Database migration and failure handling

Migration `000015_ticket_document_object_storage` adds the object key and required metadata without moving or deleting existing document bytes. It allows a row to reference either a legacy PostgreSQL byte array or a Cloud Storage object, never both or neither. New uploads write the object first, then create the ticket and metadata in the existing PostgreSQL transaction. If that transaction fails, the API attempts a bounded, cancellation-independent object deletion before returning the failure. This is compensating cleanup across two systems, not a distributed transaction.

The down migration refuses to run while rows still reference Cloud Storage objects. Those files must be copied back to the legacy byte column before rollback; dropping references would orphan customer documents.

## Operational controls

Keep both buckets private, enable uniform bucket-level access and public access prevention, and retain the environment boundary: `quevo-uat-api` uses `quevo-uat-documents`; `quevo-api` uses `quevo-prod-documents`. Use synthetic files in UAT. Production document retention, malware scanning, and audit requirements should be set from the bank's policy before real customer records are used; this application does not claim to provide those controls.
