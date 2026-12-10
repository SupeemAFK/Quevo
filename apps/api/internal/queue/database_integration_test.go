//go:build integration

package queue

import (
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"

	"example.com/quevo/apps/api/internal/platform/database"
)

func TestMigrationsAndSeedAreIdempotent(t *testing.T) {
	ctx, gormDB, db := newTestPostgresDB(t)

	if err := database.Migrate(ctx, gormDB); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	var migrationCount int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM schema_migrations").Scan(&migrationCount); err != nil {
		t.Fatalf("count migration records: %v", err)
	}
	var handoffMigrationRecorded bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM schema_migrations WHERE version = '000003_sprint1_ticket_handoffs'
	)`).Scan(&handoffMigrationRecorded); err != nil {
		t.Fatalf("check ticket handoff migration record: %v", err)
	}
	if !handoffMigrationRecorded {
		t.Fatal("ticket handoff migration is missing from the migration ledger")
	}
	var handoffTableExists bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('public.ticket_handoffs') IS NOT NULL`).Scan(&handoffTableExists); err != nil {
		t.Fatalf("check ticket handoff audit table: %v", err)
	}
	if !handoffTableExists {
		t.Fatal("ticket handoff audit table is missing after migration")
	}
	var branchManagersTableExists bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('public.branch_managers') IS NOT NULL`).Scan(&branchManagersTableExists); err != nil {
		t.Fatalf("check branch manager assignment table: %v", err)
	}
	if !branchManagersTableExists {
		t.Fatal("branch manager assignment table is missing after migration")
	}
	var serviceNameIndexExists bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM pg_indexes WHERE schemaname = 'public' AND indexname = 'services_branch_name_unique'
	)`).Scan(&serviceNameIndexExists); err != nil {
		t.Fatalf("check branch service name index: %v", err)
	}
	if !serviceNameIndexExists {
		t.Fatal("branch-scoped service name uniqueness index is missing after migration")
	}
	if err := database.Migrate(ctx, gormDB); err != nil {
		t.Fatalf("apply migrations a second time: %v", err)
	}
	var repeatedMigrationCount int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM schema_migrations").Scan(&repeatedMigrationCount); err != nil {
		t.Fatalf("count migration records after repeat: %v", err)
	}
	if repeatedMigrationCount != migrationCount {
		t.Fatalf("migration records after repeat = %d, want %d", repeatedMigrationCount, migrationCount)
	}
	_, err := database.SeedDemo(ctx, gormDB, database.SeedCredentials{
		CustomerPasswordHash: "undelivered-customer-hash",
		OperatorPasswordHash: "undelivered-operator-hash",
	}, func(created database.SeededAccounts) error {
		if !created.Customer || !created.Operator {
			t.Error("credential delivery did not receive both new demo accounts")
		}
		return io.ErrClosedPipe
	})
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("seed with failed delivery = %v, want closed pipe", err)
	}

	created, err := database.SeedDemo(ctx, gormDB, database.SeedCredentials{
		CustomerPasswordHash: "test-customer-hash",
		OperatorPasswordHash: "test-operator-hash",
	}, nil)
	if err != nil {
		t.Fatalf("seed demo data: %v", err)
	}
	if !created.Customer || !created.Operator {
		t.Fatal("first seed did not report both new demo accounts")
	}
	created, err = database.SeedDemo(ctx, gormDB, database.SeedCredentials{
		CustomerPasswordHash: "new-customer-hash",
		OperatorPasswordHash: "new-operator-hash",
	}, nil)
	if err != nil {
		t.Fatalf("seed demo data a second time: %v", err)
	}
	if created.Customer || created.Operator {
		t.Fatal("second seed reported an existing demo account as new")
	}
	var unchangedPasswords int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE
		(id = $1 AND password_hash = 'test-customer-hash') OR
		(id = $2 AND password_hash = 'test-operator-hash')`,
		database.DemoCustomerID, database.DemoOperatorID).Scan(&unchangedPasswords); err != nil {
		t.Fatalf("check preserved demo passwords: %v", err)
	}
	if unchangedPasswords != 2 {
		t.Fatal("repeated seed changed a demo password")
	}

	for _, table := range []struct {
		name string
		want int
	}{
		{name: "branches", want: 1},
		{name: "services", want: 1},
		{name: "users", want: 2},
		{name: "operator_services", want: 1},
	} {
		var count int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM "+table.name).Scan(&count); err != nil {
			t.Fatalf("count %s: %v", table.name, err)
		}
		if count != table.want {
			t.Errorf("%s rows = %d, want %d", table.name, count, table.want)
		}
	}
}

func TestSeedDemoManagerAssignment(t *testing.T) {
	ctx, gormDB, db := newTestPostgresDB(t)
	if err := database.Migrate(ctx, gormDB); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	credentials := database.SeedCredentials{
		CustomerPasswordHash: "test-customer-hash",
		OperatorPasswordHash: "test-operator-hash",
		ManagerPasswordHash:  "test-manager-hash",
	}
	created, err := database.SeedDemo(ctx, gormDB, credentials, nil)
	if err != nil {
		t.Fatalf("seed demo data with manager: %v", err)
	}
	if !created.Manager {
		t.Fatal("first seed did not report the new demo manager")
	}
	var role string
	if err := db.QueryRowContext(ctx, `SELECT role FROM users WHERE id = $1`, database.DemoManagerID).Scan(&role); err != nil {
		t.Fatalf("read demo manager role: %v", err)
	}
	if role != "BRANCH_MANAGER" {
		t.Fatalf("demo manager role = %q; want BRANCH_MANAGER", role)
	}
	var assigned int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM branch_managers
		WHERE branch_id = $1 AND manager_id = $2`, database.DemoBranchID, database.DemoManagerID).Scan(&assigned); err != nil {
		t.Fatalf("count demo manager assignments: %v", err)
	}
	if assigned != 1 {
		t.Fatalf("demo manager assignments = %d; want 1", assigned)
	}

	created, err = database.SeedDemo(ctx, gormDB, database.SeedCredentials{
		CustomerPasswordHash: "new-customer-hash",
		OperatorPasswordHash: "new-operator-hash",
		ManagerPasswordHash:  "new-manager-hash",
	}, nil)
	if err != nil {
		t.Fatalf("seed demo data with manager a second time: %v", err)
	}
	if created.Manager {
		t.Fatal("second seed reported the existing demo manager as new")
	}
	var unchangedManagerPassword bool
	if err := db.QueryRowContext(ctx, `SELECT password_hash = 'test-manager-hash' FROM users
		WHERE id = $1`, database.DemoManagerID).Scan(&unchangedManagerPassword); err != nil {
		t.Fatalf("check preserved demo manager password: %v", err)
	}
	if !unchangedManagerPassword {
		t.Fatal("repeated seed changed the demo manager password")
	}
}

func TestUserNamingMigrationPreservesExistingData(t *testing.T) {
	ctx, gormDB, db := newTestPostgresDB(t)

	if _, err := db.ExecContext(ctx, `CREATE TABLE schema_migrations (
		version TEXT PRIMARY KEY,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`); err != nil {
		t.Fatalf("create existing migration ledger: %v", err)
	}
	migration, err := os.ReadFile("../platform/database/migrations/000001_sprint1_queue.up.sql")
	if err != nil {
		t.Fatalf("read initial migration: %v", err)
	}
	for _, statement := range strings.Split(string(migration), ";") {
		statement = strings.TrimSpace(statement)
		if statement == "" {
			continue
		}
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("apply initial migration: %v", err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO schema_migrations (version) VALUES ('000001_sprint1_queue')`); err != nil {
		t.Fatalf("record initial migration: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO app_users
		(id, role, display_name, login_identifier, credential_hash)
		VALUES ('20000000-0000-4000-8000-000000000001', 'CUSTOMER', 'Existing Customer', 'existing@example.test', 'bcrypt-hash')`); err != nil {
		t.Fatalf("insert existing user: %v", err)
	}

	if err := database.Migrate(ctx, gormDB); err != nil {
		t.Fatalf("apply user naming migration: %v", err)
	}
	var email, passwordHash string
	if err := db.QueryRowContext(ctx, `SELECT email, password_hash FROM users
		WHERE id = '20000000-0000-4000-8000-000000000001'`).Scan(&email, &passwordHash); err != nil {
		t.Fatalf("read renamed user: %v", err)
	}
	if email != "existing@example.test" || passwordHash != "bcrypt-hash" {
		t.Fatalf("renamed user = (%q, %q); want existing email and password hash", email, passwordHash)
	}
	var oldTableExists bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('public.app_users') IS NOT NULL`).Scan(&oldTableExists); err != nil {
		t.Fatalf("check old table name: %v", err)
	}
	if oldTableExists {
		t.Fatal("app_users still exists after the rename migration")
	}
}

func TestConcurrentMigrationRunsAreSerialized(t *testing.T) {
	ctx, gormDB, db := newTestPostgresDB(t)

	const callers = 5
	start := make(chan struct{})
	errors := make(chan error, callers)
	var group sync.WaitGroup
	group.Add(callers)
	for range callers {
		go func() {
			defer group.Done()
			<-start
			errors <- database.Migrate(ctx, gormDB)
		}()
	}
	close(start)
	group.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Errorf("concurrent migration: %v", err)
		}
	}

	var migrationCount int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM schema_migrations").Scan(&migrationCount); err != nil {
		t.Fatalf("count migration records: %v", err)
	}
	if migrationCount == 0 {
		t.Fatal("migration ledger is empty after concurrent migration")
	}
	var usersTableExists bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('public.users') IS NOT NULL`).Scan(&usersTableExists); err != nil {
		t.Fatalf("check migrated users table: %v", err)
	}
	if !usersTableExists {
		t.Fatal("users table does not exist after concurrent migration")
	}
}
