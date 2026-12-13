//go:build integration

package queue

import (
	"errors"
	"testing"

	"example.com/quevo/apps/api/internal/platform/database"
	"github.com/google/uuid"
)

func TestTicketHistoryAuthorizationAndRollback(t *testing.T) {
	ctx, db, sqlDB := newSeededPostgresDB(t)
	if _, err := database.SeedDemo(ctx, db, database.SeedCredentials{
		CustomerPasswordHash: "customer-hash", OperatorPasswordHash: "operator-hash", ManagerPasswordHash: "manager-hash",
	}, nil); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	join := JoinQueueInput{CustomerID: database.DemoCustomerID, BranchID: database.DemoBranchID, ServiceID: database.DemoServiceID}
	if _, err := sqlDB.ExecContext(ctx, `ALTER TABLE ticket_events ADD CONSTRAINT reject_created_event CHECK (to_status <> 'WAITING')`); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.JoinQueue(ctx, join); err == nil {
		t.Fatal("ticket creation succeeded despite event write failure")
	}
	var count int
	if err := sqlDB.QueryRowContext(ctx, "SELECT count(*) FROM tickets").Scan(&count); err != nil || count != 0 {
		t.Fatalf("ticket creation was not rolled back: count = %d, err = %v", count, err)
	}
	if _, err := sqlDB.ExecContext(ctx, "ALTER TABLE ticket_events DROP CONSTRAINT reject_created_event"); err != nil {
		t.Fatal(err)
	}

	ticket, err := repo.JoinQueue(ctx, join)
	if err != nil || ticket.TicketNumber != "1" {
		t.Fatalf("post-rollback ticket = %+v, err = %v", ticket, err)
	}
	called, ok, err := repo.CallNext(ctx, CallNextInput{OperatorID: database.DemoOperatorID, BranchID: database.DemoBranchID, ServiceID: database.DemoServiceID})
	if err != nil || !ok || called.ID != ticket.ID {
		t.Fatalf("call next = %+v, found = %t, err = %v", called, ok, err)
	}
	for _, action := range []string{"start", "complete"} {
		if _, err := repo.TransitionTicket(ctx, database.DemoOperatorID, ticket.ID, action); err != nil {
			t.Fatal(err)
		}
	}
	first, err := repo.TicketHistory(ctx, database.DemoManagerID, ticket.ID, 2, 0)
	if err != nil || first.Total != 4 || len(first.Items) != 2 || first.Items[0].FromStatus != nil ||
		first.Items[0].ToStatus != "WAITING" || first.Items[0].ActorID == nil || *first.Items[0].ActorID != database.DemoCustomerID ||
		first.Items[1].ToStatus != "PENDING" {
		t.Fatalf("first history page = %+v, err = %v", first, err)
	}
	second, err := repo.TicketHistory(ctx, database.DemoOperatorID, ticket.ID, 2, 2)
	if err != nil || second.Total != 4 || len(second.Items) != 2 ||
		second.Items[0].FromStatus == nil || *second.Items[0].FromStatus != "PENDING" || second.Items[0].ToStatus != "OPERATING" ||
		second.Items[1].FromStatus == nil || *second.Items[1].FromStatus != "OPERATING" || second.Items[1].ToStatus != "COMPLETED" ||
		second.Items[1].ActorID == nil || *second.Items[1].ActorID != database.DemoOperatorID ||
		second.Items[0].OccurredAt.Before(first.Items[1].OccurredAt) {
		t.Fatalf("second history page = %+v, err = %v", second, err)
	}
	for _, role := range []string{"OPERATOR", "BRANCH_MANAGER"} {
		actorID := uuid.NewString()
		if _, err := sqlDB.ExecContext(ctx, "INSERT INTO users (id, role, display_name, email, password_hash) VALUES ($1,$2,$2,$3,'hash')", actorID, role, actorID+"@example.test"); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.TicketHistory(ctx, actorID, ticket.ID, 2, 0); !errors.Is(err, ErrQueueUnauthorized) {
			t.Fatalf("unassigned %s history err = %v", role, err)
		}
	}
	if _, err := repo.TicketHistory(ctx, database.DemoCustomerID, ticket.ID, 2, 0); !errors.Is(err, ErrQueueUnauthorized) {
		t.Fatalf("customer history err = %v", err)
	}
	waiting, err := repo.JoinQueue(ctx, join)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CancelCustomerTicket(ctx, database.DemoCustomerID, waiting.ID); err != nil {
		t.Fatal(err)
	}
	cancelled, err := repo.TicketHistory(ctx, database.DemoManagerID, waiting.ID, 2, 0)
	if err != nil || len(cancelled.Items) != 2 || cancelled.Items[1].ToStatus != "CANCELLED" {
		t.Fatalf("cancelled ticket history = %+v, err = %v", cancelled, err)
	}
	tickets, err := repo.ListHistoryTickets(ctx, database.DemoManagerID, database.DemoBranchID, 1, 0)
	if err != nil || len(tickets.Items) != 1 || tickets.Items[0].ID != waiting.ID || !tickets.HasMore {
		t.Fatalf("branch ticket list = %+v, err = %v", tickets, err)
	}
}
