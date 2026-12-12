//go:build integration

package queue

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"example.com/quevo/apps/api/internal/platform/database"
	"github.com/google/uuid"
)

func TestCustomerHasOneActiveTicketAcrossServicesPostgres(t *testing.T) {
	ctx, gormDB, sqlDB := newSeededPostgresDB(t)
	repo := NewRepository(gormDB)
	date := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)

	otherBranchID, otherServiceID := seedCustomerTicketLimitService(t, ctx, sqlDB, "Other Branch", "Account Maintenance")
	thirdBranchID, thirdServiceID := seedCustomerTicketLimitService(t, ctx, sqlDB, "Third Branch", "Card Services")

	first, err := repo.JoinQueue(ctx, JoinQueueInput{
		CustomerID: database.DemoCustomerID, BranchID: database.DemoBranchID,
		ServiceID: database.DemoServiceID, BusinessDate: date,
	})
	if err != nil {
		t.Fatalf("join first service: %v", err)
	}
	if _, err := repo.JoinQueue(ctx, JoinQueueInput{
		CustomerID: database.DemoCustomerID, BranchID: otherBranchID,
		ServiceID: otherServiceID, BusinessDate: date,
	}); !errors.Is(err, ErrActiveTicket) {
		t.Fatalf("join different branch/service while active = %v; want ErrActiveTicket", err)
	}
	assertActiveTicketCount(t, ctx, sqlDB, database.DemoCustomerID, 1)

	if _, err := repo.CancelCustomerTicket(ctx, database.DemoCustomerID, first.ID); err != nil {
		t.Fatalf("cancel first ticket: %v", err)
	}
	if _, err := repo.JoinQueue(ctx, JoinQueueInput{
		CustomerID: database.DemoCustomerID, BranchID: otherBranchID,
		ServiceID: otherServiceID, BusinessDate: date,
	}); err != nil {
		t.Fatalf("join another service after cancellation: %v", err)
	}
	secondActive, err := repo.ListActiveCustomerTickets(ctx, database.DemoCustomerID)
	if err != nil || len(secondActive) != 1 || secondActive[0].ServiceID != otherServiceID {
		t.Fatalf("active tickets after cancelled ticket and rejoin = %+v, err = %v; want only the new service ticket", secondActive, err)
	}
	if _, err := repo.CancelCustomerTicket(ctx, database.DemoCustomerID, secondActive[0].ID); err != nil {
		t.Fatalf("cancel second ticket: %v", err)
	}

	// Distinct branch/service sequence locks must still serialize by customer.
	inputs := []JoinQueueInput{
		{CustomerID: database.DemoCustomerID, BranchID: database.DemoBranchID, ServiceID: database.DemoServiceID, BusinessDate: date},
		{CustomerID: database.DemoCustomerID, BranchID: thirdBranchID, ServiceID: thirdServiceID, BusinessDate: date},
	}
	start := make(chan struct{})
	results := make(chan error, len(inputs))
	var workers sync.WaitGroup
	for _, input := range inputs {
		workers.Add(1)
		go func(input JoinQueueInput) {
			defer workers.Done()
			<-start
			_, err := repo.JoinQueue(ctx, input)
			results <- err
		}(input)
	}
	close(start)
	workers.Wait()
	close(results)

	successes, conflicts := 0, 0
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, ErrActiveTicket):
			conflicts++
		default:
			t.Fatalf("concurrent join error = %v; want success or ErrActiveTicket", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("concurrent joins: successes=%d conflicts=%d; want exactly one of each", successes, conflicts)
	}
	assertActiveTicketCount(t, ctx, sqlDB, database.DemoCustomerID, 1)
}

func seedCustomerTicketLimitService(t *testing.T, ctx context.Context, db *sql.DB, branchName, serviceName string) (string, string) {
	t.Helper()
	branchID, serviceID := uuid.NewString(), uuid.NewString()
	if _, err := db.ExecContext(ctx, `INSERT INTO branches (id, name, timezone) VALUES ($1, $2, 'Asia/Bangkok')`, branchID, branchName); err != nil {
		t.Fatalf("seed branch %s: %v", branchName, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO services (id, branch_id, name, active) VALUES ($1, $2, $3, true)`, serviceID, branchID, serviceName); err != nil {
		t.Fatalf("seed service %s: %v", serviceName, err)
	}
	return branchID, serviceID
}

func assertActiveTicketCount(t *testing.T, ctx context.Context, db *sql.DB, customerID string, want int) {
	t.Helper()
	var got int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM tickets
		WHERE customer_id = $1 AND status IN ('WAITING', 'PENDING', 'OPERATING')`, customerID).Scan(&got); err != nil {
		t.Fatalf("count active tickets: %v", err)
	}
	if got != want {
		t.Fatalf("active tickets = %d; want %d", got, want)
	}
}
