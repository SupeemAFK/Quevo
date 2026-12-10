//go:build integration

package queue

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"example.com/quevo/apps/api/internal/platform/database"
	"github.com/google/uuid"
)

func TestTicketFeedbackEligibilityUniquenessAndPrivateReporting(t *testing.T) {
	ctx, db, sqlDB := newSeededPostgresDB(t)
	if _, err := database.SeedDemo(ctx, db, database.SeedCredentials{
		CustomerPasswordHash: "customer-hash", OperatorPasswordHash: "operator-hash", ManagerPasswordHash: "manager-hash",
	}, nil); err != nil {
		t.Fatal(err)
	}
	branch, service := database.DemoBranchID, database.DemoServiceID
	customer, operator, manager := database.DemoCustomerID, database.DemoOperatorID, database.DemoManagerID
	repo := NewRepository(db)
	waiting, err := repo.JoinQueue(ctx, JoinQueueInput{CustomerID: customer, BranchID: branch, ServiceID: service})
	if err != nil {
		t.Fatal(err)
	}
	recent, expired, noComment := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for i, fixture := range []struct{ id, age string }{{recent, "1 hour"}, {expired, "8 days"}, {noComment, "2 hours"}} {
		if _, err := sqlDB.ExecContext(ctx, `INSERT INTO tickets
			(id, branch_id, service_id, queue_id, business_date, ticket_number, customer_id, status,
			joined_at, called_at, started_at, completed_at, assigned_operator_id)
			VALUES ($1,$2,$3,$3,'2026-11-01',$4,$5,'COMPLETED',now()-$6::interval-interval '5 minutes',
				now()-$6::interval-interval '4 minutes',now()-$6::interval-interval '3 minutes',now()-$6::interval,$7)`,
			fixture.id, branch, service, strconv.Itoa(i+10), customer, fixture.age, operator); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[string]string{recent: "eligible", expired: "closed", waiting.ID: ""} {
		value, err := repo.FindCustomerTicket(ctx, customer, id)
		if err != nil || value.FeedbackState != want {
			t.Fatalf("feedback state for %s = %q, err = %v; want %q", id, value.FeedbackState, err, want)
		}
	}
	configured := NewRepository(db, Settings{FeedbackWindow: 30 * time.Minute})
	if err := configured.SubmitTicketFeedback(ctx, customer, recent, 4, ""); !errors.Is(err, ErrFeedbackUnavailable) {
		t.Fatalf("configured feedback window = %v", err)
	}
	for _, entry := range []struct {
		actor, ticket string
		rating        int
		comment       string
		want          error
	}{
		{uuid.NewString(), recent, 4, "", ErrTicketNotFound},
		{customer, waiting.ID, 4, "", ErrFeedbackUnavailable},
		{customer, expired, 4, "", ErrFeedbackUnavailable},
		{customer, recent, 6, "", ErrInvalidInput},
		{customer, recent, 4, strings.Repeat("界", 501), ErrInvalidInput},
	} {
		if err := repo.SubmitTicketFeedback(ctx, entry.actor, entry.ticket, entry.rating, entry.comment); !errors.Is(err, entry.want) {
			t.Fatalf("feedback ticket %s: error = %v; want %v", entry.ticket, err, entry.want)
		}
	}
	start := make(chan struct{})
	done := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			done <- repo.SubmitTicketFeedback(ctx, customer, recent, 5, "  Helpful service  ")
		}()
	}
	close(start)
	succeeded, duplicates := 0, 0
	for range 2 {
		switch err := <-done; {
		case err == nil:
			succeeded++
		case errors.Is(err, ErrFeedbackAlreadySubmitted):
			duplicates++
		default:
			t.Fatal(err)
		}
	}
	if succeeded != 1 || duplicates != 1 {
		t.Fatalf("concurrent feedback: %d successful, %d duplicate", succeeded, duplicates)
	}
	got, err := repo.FindCustomerTicket(ctx, customer, recent)
	if err != nil || got.FeedbackState != "submitted" {
		t.Fatalf("submitted feedback state: %+v, err = %v", got, err)
	}
	if err := repo.SubmitTicketFeedback(ctx, customer, noComment, 3, ""); err != nil {
		t.Fatal(err)
	}
	result, err := repo.ServiceFeedback(ctx, manager, branch, service)
	if err != nil || result.ResponseCount != 2 || result.AverageRating == nil || *result.AverageRating != 4 ||
		len(result.RecentComments) != 1 || result.RecentComments[0] != "Helpful service" {
		t.Fatalf("manager feedback = %+v, err = %v", result, err)
	}
	for _, actor := range []string{operator, customer} {
		if _, err := repo.ServiceFeedback(ctx, actor, branch, service); !errors.Is(err, ErrManagerForbidden) {
			t.Fatalf("non-manager report = %v", err)
		}
	}
	if _, err := repo.ServiceFeedback(ctx, manager, uuid.NewString(), service); !errors.Is(err, ErrManagerForbidden) {
		t.Fatalf("cross-branch report = %v", err)
	}
	if _, err := repo.ServiceFeedback(ctx, manager, branch, uuid.NewString()); !errors.Is(err, ErrServiceNotFound) {
		t.Fatalf("missing service report = %v", err)
	}
}
