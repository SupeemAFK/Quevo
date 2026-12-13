//go:build integration

package queue

import (
	"errors"
	"testing"
	"time"

	"example.com/quevo/apps/api/internal/platform/database"
	"github.com/google/uuid"
)

func TestServiceSummaryDateWindow(t *testing.T) {
	ctx, db, sqlDB := newSeededPostgresDB(t)
	if _, err := database.SeedDemo(ctx, db, database.SeedCredentials{CustomerPasswordHash: "customer-hash", OperatorPasswordHash: "operator-hash", ManagerPasswordHash: "manager-hash"}, nil); err != nil {
		t.Fatal(err)
	}
	for i, ticket := range []struct {
		status, joined             string
		called, started, completed any
		skipped, cancelled, noShow any
		operator                   any
	}{
		{"COMPLETED", "2026-11-30T23:59:30Z", "2026-12-01T00:00:00Z", "2026-12-01T00:02:00Z", "2026-12-01T00:04:00Z", nil, nil, nil, database.DemoOperatorID},
		{"SKIPPED", "2026-12-01T12:00:00Z", "2026-12-01T12:01:30Z", nil, nil, "2026-12-01T12:05:00Z", nil, nil, database.DemoOperatorID},
		{"CANCELLED", "2026-12-01T10:00:00Z", nil, nil, nil, nil, "2026-12-01T10:05:00Z", nil, nil},
		{"NO_SHOW", "2026-12-01T23:59:59Z", "2026-12-02T00:00:00Z", nil, nil, nil, nil, "2026-12-02T00:05:00Z", database.DemoOperatorID},
		{"NO_SHOW", "2026-11-30T11:00:00Z", "2026-11-30T11:01:00Z", nil, nil, nil, nil, "2026-12-01T11:05:00Z", database.DemoOperatorID},
	} {
		_, err := sqlDB.ExecContext(ctx, `INSERT INTO tickets
			(id, branch_id, service_id, queue_id, business_date, ticket_number, customer_id, status,
			joined_at, called_at, started_at, completed_at, skipped_at, cancelled_at, no_show_at, assigned_operator_id)
			VALUES ($1,$2,$3,$3,'2026-12-01',$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
			uuid.NewString(), database.DemoBranchID, database.DemoServiceID, string(rune('1'+i)),
			database.DemoCustomerID, ticket.status, ticket.joined, ticket.called, ticket.started, ticket.completed,
			ticket.skipped, ticket.cancelled, ticket.noShow, ticket.operator)
		if err != nil {
			t.Fatal(err)
		}
	}
	repo := NewRepository(db)
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 1)
	got, err := repo.ServiceSummary(ctx, database.DemoManagerID, database.DemoBranchID, database.DemoServiceID, from, to)
	if err != nil || got.Completed != 1 || got.Skipped != 1 || got.Cancelled != 1 || got.NoShow != 1 ||
		got.AverageWaitSeconds == nil || *got.AverageWaitSeconds != 60 || got.AverageServiceSeconds == nil || *got.AverageServiceSeconds != 120 {
		t.Fatalf("summary = %+v, err = %v", got, err)
	}
	empty, err := repo.ServiceSummary(ctx, database.DemoManagerID, database.DemoBranchID, database.DemoServiceID, from.AddDate(0, 0, 5), to.AddDate(0, 0, 5))
	if err != nil || empty != (ServiceSummary{}) {
		t.Fatalf("empty summary = %+v, err = %v", empty, err)
	}
	if _, err := repo.ServiceSummary(ctx, database.DemoManagerID, uuid.NewString(), database.DemoServiceID, from, to); !errors.Is(err, ErrManagerForbidden) {
		t.Fatalf("cross-branch summary err = %v", err)
	}
	if _, err := repo.ServiceSummary(ctx, database.DemoManagerID, database.DemoBranchID, uuid.NewString(), from, to); !errors.Is(err, ErrServiceNotFound) {
		t.Fatalf("missing service summary err = %v", err)
	}
}
