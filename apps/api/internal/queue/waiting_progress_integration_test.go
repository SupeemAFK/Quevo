//go:build integration

package queue

import (
	"errors"
	"testing"
	"time"

	"example.com/quevo/apps/api/internal/platform/database"
	"github.com/google/uuid"
)

func TestWaitingProgressOwnerOrderingAndEstimate(t *testing.T) {
	ctx, db, sqlDB := newSeededPostgresDB(t)
	other := uuid.NewString()
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO users (id, role, display_name, email, password_hash)
		VALUES ($1,'CUSTOMER','Other customer','other@example.test','hash')`, other); err != nil {
		t.Fatal(err)
	}
	// Pick a timezone whose date differs from UTC without approaching local midnight.
	var businessDate, previousDate string
	if err := sqlDB.QueryRowContext(ctx, `UPDATE branches SET timezone = CASE
		WHEN EXTRACT(HOUR FROM now() AT TIME ZONE 'UTC') < 11 THEN 'Etc/GMT+12'
		ELSE 'Pacific/Kiritimati' END WHERE id=$1
		RETURNING (now() AT TIME ZONE timezone)::date::text,
			((now() AT TIME ZONE timezone)::date - 1)::text`, database.DemoBranchID).
		Scan(&businessDate, &previousDate); err != nil {
		t.Fatal(err)
	}
	aheadID := "10000000-0000-4000-8000-000000000110"
	ticketID := "10000000-0000-4000-8000-000000000111"
	previousID := uuid.NewString()
	for _, fixture := range []struct{ id, customer, date, number string }{
		{aheadID, other, businessDate, "1"},
		{ticketID, database.DemoCustomerID, businessDate, "2"},
		{previousID, other, previousDate, "1"},
	} {
		if _, err := sqlDB.ExecContext(ctx, `INSERT INTO tickets
			(id, branch_id, service_id, queue_id, customer_id, business_date, ticket_number, status, joined_at)
			VALUES ($1,$2,$3,$3,$4,$5,$6,'WAITING','2026-11-30T12:00:00Z')`,
			fixture.id, database.DemoBranchID, database.DemoServiceID, fixture.customer, fixture.date, fixture.number); err != nil {
			t.Fatal(err)
		}
	}
	repo := NewRepository(db)
	got, err := repo.FindCustomerTicket(ctx, database.DemoCustomerID, ticketID)
	if err != nil || !got.QueuePosition.Valid || !got.QueueCurrentBusinessDate || got.QueuePosition.Int64 != 2 || got.EstimatedWaitMinutes.Valid {
		t.Fatalf("unestimated ticket = %+v, err = %v", got, err)
	}
	if _, err := repo.FindCustomerTicket(ctx, other, ticketID); !errors.Is(err, ErrTicketNotFound) {
		t.Fatalf("non-owner ticket error = %v", err)
	}
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO tickets
		(id, branch_id, service_id, queue_id, customer_id, business_date, ticket_number,
		 status, joined_at, called_at, started_at, completed_at, assigned_operator_id)
		SELECT gen_random_uuid(),$1,$2,$2,$3,$5, (i+2)::text,'COMPLETED',
			now()-interval '4h',now()-interval '3h',now()-interval '2h2m',now()-interval '2h',$4
		FROM generate_series(1,5) i`, database.DemoBranchID, database.DemoServiceID,
		database.DemoCustomerID, database.DemoOperatorID, businessDate); err != nil {
		t.Fatal(err)
	}
	got, err = repo.FindCustomerTicket(ctx, database.DemoCustomerID, ticketID)
	if err != nil || got.QueuePosition.Int64 != 2 || !got.EstimatedWaitMinutes.Valid || got.EstimatedWaitMinutes.Int64 != 2 {
		t.Fatalf("estimated ticket = %+v, err = %v", got, err)
	}
	previous, err := repo.FindCustomerTicket(ctx, other, previousID)
	if err != nil || previous.Status != "WAITING" || !previous.QueuePosition.Valid ||
		previous.QueuePosition.Int64 != 1 || previous.QueueCurrentBusinessDate || previous.EstimatedWaitMinutes.Valid {
		t.Fatalf("previous business-date ticket = %+v, err = %v", previous, err)
	}
	shortLookback := NewRepository(db, Settings{WaitEstimateLookback: time.Hour})
	got, err = shortLookback.FindCustomerTicket(ctx, database.DemoCustomerID, ticketID)
	if err != nil || got.EstimatedWaitMinutes.Valid {
		t.Fatalf("short lookback ticket = %+v, err = %v", got, err)
	}
	if _, err := repo.CancelCustomerTicket(ctx, other, aheadID); err != nil {
		t.Fatal(err)
	}
	got, err = repo.FindCustomerTicket(ctx, database.DemoCustomerID, ticketID)
	if err != nil || got.QueuePosition.Int64 != 1 || !got.EstimatedWaitMinutes.Valid || got.EstimatedWaitMinutes.Int64 != 0 {
		t.Fatalf("next ticket = %+v, err = %v", got, err)
	}
	if _, err := repo.CancelCustomerTicket(ctx, database.DemoCustomerID, ticketID); err != nil {
		t.Fatal(err)
	}
	got, err = repo.FindCustomerTicket(ctx, database.DemoCustomerID, ticketID)
	if err != nil || got.QueuePosition.Valid || got.EstimatedWaitMinutes.Valid {
		t.Fatalf("cancelled ticket = %+v, err = %v", got, err)
	}
	if called, found, err := repo.CallNext(ctx, CallNextInput{
		OperatorID: database.DemoOperatorID, BranchID: database.DemoBranchID, ServiceID: database.DemoServiceID,
	}); err != nil || found {
		t.Fatalf("old date must not be callable today: ticket=%+v, found=%v, err=%v", called, found, err)
	}
	previous, err = repo.FindCustomerTicket(ctx, other, previousID)
	if err != nil || previous.Status != "WAITING" {
		t.Fatalf("old date state changed: ticket=%+v, err=%v", previous, err)
	}
}
