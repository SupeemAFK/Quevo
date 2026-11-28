//go:build integration

package queue

import (
	"testing"

	"example.com/quevo/apps/api/internal/platform/database"
	"github.com/google/uuid"
)

func TestMultiQueueManagementPostgres(t *testing.T) {
	ctx, gormDB, db := newSeededPostgresDB(t)
	repo := NewRepository(gormDB)

	manager := uuid.NewString()
	if _, err := db.ExecContext(ctx, `INSERT INTO users (id, role, display_name, email, password_hash)
		VALUES ($1, 'BRANCH_MANAGER', 'Manager', $2, 'test-hash')`, manager, manager+"@quevo.local"); err != nil {
		t.Fatalf("insert manager: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO branch_managers (branch_id, manager_id) VALUES ($1, $2)`, database.DemoBranchID, manager); err != nil {
		t.Fatalf("assign manager: %v", err)
	}
	branchID := database.DemoBranchID

	// Create a second queue under the seeded service.
	if err := repo.CreateQueue(ctx, manager, branchID, database.DemoServiceID, "Priority queue"); err != nil {
		t.Fatalf("create queue: %v", err)
	}
	// Rename + disable.
	var queueID string
	if err := db.QueryRowContext(ctx, `SELECT id::text FROM service_queues WHERE service_id = $1 AND name = 'Priority queue'`, database.DemoServiceID).Scan(&queueID); err != nil {
		t.Fatalf("find queue: %v", err)
	}
	if err := repo.UpdateQueue(ctx, manager, branchID, queueID, "Appointments", false); err != nil {
		t.Fatalf("update queue: %v", err)
	}
	var active bool
	if err := db.QueryRowContext(ctx, `SELECT active FROM service_queues WHERE id = $1`, queueID).Scan(&active); err != nil {
		t.Fatalf("read queue: %v", err)
	}
	if active {
		t.Fatal("queue not disabled")
	}

	// Counter + assignments.
	if err := repo.CreateCounter(ctx, manager, branchID, "Counter 2"); err != nil {
		t.Fatalf("create counter: %v", err)
	}
	var counterID string
	if err := db.QueryRowContext(ctx, `SELECT id::text FROM branch_counters WHERE branch_id = $1 AND name = 'Counter 2'`, branchID).Scan(&counterID); err != nil {
		t.Fatalf("find counter: %v", err)
	}
	if err := repo.SetCounterAssignments(ctx, manager, branchID, counterID, []string{queueID}, []string{database.DemoOperatorID}); err != nil {
		t.Fatalf("set assignments: %v", err)
	}
	counters, err := repo.ListCounters(ctx, manager, branchID)
	if err != nil {
		t.Fatalf("list counters: %v", err)
	}
	var found bool
	for _, counter := range counters {
		if counter.ID == counterID {
			found = len(counter.QueueIDs) == 1 && counter.QueueIDs[0] == queueID && len(counter.OperatorIDs) == 1 && counter.OperatorIDs[0] == database.DemoOperatorID
		}
	}
	if !found {
		t.Fatalf("assignments not persisted: %#v", counters)
	}
	// Revoking clears grants.
	if err := repo.SetCounterAssignments(ctx, manager, branchID, counterID, nil, nil); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	// Cross-branch operator rejected.
	other := uuid.NewString()
	if _, err := db.ExecContext(ctx, `INSERT INTO users (id, role, display_name, email, password_hash)
		VALUES ($1, 'OPERATOR', 'Other', $2, 'test-hash')`, other, other+"@quevo.local"); err != nil {
		t.Fatalf("insert other operator: %v", err)
	}
	if err := repo.SetCounterAssignments(ctx, manager, branchID, counterID, nil, []string{other}); err == nil {
		t.Fatal("cross-branch operator accepted")
	}
}
