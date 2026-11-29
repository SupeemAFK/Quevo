//go:build integration

package queue

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"example.com/quevo/apps/api/internal/auth"
	"example.com/quevo/apps/api/internal/platform/database"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// A migration replay over the populated UAT database must remove the abandoned
// PR #86 customer-wide active-ticket index. Otherwise JoinQueue's per-queue
// duplicate check passes but the old index rejects the second queue's insert.
func TestMultiQueueMigrationReplayAllowsTwoQueuesPerCustomer(t *testing.T) {
	ctx, gormDB, sqlDB := newSeededPostgresDB(t)

	// Reproduce the legacy index left by 000005_one_active_ticket_per_customer.
	mustReplayExec(t, ctx, sqlDB, `CREATE UNIQUE INDEX tickets_one_active_customer
		ON tickets (customer_id)
		WHERE status IN ('WAITING', 'PENDING', 'OPERATING')`)
	// Removing only this ledger entry makes Migrate replay the current migration,
	// just as the old PR #86 filenames do on the populated UAT database.
	mustReplayExec(t, ctx, sqlDB, `DELETE FROM schema_migrations WHERE version = '000005_multi_queue_counters'`)
	if err := database.Migrate(ctx, gormDB); err != nil {
		t.Fatalf("replay multi-queue migration: %v", err)
	}

	var legacyIndexExists bool
	if err := sqlDB.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM pg_indexes WHERE schemaname = 'public' AND indexname = 'tickets_one_active_customer'
	)`).Scan(&legacyIndexExists); err != nil {
		t.Fatalf("check legacy customer index: %v", err)
	}
	if legacyIndexExists {
		t.Fatal("legacy tickets_one_active_customer index survived migration replay")
	}
	var perQueueIndexExists bool
	if err := sqlDB.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM pg_indexes WHERE schemaname = 'public' AND indexname = 'tickets_one_active_customer_per_queue'
	)`).Scan(&perQueueIndexExists); err != nil {
		t.Fatalf("check per-queue customer index: %v", err)
	}
	if !perQueueIndexExists {
		t.Fatal("per-queue customer index missing after migration replay")
	}

	priorityQueueID := uuid.NewString()
	mustReplayExec(t, ctx, sqlDB, `INSERT INTO service_queues (id, branch_id, service_id, name, active)
		VALUES ($1, $2, $3, 'Priority queue', true)`,
		priorityQueueID, database.DemoBranchID, database.DemoServiceID)
	// Keep ticket numbers distinct so the only blocker for the second queue is
	// the legacy customer-wide active-ticket index, not service-wide numbering.
	mustReplayExec(t, ctx, sqlDB, `INSERT INTO queue_sequences
		(branch_id, service_id, queue_id, business_date, last_issued)
		SELECT $1, $2, $3, (now() AT TIME ZONE b.timezone)::date, 1
		FROM branches b WHERE b.id = $1`,
		database.DemoBranchID, database.DemoServiceID, priorityQueueID)

	passwordHash, err := bcrypt.GenerateFromPassword([]byte("local-demo-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash test password: %v", err)
	}
	if _, err := sqlDB.ExecContext(ctx, `UPDATE users SET password_hash = $1 WHERE id = $2`,
		passwordHash, database.DemoCustomerID); err != nil {
		t.Fatalf("set test customer password: %v", err)
	}

	authService := auth.NewService(auth.NewGORMRepository(gormDB), time.Hour)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	api := router.Group("/api/v1")
	auth.RegisterRoutes(api, authService)
	RegisterRoutes(api, authService, NewRepository(gormDB))
	customer := loginQueueAPIUser(t, router, database.DemoCustomerEmail)

	joinPath := "/api/v1/branches/" + database.DemoBranchID + "/services/" + database.DemoServiceID + "/tickets"
	mainJoin := queueAPIRequest(router, http.MethodPost, joinPath, nil, customer)
	if mainJoin.Code != http.StatusCreated {
		t.Fatalf("join main queue = %d: %s", mainJoin.Code, mainJoin.Body.String())
	}
	priorityJoin := queueAPIRequest(router, http.MethodPost, joinPath,
		map[string]string{"queueId": priorityQueueID}, customer)
	if priorityJoin.Code != http.StatusCreated {
		t.Fatalf("join second queue = %d: %s", priorityJoin.Code, priorityJoin.Body.String())
	}

	var mainTicket, priorityTicket TicketResponse
	if err := json.Unmarshal(mainJoin.Body.Bytes(), &mainTicket); err != nil {
		t.Fatalf("decode main queue ticket: %v", err)
	}
	if err := json.Unmarshal(priorityJoin.Body.Bytes(), &priorityTicket); err != nil {
		t.Fatalf("decode second queue ticket: %v", err)
	}
	if mainTicket.QueueID != database.DemoServiceID {
		t.Fatalf("main ticket queue = %q; want %q", mainTicket.QueueID, database.DemoServiceID)
	}
	if priorityTicket.QueueID != priorityQueueID {
		t.Fatalf("second ticket queue = %q; want %q", priorityTicket.QueueID, priorityQueueID)
	}

	var activeCount int
	if err := sqlDB.QueryRowContext(ctx, `SELECT count(*) FROM tickets
		WHERE customer_id = $1 AND status IN ('WAITING', 'PENDING', 'OPERATING')`,
		database.DemoCustomerID).Scan(&activeCount); err != nil {
		t.Fatalf("count active customer tickets: %v", err)
	}
	if activeCount != 2 {
		t.Fatalf("active customer tickets = %d; want 2", activeCount)
	}
}

func mustReplayExec(t *testing.T, ctx context.Context, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(ctx, query, args...); err != nil {
		t.Fatalf("exec %s: %v", query, err)
	}
}
