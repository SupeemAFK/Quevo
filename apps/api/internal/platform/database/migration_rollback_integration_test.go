//go:build integration

package database

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

// The multi-queue down migration must handle ordinary tied sequences and the
// active-ticket collisions that the per-queue uniqueness rules allow.
func TestMultiQueueCountersRollback(t *testing.T) {
	ctx, sqlDB := newRollbackPostgresDB(t)

	const (
		branchID     = "20000000-0000-4000-8000-000000000001"
		serviceID    = "20000000-0000-4000-8000-000000000002"
		customerID   = "20000000-0000-4000-8000-000000000003"
		otherUserID  = "20000000-0000-4000-8000-000000000004"
		operatorID   = "20000000-0000-4000-8000-000000000005"
		priorityID   = "20000000-0000-4000-8000-000000000006"
		ticket1ID    = "20000000-0000-4000-8000-000000000007"
		ticket2ID    = "20000000-0000-4000-8000-000000000008"
		ticket3ID    = "20000000-0000-4000-8000-000000000009"
		operator2ID  = "20000000-0000-4000-8000-00000000000a"
		newTicketID  = "20000000-0000-4000-8000-00000000000b"
		priority2ID  = "20000000-0000-4000-8000-00000000000c"
		businessDate = "2026-11-29"
	)

	mustExec(t, ctx, sqlDB, `INSERT INTO users (id, role, display_name, email, password_hash) VALUES
		($1, 'CUSTOMER', 'Rollback Customer', 'rollback-customer@quevo.local', 'hash'),
		($2, 'CUSTOMER', 'Other Customer', 'rollback-other@quevo.local', 'hash'),
		($3, 'OPERATOR', 'Rollback Operator', 'rollback-operator@quevo.local', 'hash'),
		($4, 'OPERATOR', 'Second Operator', 'rollback-operator-two@quevo.local', 'hash')`,
		customerID, otherUserID, operatorID, operator2ID)
	mustExec(t, ctx, sqlDB, `INSERT INTO branches (id, name, timezone) VALUES ($1, 'Rollback Branch', 'UTC')`, branchID)
	mustExec(t, ctx, sqlDB, `INSERT INTO services (id, branch_id, name, active) VALUES ($1, $2, 'Rollback Service', true)`, serviceID, branchID)
	mustExec(t, ctx, sqlDB, `INSERT INTO service_queues (id, branch_id, service_id, name, active) VALUES
		($1, $2, $3, 'Priority queue', true),
		($4, $2, $3, 'Express queue', true)`, priorityID, branchID, serviceID, priority2ID)
	// Both queues issued the same number of tickets: the strict ">" collapse
	// leaves both rows and the restored primary key fails.
	mustExec(t, ctx, sqlDB, `INSERT INTO queue_sequences (branch_id, service_id, queue_id, business_date, last_issued) VALUES
		($1, $2, $2, $4, 3),
		($1, $2, $3, $4, 3),
		($1, $2, $5, $4, 1)`, branchID, serviceID, priorityID, businessDate, priority2ID)
	mustExec(t, ctx, sqlDB, `INSERT INTO tickets
		(id, branch_id, service_id, queue_id, business_date, ticket_number, customer_id, status, joined_at, called_at, assigned_operator_id)
		VALUES
		($1, $2, $3, $3, $6, '1', $4, 'WAITING', now(), NULL, NULL),
		($5, $2, $3, $8, $6, '2', $4, 'PENDING', now(), now(), $9),
		($7, $2, $3, $11, $6, '3', $4, 'PENDING', now() + interval '1 second', now() + interval '1 second', $10)`,
		ticket1ID, branchID, serviceID, customerID, ticket2ID, businessDate, ticket3ID, priorityID, operatorID, operator2ID, priority2ID)

	for _, name := range []string{
		"000006_customer_cancellation.down.sql",
		"000005_operator_no_show.down.sql",
		"000005_multi_queue_counters.down.sql",
	} {
		contents, err := os.ReadFile(filepath.Join("migrations", name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for _, statement := range splitSQLStatements(string(contents)) {
			if _, err := sqlDB.ExecContext(ctx, statement); err != nil {
				t.Fatalf("apply %s: %v\n%s", name, err, statement)
			}
		}
	}

	var sequenceCount int
	if err := sqlDB.QueryRowContext(ctx, `SELECT count(*) FROM queue_sequences
		WHERE branch_id = $1 AND service_id = $2 AND business_date = $3`, branchID, serviceID, businessDate).Scan(&sequenceCount); err != nil {
		t.Fatalf("count collapsed sequences: %v", err)
	}
	if sequenceCount != 1 {
		t.Fatalf("collapsed sequences = %d; want 1", sequenceCount)
	}
	var lastIssued int64
	if err := sqlDB.QueryRowContext(ctx, `SELECT last_issued FROM queue_sequences
		WHERE branch_id = $1 AND service_id = $2 AND business_date = $3`, branchID, serviceID, businessDate).Scan(&lastIssued); err != nil {
		t.Fatalf("read collapsed sequence: %v", err)
	}
	if lastIssued != 3 {
		t.Fatalf("collapsed last_issued = %d; want 3", lastIssued)
	}

	var queueColumnExists, queuesTableExists bool
	if err := sqlDB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_name = 'tickets' AND column_name = 'queue_id')`).Scan(&queueColumnExists); err != nil {
		t.Fatalf("check tickets.queue_id: %v", err)
	}
	if queueColumnExists {
		t.Fatal("tickets.queue_id still exists after rollback")
	}
	if err := sqlDB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.tables
		WHERE table_name = 'service_queues')`).Scan(&queuesTableExists); err != nil {
		t.Fatalf("check service_queues: %v", err)
	}
	if queuesTableExists {
		t.Fatal("service_queues still exists after rollback")
	}

	var activeCount int
	if err := sqlDB.QueryRowContext(ctx, `SELECT count(*) FROM tickets
		WHERE customer_id = $1 AND branch_id = $2 AND service_id = $3 AND business_date = $4
		AND status IN ('WAITING', 'PENDING', 'OPERATING')`, customerID, branchID, serviceID, businessDate).Scan(&activeCount); err != nil {
		t.Fatalf("count active customer tickets: %v", err)
	}
	if activeCount != 1 {
		t.Fatalf("active customer tickets = %d; want the most advanced ticket only", activeCount)
	}
	var retainedStatus string
	if err := sqlDB.QueryRowContext(ctx, `SELECT status FROM tickets WHERE id = $1`, ticket2ID).Scan(&retainedStatus); err != nil {
		t.Fatalf("read retained ticket: %v", err)
	}
	if retainedStatus != "PENDING" {
		t.Fatalf("retained ticket status = %s; want PENDING", retainedStatus)
	}
	var waitingDuplicate int
	if err := sqlDB.QueryRowContext(ctx, `SELECT count(*) FROM tickets WHERE id = $1`, ticket1ID).Scan(&waitingDuplicate); err != nil {
		t.Fatalf("read waiting duplicate: %v", err)
	}
	if waitingDuplicate != 0 {
		t.Fatal("unserved duplicate WAITING ticket should be removed during rollback")
	}
	var skipped string
	if err := sqlDB.QueryRowContext(ctx, `SELECT status FROM tickets WHERE id = $1`, ticket3ID).Scan(&skipped); err != nil {
		t.Fatalf("read called duplicate: %v", err)
	}
	if skipped != "SKIPPED" {
		t.Fatalf("called duplicate status = %s; want SKIPPED", skipped)
	}

	var duplicateNumbers int
	if err := sqlDB.QueryRowContext(ctx, `SELECT count(*) FROM (
		SELECT ticket_number FROM tickets
		WHERE branch_id = $1 AND service_id = $2 AND business_date = $3
		GROUP BY ticket_number HAVING count(*) > 1
	) AS duplicates`, branchID, serviceID, businessDate).Scan(&duplicateNumbers); err != nil {
		t.Fatalf("count duplicate ticket numbers: %v", err)
	}
	if duplicateNumbers != 0 {
		t.Fatalf("duplicate ticket numbers = %d; want 0", duplicateNumbers)
	}

	// The compatibility triggers must not keep referencing dropped columns or tables.
	mustExec(t, ctx, sqlDB, `INSERT INTO tickets
		(id, branch_id, service_id, business_date, ticket_number, customer_id, status)
		VALUES ($1, $2, $3, $4, '4', $5, 'WAITING')`,
		newTicketID, branchID, serviceID, businessDate, otherUserID)
}

func newRollbackPostgresDB(t *testing.T) (context.Context, *sql.DB) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)

	container, err := postgres.Run(ctx,
		"postgres:17-alpine",
		postgres.WithDatabase("quevo_rollback_test"),
		postgres.WithUsername("quevo"),
		postgres.WithPassword("quevo-test"),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatalf("start PostgreSQL container: %v", err)
	}
	t.Cleanup(func() {
		if err := testcontainers.TerminateContainer(container); err != nil {
			t.Errorf("stop PostgreSQL container: %v", err)
		}
	})

	databaseURL, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("get PostgreSQL connection string: %v", err)
	}
	gormDB, err := Open(databaseURL, PoolConfig{
		MaxIdleConns: 2, MaxOpenConns: 10, ConnMaxLifetime: time.Minute,
	})
	if err != nil {
		t.Fatalf("open GORM connection: %v", err)
	}
	sqlDB, err := gormDB.DB()
	if err != nil {
		t.Fatalf("get SQL connection pool: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := Migrate(ctx, gormDB); err != nil {
		t.Fatalf("migrate PostgreSQL schema: %v", err)
	}
	return ctx, sqlDB
}

func mustExec(t *testing.T, ctx context.Context, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(ctx, query, args...); err != nil {
		t.Fatalf("exec %s: %v", query, err)
	}
}
