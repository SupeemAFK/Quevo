//go:build integration

package queue

import (
	"errors"
	"testing"

	"example.com/quevo/apps/api/internal/platform/database"
	"github.com/google/uuid"
)

func TestBranchOperationsReportsLocalDayAndThreshold(t *testing.T) {
	ctx, db, sqlDB := newSeededPostgresDB(t)
	if _, err := database.SeedDemo(ctx, db, database.SeedCredentials{
		CustomerPasswordHash: "customer-hash", OperatorPasswordHash: "operator-hash", ManagerPasswordHash: "manager-hash",
	}, nil); err != nil {
		t.Fatal(err)
	}
	branch, queue := database.DemoBranchID, database.DemoServiceID
	if _, err := sqlDB.ExecContext(ctx, "UPDATE branches SET timezone = 'America/Los_Angeles' WHERE id = $1", branch); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	if err := repo.CreateCounter(ctx, database.DemoManagerID, branch, "Enabled desk"); err != nil {
		t.Fatal(err)
	}
	empty, err := repo.BranchOperations(ctx, database.DemoManagerID, branch)
	if err != nil || len(empty.Queues) != 1 || empty.AlertCount != 0 || empty.Queues[0].Waiting != 0 ||
		empty.EnabledCounters != 1 || empty.AssignedOperators != 1 || empty.Queues[0].WaitThresholdMinutes != 15 {
		t.Fatalf("empty operations = %+v, err = %v", empty, err)
	}

	if _, err := sqlDB.ExecContext(ctx, `WITH day AS (
		SELECT (now() AT TIME ZONE timezone)::date AS local_day,
			(now() AT TIME ZONE timezone)::date::timestamp AT TIME ZONE timezone AS start_of_day
		FROM branches WHERE id=$1
	)
	INSERT INTO tickets
		(id, branch_id, service_id, queue_id, business_date, ticket_number, customer_id, status,
		 joined_at, called_at, started_at, completed_at, assigned_operator_id)
	SELECT gen_random_uuid(),$1,$2,$2,local_day + offset_days,number,$3,status,
		CASE WHEN status = 'WAITING' THEN now()-interval '20m' ELSE start_of_day-interval '10m' END,
		CASE WHEN status <> 'WAITING' THEN start_of_day-interval '9m' END,
		CASE WHEN status <> 'WAITING' THEN start_of_day-interval '8m' END,
		CASE WHEN status = 'COMPLETED' THEN start_of_day + completion_offset END,
		CASE WHEN status <> 'WAITING' THEN $4::uuid END
	FROM day CROSS JOIN (VALUES
		(0,'1','WAITING',NULL::interval),(-1,'1','WAITING',NULL::interval),
		(-1,'2','COMPLETED',interval '0s'),(-1,'3','COMPLETED',interval '-1s'),
		(-2,'4','OPERATING',NULL::interval)
	) fixture(offset_days, number, status, completion_offset)`, branch, queue, database.DemoCustomerID, database.DemoOperatorID); err != nil {
		t.Fatal(err)
	}
	got, err := repo.BranchOperations(ctx, database.DemoManagerID, branch)
	if err != nil || got.BusinessDate != empty.BusinessDate || got.Timezone != "America/Los_Angeles" || len(got.Queues) != 1 ||
		got.Queues[0].Waiting != 1 || got.Queues[0].Completed != 1 || got.Queues[0].InService != 1 ||
		got.Queues[0].LongestWaitSeconds < 20*60 || !got.Queues[0].WaitAlert || got.AlertCount != 1 {
		t.Fatalf("operations = %+v, err = %v", got, err)
	}
	if err := repo.SetWaitThreshold(ctx, database.DemoManagerID, branch, queue, 30); err != nil {
		t.Fatal(err)
	}
	got, err = repo.BranchOperations(ctx, database.DemoManagerID, branch)
	if err != nil || got.AlertCount != 0 || got.Queues[0].WaitAlert || got.Queues[0].WaitThresholdMinutes != 30 {
		t.Fatalf("operations after raising threshold = %+v, err = %v", got, err)
	}
	if _, err := repo.BranchOperations(ctx, database.DemoOperatorID, branch); !errors.Is(err, ErrManagerForbidden) {
		t.Fatalf("operator operations = %v", err)
	}
	if _, err := repo.BranchOperations(ctx, database.DemoManagerID, uuid.NewString()); !errors.Is(err, ErrManagerForbidden) {
		t.Fatalf("cross-branch operations = %v", err)
	}
	if err := repo.SetWaitThreshold(ctx, database.DemoCustomerID, branch, queue, 1); !errors.Is(err, ErrManagerForbidden) {
		t.Fatalf("customer threshold = %v", err)
	}
}
