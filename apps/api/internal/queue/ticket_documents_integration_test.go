//go:build integration

package queue

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"testing"
	"time"

	"example.com/quevo/apps/api/internal/platform/database"
	"example.com/quevo/apps/api/internal/platform/objectstorage"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type memoryDocumentStore struct {
	mu             sync.Mutex
	objects        map[string]memoryDocumentObject
	nextGeneration int64
	failPut        bool
}

type memoryDocumentObject struct {
	content    []byte
	generation int64
}

func newMemoryDocumentStore() *memoryDocumentStore {
	return &memoryDocumentStore{objects: make(map[string]memoryDocumentObject)}
}

func (s *memoryDocumentStore) Put(_ context.Context, key, _ string, content io.Reader) (objectstorage.ObjectMetadata, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failPut {
		return objectstorage.ObjectMetadata{}, errors.New("simulated object storage failure")
	}
	if _, exists := s.objects[key]; exists {
		return objectstorage.ObjectMetadata{}, errors.New("object already exists")
	}
	data, err := io.ReadAll(io.LimitReader(content, objectstorage.MaxTicketDocumentBytes+1))
	if err != nil {
		return objectstorage.ObjectMetadata{}, err
	}
	if len(data) == 0 || len(data) > objectstorage.MaxTicketDocumentBytes {
		return objectstorage.ObjectMetadata{}, errors.New("invalid object size")
	}
	s.nextGeneration++
	generation := s.nextGeneration
	s.objects[key] = memoryDocumentObject{content: data, generation: generation}
	digest := sha256.Sum256(data)
	return objectstorage.ObjectMetadata{Size: int64(len(data)), SHA256: fmt.Sprintf("%x", digest), Generation: generation}, nil
}

func (s *memoryDocumentStore) Get(_ context.Context, key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	object, exists := s.objects[key]
	if !exists {
		return nil, errors.New("object not found")
	}
	return append([]byte(nil), object.content...), nil
}

func (s *memoryDocumentStore) Delete(_ context.Context, key string, generation int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if object, exists := s.objects[key]; exists && object.generation == generation {
		delete(s.objects, key)
	}
	return nil
}

func (s *memoryDocumentStore) Close() error { return nil }

func (s *memoryDocumentStore) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.objects)
}

func (s *memoryDocumentStore) generation(key string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.objects[key].generation
}

func TestTicketDocumentCompensationRequiresConfirmedGeneration(t *testing.T) {
	ctx := context.Background()
	store := newMemoryDocumentStore()
	repo := &Repository{documentStore: store}
	key := "ticket-documents/test/document"
	store.mu.Lock()
	store.nextGeneration++
	store.objects[key] = memoryDocumentObject{content: []byte("pre-existing object"), generation: store.nextGeneration}
	store.mu.Unlock()

	uploads := []ticketDocumentUpload{{fileName: "new.pdf", mediaType: "application/pdf", content: []byte("%PDF-1.7\n")}}
	prepared := []preparedTicketDocument{{objectKey: key}}
	confirmed, err := repo.putTicketDocuments(ctx, uploads, prepared)
	if !errors.Is(err, ErrDocumentStorageUnavailable) || len(confirmed) != 0 {
		t.Fatalf("create-only collision must not confirm ownership of the existing object: confirmed=%d err=%v", len(confirmed), err)
	}
	if err := repo.deleteTicketDocuments(ctx, confirmed); err != nil {
		t.Fatal(err)
	}
	content, err := store.Get(ctx, key)
	if err != nil || string(content) != "pre-existing object" {
		t.Fatalf("failed create-only upload must preserve the pre-existing object: content=%q err=%v", content, err)
	}

	store.mu.Lock()
	delete(store.objects, key)
	store.mu.Unlock()
	confirmed, err = repo.putTicketDocuments(ctx, uploads, prepared)
	if err != nil || len(confirmed) != 1 || confirmed[0].generation == 0 {
		t.Fatalf("successful upload should record its generation: confirmed=%+v err=%v", confirmed, err)
	}
	store.mu.Lock()
	store.nextGeneration++
	store.objects[key] = memoryDocumentObject{content: []byte("replacement object"), generation: store.nextGeneration}
	store.mu.Unlock()
	if err := repo.deleteTicketDocuments(ctx, confirmed); err != nil {
		t.Fatal(err)
	}
	content, err = store.Get(ctx, key)
	if err != nil || string(content) != "replacement object" {
		t.Fatalf("cleanup for an old generation must preserve the replacement: content=%q err=%v", content, err)
	}
}

func TestRequiredDocumentsJoinAtomically(t *testing.T) {
	ctx, db, sqlDB := newSeededPostgresDB(t)
	if err := database.SeedDemoBankCatalog(ctx, db); err != nil {
		t.Fatal(err)
	}
	store := newMemoryDocumentStore()
	repo := NewRepositoryWithDocumentStore(db, store)
	input := JoinQueueInput{
		CustomerID: database.DemoCustomerID,
		BranchID:   database.DemoBranchID,
		ServiceID:  "10000000-0000-4000-8000-000000000010",
		RequestAnswers: map[string]string{
			"10000000-0000-4000-8000-000000000020": "Savings account",
			"10000000-0000-4000-8000-000000000025": "Individual",
		},
	}
	if _, err := repo.JoinQueue(ctx, input); !errors.Is(err, errDocumentsRequired) {
		t.Fatalf("join without documents: %v", err)
	}
	input.documents = []ticketDocumentUpload{{fileName: "demo.pdf", mediaType: "application/pdf", content: []byte("%PDF-1.7\n")}}
	store.failPut = true
	if _, err := repo.JoinQueue(ctx, input); !errors.Is(err, ErrDocumentStorageUnavailable) {
		t.Fatalf("storage failure should be reported as unavailable: %v", err)
	}
	store.failPut = false
	// Force a database failure after the object upload. The ticket transaction
	// must roll back and the uploaded object must be compensated.
	mustReplayExec(t, ctx, sqlDB, `CREATE FUNCTION reject_ticket_document_insert() RETURNS trigger
		LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'simulated database insert failure'; END $$;
		CREATE TRIGGER reject_ticket_document_insert BEFORE INSERT ON ticket_documents
		FOR EACH ROW EXECUTE FUNCTION reject_ticket_document_insert()`)
	if _, err := repo.JoinQueue(ctx, input); err == nil {
		t.Fatal("join succeeded despite a database document metadata failure")
	}
	if store.count() != 0 {
		t.Fatalf("uploaded object was not cleaned after database rollback: %d objects", store.count())
	}
	var ticketCount int
	if err := sqlDB.QueryRowContext(ctx, `SELECT count(*) FROM tickets WHERE customer_id = $1`, input.CustomerID).Scan(&ticketCount); err != nil || ticketCount != 0 {
		t.Fatalf("ticket transaction did not roll back: count=%d, err=%v", ticketCount, err)
	}
	mustReplayExec(t, ctx, sqlDB, `DROP TRIGGER reject_ticket_document_insert ON ticket_documents; DROP FUNCTION reject_ticket_document_insert()`)
	ticket, err := repo.JoinQueue(ctx, input)
	if err != nil || ticket.TicketNumber != "1" || len(ticket.RequestAnswers) != 2 {
		t.Fatalf("join after retry: %+v, %v", ticket, err)
	}
	legacyDocumentID := uuid.NewString()
	legacyBytes := []byte("%PDF-1.7\nlegacy API insert")
	mustReplayExec(t, ctx, sqlDB, `INSERT INTO ticket_documents (id, ticket_id, file_name, media_type, content)
		VALUES ($1, $2, 'legacy-api.pdf', 'application/pdf', $3)`, legacyDocumentID, ticket.ID, legacyBytes)
	var legacyUploader string
	var legacySize int
	var legacyDigest string
	if err := sqlDB.QueryRowContext(ctx, `SELECT uploaded_by::text, byte_size, sha256 FROM ticket_documents WHERE id = $1`, legacyDocumentID).
		Scan(&legacyUploader, &legacySize, &legacyDigest); err != nil || legacyUploader != ticket.CustomerID || legacySize != len(legacyBytes) || legacyDigest != fmt.Sprintf("%x", sha256.Sum256(legacyBytes)) {
		t.Fatalf("previous API insert should remain valid after the storage migration: uploader=%q size=%d digest=%q err=%v", legacyUploader, legacySize, legacyDigest, err)
	}
	mustReplayExec(t, ctx, sqlDB, `DELETE FROM ticket_documents WHERE id = $1`, legacyDocumentID)
	var eventCount int
	if err := sqlDB.QueryRowContext(ctx, "SELECT count(*) FROM ticket_events WHERE ticket_id = $1", ticket.ID).Scan(&eventCount); err != nil || eventCount != 1 {
		t.Fatalf("join event count: %d, %v", eventCount, err)
	}
	items, err := repo.listDocuments(ctx, input.CustomerID, ticket.ID)
	if err != nil || len(items) != 1 || items[0].FileName != "demo.pdf" {
		t.Fatalf("document list: %+v, %v", items, err)
	}
	otherCustomer := uuid.NewString()
	if _, err := sqlDB.ExecContext(ctx, "INSERT INTO users (id, role, display_name, email, password_hash) VALUES ($1, 'CUSTOMER', 'Other customer', 'other@example.test', 'test-hash')", otherCustomer); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.listDocuments(ctx, otherCustomer, ticket.ID); !errors.Is(err, ErrTicketNotFound) {
		t.Fatalf("other customer's document list: %v", err)
	}
	for _, actorID := range []string{otherCustomer, database.DemoOperatorID} {
		if _, err := repo.findDocument(ctx, actorID, ticket.ID, items[0].ID); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("document lookup before authorization: %v", err)
		}
	}
	if _, found, err := repo.CallNext(ctx, CallNextInput{BranchID: input.BranchID, QueueID: input.ServiceID, OperatorID: database.DemoOperatorID}); err != nil || !found {
		t.Fatalf("call the ticket: found=%v, %v", found, err)
	}
	document, err := repo.findDocument(ctx, database.DemoOperatorID, ticket.ID, items[0].ID)
	if err != nil || string(document.Content) != "%PDF-1.7\n" {
		t.Fatalf("assigned operator document: %+v, %v", document, err)
	}
	if store.count() != 1 || document.StorageObjectKey.String == "" {
		t.Fatalf("new document should be stored as a private object: key=%q objects=%d", document.StorageObjectKey.String, store.count())
	}
	var contentIsNull bool
	if err := sqlDB.QueryRowContext(ctx, `SELECT content IS NULL FROM ticket_documents WHERE id = $1`, items[0].ID).Scan(&contentIsNull); err != nil || !contentIsNull {
		t.Fatalf("new document content should not be stored in PostgreSQL: null=%v err=%v", contentIsNull, err)
	}
}

func TestJoinQueuePreservesTicketWhenCommitFails(t *testing.T) {
	ctx, db, sqlDB := newSeededPostgresDB(t)
	repo := NewRepository(db)
	requestedTicketID := uuid.NewString()
	date := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	mustReplayExec(t, ctx, sqlDB, `CREATE FUNCTION reject_ticket_commit() RETURNS trigger
		LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'simulated commit rejection' USING ERRCODE = '23514'; END $$;
		CREATE CONSTRAINT TRIGGER reject_ticket_commit AFTER INSERT ON tickets
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_ticket_commit()`)

	ticket, err, outcomeUncertain := repo.joinQueue(ctx, JoinQueueInput{
		CustomerID:   database.DemoCustomerID,
		BranchID:     database.DemoBranchID,
		ServiceID:    database.DemoServiceID,
		BusinessDate: date,
	}, requestedTicketID, nil)
	if err == nil || !outcomeUncertain {
		t.Fatalf("expected a commit error with an uncertain outcome, ticket=%+v err=%v uncertain=%v", ticket, err, outcomeUncertain)
	}
	if ticket.ID != requestedTicketID {
		t.Fatalf("commit error discarded the populated ticket: got ID %q, want %q", ticket.ID, requestedTicketID)
	}
}

func TestTicketDocumentsMigrateLegacyUATSchema(t *testing.T) {
	ctx, db, sqlDB := newSeededPostgresDB(t)
	if err := database.SeedDemoBankCatalog(ctx, db); err != nil {
		t.Fatal(err)
	}
	store := newMemoryDocumentStore()
	repo := NewRepositoryWithDocumentStore(db, store)
	general := JoinQueueInput{BranchID: database.DemoBranchID, ServiceID: database.DemoServiceID, CustomerID: database.DemoCustomerID}
	existingTicket, err := repo.JoinQueue(ctx, general)
	if err != nil {
		t.Fatal(err)
	}

	// Recreate the earlier document schema alongside the current queue schema,
	// with neither of the new document migrations recorded in the ledger.
	mustReplayExec(t, ctx, sqlDB, `ALTER TABLE services DROP COLUMN join_documents_required;
		ALTER TABLE services ADD COLUMN allows_uploads BOOLEAN NOT NULL DEFAULT false;
		ALTER TABLE services ADD COLUMN requires_documents BOOLEAN NOT NULL DEFAULT false;
		DROP TABLE ticket_documents;
		CREATE TABLE ticket_documents (
			id UUID PRIMARY KEY,
			ticket_id UUID NOT NULL REFERENCES tickets(id) ON DELETE RESTRICT,
			uploaded_by UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
			file_name TEXT NOT NULL CHECK (length(trim(file_name)) BETWEEN 1 AND 180),
			media_type TEXT NOT NULL CHECK (media_type IN ('application/pdf', 'image/jpeg', 'image/png')),
			byte_size BIGINT NOT NULL CHECK (byte_size BETWEEN 1 AND 10485760),
			sha256 CHAR(64) NOT NULL,
			content BYTEA NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now()
		);
		CREATE INDEX ticket_documents_ticket_idx ON ticket_documents (ticket_id, created_at, id);
		DELETE FROM schema_migrations WHERE version IN ('000013_ticket_documents', '000014_queue_document_policy', '000015_ticket_document_object_storage')`)
	const accountID = "10000000-0000-4000-8000-000000000010"
	const customGuidance = "Bring the document listed in your appointment confirmation."
	const optionalGuidance = "Attach a document if you have one."
	mustReplayExec(t, ctx, sqlDB, `UPDATE services SET document_guidance = $1, allows_uploads = true, requires_documents = true WHERE id = $2`, customGuidance, accountID)
	mustReplayExec(t, ctx, sqlDB, `UPDATE services SET document_guidance = $1, allows_uploads = true WHERE id = $2`, optionalGuidance, general.ServiceID)
	oldDocumentID := uuid.NewString()
	oldBytes := []byte("%PDF-1.7\nlegacy document")
	mustReplayExec(t, ctx, sqlDB, `INSERT INTO ticket_documents
		(id, ticket_id, uploaded_by, file_name, media_type, byte_size, sha256, content)
		VALUES ($1, $2, $3, 'legacy.pdf', 'application/pdf', octet_length($4::bytea), encode(sha256($4::bytea), 'hex'), $4)`,
		oldDocumentID, existingTicket.ID, general.CustomerID, oldBytes)

	for range 2 {
		if err := database.Migrate(ctx, db); err != nil {
			t.Fatalf("migrate legacy schema: %v", err)
		}
	}
	var guidance string
	if err := sqlDB.QueryRowContext(ctx, `SELECT document_guidance FROM services WHERE id = $1`, accountID).Scan(&guidance); err != nil || guidance != customGuidance {
		t.Fatalf("stored legacy guidance: %q, %v", guidance, err)
	}
	if err := sqlDB.QueryRowContext(ctx, `SELECT document_guidance FROM services WHERE id = $1`, general.ServiceID).Scan(&guidance); err != nil || guidance != optionalGuidance {
		t.Fatalf("stored optional guidance: %q, %v", guidance, err)
	}
	legacyAPIInsertID := uuid.NewString()
	legacyAPIBytes := []byte("%PDF-1.7\nlegacy insert after migration")
	mustReplayExec(t, ctx, sqlDB, `INSERT INTO ticket_documents (id, ticket_id, file_name, media_type, content)
		VALUES ($1, $2, 'legacy-api.pdf', 'application/pdf', $3)`, legacyAPIInsertID, existingTicket.ID, legacyAPIBytes)
	var legacyUploader string
	var legacySize int
	var legacyDigest string
	if err := sqlDB.QueryRowContext(ctx, `SELECT uploaded_by::text, byte_size, sha256 FROM ticket_documents WHERE id = $1`, legacyAPIInsertID).
		Scan(&legacyUploader, &legacySize, &legacyDigest); err != nil || legacyUploader != general.CustomerID || legacySize != len(legacyAPIBytes) || legacyDigest != fmt.Sprintf("%x", sha256.Sum256(legacyAPIBytes)) {
		t.Fatalf("legacy API insert should work on the migrated UAT schema: uploader=%q size=%d digest=%q err=%v", legacyUploader, legacySize, legacyDigest, err)
	}
	mustReplayExec(t, ctx, sqlDB, `DELETE FROM ticket_documents WHERE id = $1`, legacyAPIInsertID)
	old, err := repo.findDocument(ctx, general.CustomerID, existingTicket.ID, oldDocumentID)
	if err != nil || string(old.Content) != string(oldBytes) {
		t.Fatalf("legacy document: %+v, %v", old.TicketDocument, err)
	}
	if _, err := repo.CancelCustomerTicket(ctx, general.CustomerID, existingTicket.ID); err != nil {
		t.Fatal(err)
	}
	optionalTicket, err := repo.JoinQueue(ctx, general)
	if err != nil {
		t.Fatalf("join service with legacy optional guidance: %v", err)
	}
	if _, err := repo.CancelCustomerTicket(ctx, general.CustomerID, optionalTicket.ID); err != nil {
		t.Fatalf("cancel legacy optional-guidance ticket before testing another service: %v", err)
	}
	account := JoinQueueInput{
		BranchID:   general.BranchID,
		ServiceID:  accountID,
		CustomerID: general.CustomerID,
		RequestAnswers: map[string]string{
			"10000000-0000-4000-8000-000000000020": "Savings account",
			"10000000-0000-4000-8000-000000000025": "Individual",
		},
	}
	if _, err := repo.JoinQueue(ctx, account); !errors.Is(err, errDocumentsRequired) {
		t.Fatalf("join banking service without a document: %v", err)
	}
	newBytes := []byte("%PDF-1.7\nnew document")
	account.documents = []ticketDocumentUpload{{fileName: "new.pdf", mediaType: "application/pdf", content: newBytes}}
	newTicket, err := repo.JoinQueue(ctx, account)
	if err != nil {
		t.Fatalf("attach document on legacy schema: %v", err)
	}
	var uploader, digest string
	var size int
	var objectKey string
	var contentIsNull bool
	err = sqlDB.QueryRowContext(ctx, `SELECT uploaded_by::text, byte_size, sha256, storage_object_key, content IS NULL FROM ticket_documents WHERE ticket_id = $1`, newTicket.ID).
		Scan(&uploader, &size, &digest, &objectKey, &contentIsNull)
	if err != nil || uploader != account.CustomerID || size != len(newBytes) || digest != fmt.Sprintf("%x", sha256.Sum256(newBytes)) {
		t.Fatalf("new document metadata: uploader=%q, size=%d, digest=%q, err=%v", uploader, size, digest, err)
	}
	if objectKey == "" || !contentIsNull || store.count() != 1 {
		t.Fatalf("new UAT-schema document should use object storage: key=%q contentIsNull=%v objects=%d", objectKey, contentIsNull, store.count())
	}
	if err := store.Delete(ctx, objectKey, store.generation(objectKey)); err != nil {
		t.Fatal(err)
	}
	mustReplayExec(t, ctx, sqlDB, `DELETE FROM ticket_documents WHERE ticket_id = $1`, newTicket.ID)

	rollbackScript, err := os.ReadFile("../platform/database/migrations/000015_ticket_document_object_storage.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	mustReplayExec(t, ctx, sqlDB, string(rollbackScript))
	rollbackInsertID := uuid.NewString()
	rollbackBytes := []byte("%PDF-1.7\nlegacy insert after rollback")
	mustReplayExec(t, ctx, sqlDB, `INSERT INTO ticket_documents (id, ticket_id, file_name, media_type, content)
		VALUES ($1, $2, 'rollback-api.pdf', 'application/pdf', $3)`, rollbackInsertID, existingTicket.ID, rollbackBytes)
	var rollbackUploader string
	var rollbackSize int
	var rollbackDigest string
	if err := sqlDB.QueryRowContext(ctx, `SELECT uploaded_by::text, byte_size, sha256 FROM ticket_documents WHERE id = $1`, rollbackInsertID).
		Scan(&rollbackUploader, &rollbackSize, &rollbackDigest); err != nil || rollbackUploader != general.CustomerID || rollbackSize != len(rollbackBytes) || rollbackDigest != fmt.Sprintf("%x", sha256.Sum256(rollbackBytes)) {
		t.Fatalf("legacy API insert should work after rolling back object storage: uploader=%q size=%d digest=%q err=%v", rollbackUploader, rollbackSize, rollbackDigest, err)
	}
	mustReplayExec(t, ctx, sqlDB, `DELETE FROM ticket_documents WHERE id = $1`, rollbackInsertID)
	for _, migration := range []string{"000014_queue_document_policy", "000013_ticket_documents"} {
		script, err := os.ReadFile("../platform/database/migrations/" + migration + ".down.sql")
		if err != nil {
			t.Fatal(err)
		}
		mustReplayExec(t, ctx, sqlDB, string(script))
	}
	var count int
	if err := sqlDB.QueryRowContext(ctx, `SELECT count(*) FROM ticket_documents`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("documents retained on legacy rollback: count=%d, err=%v", count, err)
	}
}
