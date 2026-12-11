//go:build integration

package queue

import (
	"errors"
	"testing"

	"example.com/quevo/apps/api/internal/platform/database"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestRequiredDocumentsJoinAtomically(t *testing.T) {
	ctx, db, sqlDB := newSeededPostgresDB(t)
	if err := database.SeedDemoBankCatalog(ctx, db); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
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
	// Invalid storage data simulates a write failure after the ticket and event
	// have been created inside the transaction.
	input.documents = []ticketDocumentUpload{{fileName: "demo.pdf", mediaType: "application/pdf"}}
	if _, err := repo.JoinQueue(ctx, input); err == nil {
		t.Fatal("join succeeded despite a document storage failure")
	}
	input.documents[0].content = []byte("%PDF-1.7\n")
	ticket, err := repo.JoinQueue(ctx, input)
	if err != nil || ticket.TicketNumber != "1" || len(ticket.RequestAnswers) != 2 {
		t.Fatalf("join after retry: %+v, %v", ticket, err)
	}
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
}
