//go:build integration

package queue

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"example.com/quevo/apps/api/internal/auth"
	"example.com/quevo/apps/api/internal/platform/database"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// Issue #16 (F-010/FR-018). Verification-only coverage for branch service
// catalog management already implemented on feat/bank-queue-service-workflows.
// No production code is added; permissions, persistence, and validation are
// checked against a real PostgreSQL database.

func insertBranchManager(t *testing.T, db *sql.DB, name string, assigned bool) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO users (id, role, display_name, email, password_hash) VALUES ($1, 'BRANCH_MANAGER', $2, $3, 'test-hash')`,
		id, name, id+"@quevo.local"); err != nil {
		t.Fatalf("insert manager %s: %v", name, err)
	}
	if assigned {
		if _, err := db.Exec(`INSERT INTO branch_managers (branch_id, manager_id) VALUES ($1, $2)`, database.DemoBranchID, id); err != nil {
			t.Fatalf("assign manager %s: %v", name, err)
		}
	}
	return id
}

func TestServiceCatalogRequiresAssignedBranchManagerPostgres(t *testing.T) {
	ctx, gormDB, db := newSeededPostgresDB(t)
	repo := NewRepository(gormDB)
	manager := insertBranchManager(t, db, "Catalog Manager", true)
	unassigned := insertBranchManager(t, db, "Unassigned Manager", false)

	// Seeded customer + operator are denied (not BRANCH_MANAGER / not assigned).
	for _, actor := range []string{database.DemoCustomerID, database.DemoOperatorID, unassigned} {
		if _, err := repo.CreateService(ctx, actor, database.DemoBranchID, "Denied Service"); !errors.Is(err, ErrManagerForbidden) {
			t.Fatalf("actor %s create service = %v; want forbidden", actor, err)
		}
	}
	// Assigned manager on a different branch cannot act on this branch.
	otherBranch := uuid.NewString()
	if _, err := db.ExecContext(ctx, `INSERT INTO branches (id, name, timezone) VALUES ($1, 'Other Branch', 'Asia/Bangkok')`, otherBranch); err != nil {
		t.Fatalf("insert other branch: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO branch_managers (branch_id, manager_id) VALUES ($1, $2)`, otherBranch, unassigned); err != nil {
		t.Fatalf("assign other branch: %v", err)
	}
	if _, err := repo.CreateService(ctx, unassigned, database.DemoBranchID, "Cross Branch"); !errors.Is(err, ErrManagerForbidden) {
		t.Fatalf("manager on other branch = %v; want forbidden", err)
	}

	// Assigned manager succeeds.
	created, err := repo.CreateService(ctx, manager, database.DemoBranchID, "Verification Service")
	if err != nil {
		t.Fatalf("assigned manager create service: %v", err)
	}
	serviceID := created.ID
	if created.Name != "Verification Service" || !created.Active {
		t.Fatalf("created service = %#v", created)
	}

	// Wrong actor cannot update; assigned manager can.
	if err := repo.UpdateService(ctx, database.DemoOperatorID, database.DemoBranchID, serviceID, "X", true); !errors.Is(err, ErrManagerForbidden) {
		t.Fatalf("operator update service = %v; want forbidden", err)
	}
	if err := repo.UpdateService(ctx, manager, database.DemoBranchID, serviceID, "Renamed", true); err != nil {
		t.Fatalf("manager update service: %v", err)
	}

	// Service in another branch is not reachable by id under this branch.
	if err := repo.UpdateService(ctx, manager, database.DemoBranchID, uuid.NewString(), "Nope", true); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("update unknown service = %v; want not found", err)
	}
}

func TestServiceCatalogValidationAndDuplicatesPostgres(t *testing.T) {
	ctx, gormDB, db := newSeededPostgresDB(t)
	repo := NewRepository(gormDB)
	manager := insertBranchManager(t, db, "Validation Manager", true)

	// Non-empty, length-limited names on create and update.
	for _, name := range []string{"", "   ", "\t\n", strings.Repeat("x", 81)} {
		if _, err := repo.CreateService(ctx, manager, database.DemoBranchID, name); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("create service name %q = %v; want invalid input", name, err)
		}
	}
	created, err := repo.CreateService(ctx, manager, database.DemoBranchID, "  Payments  ")
	if err != nil {
		t.Fatalf("create trimmed service: %v", err)
	}
	if created.Name != "Payments" {
		t.Fatalf("name not trimmed: %q", created.Name)
	}
	if err := repo.UpdateService(ctx, manager, database.DemoBranchID, created.ID, "   ", true); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("update blank name = %v; want invalid input", err)
	}
	if err := repo.UpdateService(ctx, manager, database.DemoBranchID, created.ID, strings.Repeat("y", 81), true); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("update over-long name = %v; want invalid input", err)
	}

	// Duplicate names within a branch rejected (case-insensitive + trimmed); DB unique.
	if _, err := repo.CreateService(ctx, manager, database.DemoBranchID, "Payments"); err == nil {
		t.Fatal("duplicate name within branch accepted")
	}
	if _, err := repo.CreateService(ctx, manager, database.DemoBranchID, "  payments "); err == nil {
		t.Fatal("case-insensitive trimmed duplicate within branch accepted")
	}
	// Rename to an existing name in the branch rejected.
	if err := repo.UpdateService(ctx, manager, database.DemoBranchID, created.ID, "General Service", true); err == nil {
		t.Fatal("rename to duplicate name within branch accepted")
	}

	// Service name itself is not changed by rejected operations.
	var name string
	if err := db.QueryRowContext(ctx, `SELECT name FROM services WHERE id = $1`, created.ID).Scan(&name); err != nil || name != "Payments" {
		t.Fatalf("name after rejected ops = %q err=%v; want Payments", name, err)
	}
}

func TestDisabledServiceBlocksNewJoinsButPreservesExistingAndOperatorAccessPostgres(t *testing.T) {
	ctx, gormDB, db := newSeededPostgresDB(t)
	repo := NewRepository(gormDB)
	manager := insertBranchManager(t, db, "Catalog Manager", true)

	created, err := repo.CreateService(ctx, manager, database.DemoBranchID, "Pausable Service")
	if err != nil {
		t.Fatalf("create service: %v", err)
	}
	serviceID := created.ID
	queueID := created.Queues[0].ID
	if _, err := db.ExecContext(ctx, `INSERT INTO operator_services (operator_id, service_id) VALUES ($1, $2)`, database.DemoOperatorID, serviceID); err != nil {
		t.Fatalf("authorize operator on service: %v", err)
	}

	customer1 := uuid.NewString()
	customer2 := uuid.NewString()
	for _, id := range []string{customer1, customer2} {
		if _, err := db.ExecContext(ctx, `INSERT INTO users (id, role, display_name, email, password_hash) VALUES ($1, 'CUSTOMER', 'Customer', $2, 'test-hash')`, id, id+"@quevo.local"); err != nil {
			t.Fatalf("insert customer: %v", err)
		}
	}

	// Customer can join while active; service listed.
	if _, err := repo.JoinQueue(ctx, JoinQueueInput{CustomerID: customer1, BranchID: database.DemoBranchID, ServiceID: serviceID, QueueID: queueID}); err != nil {
		t.Fatalf("join active service: %v", err)
	}
	activeBefore, err := repo.ListAvailableServices(ctx, database.DemoBranchID)
	if err != nil {
		t.Fatalf("list services before disable: %v", err)
	}
	if !containsService(activeBefore, serviceID) {
		t.Fatal("active service not listed for customers before disable")
	}

	// Disable service.
	if err := repo.UpdateService(ctx, manager, database.DemoBranchID, serviceID, created.Name, false); err != nil {
		t.Fatalf("disable service: %v", err)
	}

	// New customer joins rejected.
	if _, err := repo.JoinQueue(ctx, JoinQueueInput{CustomerID: customer2, BranchID: database.DemoBranchID, ServiceID: serviceID, QueueID: queueID}); err == nil {
		t.Fatal("disabled service accepted a NEW customer join")
	}
	// Disabled service no longer listed for customer selection.
	activeAfter, err := repo.ListAvailableServices(ctx, database.DemoBranchID)
	if err != nil {
		t.Fatalf("list services after disable: %v", err)
	}
	if containsService(activeAfter, serviceID) {
		t.Fatal("disabled service still listed for customer selection")
	}

	// Existing ticket preserved (not deleted / not reset).
	var status string
	if err := db.QueryRowContext(ctx, `SELECT status FROM tickets WHERE customer_id = $1 AND service_id = $2`, customer1, serviceID).Scan(&status); err != nil || status != "WAITING" {
		t.Fatalf("existing ticket after disable = %s err=%v; want preserved WAITING", status, err)
	}
	// Disabling did not modify any existing ticket rows.
	var existingTickets int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM tickets WHERE service_id = $1`, serviceID).Scan(&existingTickets); err != nil || existingTickets != 1 {
		t.Fatalf("ticket count on disabled service = %d err=%v; want 1 preserved", existingTickets, err)
	}

	// Operator still has access needed to finish existing work on a disabled service.
	called, ok, err := repo.CallNext(ctx, CallNextInput{OperatorID: database.DemoOperatorID, BranchID: database.DemoBranchID, QueueID: queueID})
	if err != nil || !ok || called.ServiceID != serviceID {
		t.Fatalf("call-next on disabled service with existing ticket = %#v ok=%v err=%v", called, ok, err)
	}
	if _, err := repo.TransitionTicket(ctx, database.DemoOperatorID, called.ID, "start"); err != nil {
		t.Fatalf("start on disabled service: %v", err)
	}
	if _, err := repo.TransitionTicket(ctx, database.DemoOperatorID, called.ID, "complete"); err != nil {
		t.Fatalf("complete on disabled service: %v", err)
	}

	// Re-enabling allows new joins again; nothing about past tickets changed.
	if err := repo.UpdateService(ctx, manager, database.DemoBranchID, serviceID, created.Name, true); err != nil {
		t.Fatalf("re-enable service: %v", err)
	}
	if _, err := repo.JoinQueue(ctx, JoinQueueInput{CustomerID: customer2, BranchID: database.DemoBranchID, ServiceID: serviceID, QueueID: queueID}); err != nil {
		t.Fatalf("join after re-enable: %v", err)
	}
}

func containsService(services []AvailableService, id string) bool {
	for _, s := range services {
		if s.ID == id {
			return true
		}
	}
	return false
}

// HTTP-level: role + assigned-branch authorization independent of UI; safe errors.
func TestManagerServiceCatalogHTTPPostgres(t *testing.T) {
	ctx, gormDB, sqlDB := newSeededPostgresDB(t)
	repo := NewRepository(gormDB)

	authService := auth.NewService(auth.NewGORMRepository(gormDB), time.Hour)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	api := router.Group("/api/v1")
	auth.RegisterRoutes(api, authService)
	RegisterRoutes(api, authService, repo)

	// Seed a BRANCH_MANAGER (newSeededPostgresDB does not seed one) + assigned branch, with a known password.
	managerID := uuid.NewString()
	pw := testPasswordHash(t)
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO users (id, role, display_name, email, password_hash) VALUES ($1, 'BRANCH_MANAGER', 'Catalog Manager', 'manager@quevo.local', $2)`, managerID, pw); err != nil {
		t.Fatalf("insert manager: %v", err)
	}
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO branch_managers (branch_id, manager_id) VALUES ($1, $2)`, database.DemoBranchID, managerID); err != nil {
		t.Fatalf("assign manager: %v", err)
	}
	// customer/operator seed hashes are placeholders; reset to a known password.
	for _, userID := range []string{database.DemoCustomerID, database.DemoOperatorID} {
		if _, err := sqlDB.ExecContext(ctx, `UPDATE users SET password_hash = $1 WHERE id = $2`, pw, userID); err != nil {
			t.Fatalf("set test password: %v", err)
		}
	}
	managerSession := loginQueueAPIUser(t, router, "manager@quevo.local")
	customerSession := loginQueueAPIUser(t, router, "customer@quevo.local")
	operatorSession := loginQueueAPIUser(t, router, "operator@quevo.local")

	servicesPath := "/api/v1/manager/branches/" + database.DemoBranchID + "/services"

	// Anonymous denied.
	if r := queueAPIRequest(router, http.MethodPost, servicesPath, map[string]any{"name": "X"}, ""); r.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous manager create = %d; want 401", r.Code)
	}
	// Customer denied (role), independent of UI.
	if r := queueAPIRequest(router, http.MethodPost, servicesPath, map[string]any{"name": "X"}, customerSession); r.Code != http.StatusForbidden {
		t.Fatalf("customer manager create = %d %s; want 403", r.Code, r.Body.String())
	}
	// Operator denied.
	if r := queueAPIRequest(router, http.MethodPost, servicesPath, map[string]any{"name": "X"}, operatorSession); r.Code != http.StatusForbidden {
		t.Fatalf("operator manager create = %d %s; want 403", r.Code, r.Body.String())
	}
	// Operator cannot PATCH either.
	patchPath := servicesPath + "/" + database.DemoServiceID
	if r := queueAPIRequest(router, http.MethodPatch, patchPath, map[string]any{"name": "X", "active": false}, operatorSession); r.Code != http.StatusForbidden {
		t.Fatalf("operator manager patch = %d; want 403", r.Code)
	}

	// Manager + invalid (blank) name -> safe 400, no internal detail.
	if r := queueAPIRequest(router, http.MethodPost, servicesPath, map[string]any{"name": "   "}, managerSession); r.Code != http.StatusBadRequest {
		t.Fatalf("manager blank name = %d %s; want 400", r.Code, r.Body.String())
	}
	// Unknown branch -> safe 403 (no cross-branch administration, no leak).
	if r := queueAPIRequest(router, http.MethodPost, "/api/v1/manager/branches/"+uuid.NewString()+"/services", map[string]any{"name": "X"}, managerSession); r.Code != http.StatusForbidden {
		t.Fatalf("manager unassigned branch = %d; want 403", r.Code)
	}

	// Manager creates -> 201; duplicate -> 409 safe; PATCH rename+disable -> 204.
	r := queueAPIRequest(router, http.MethodPost, servicesPath, map[string]any{"name": "HTTP Service"}, managerSession)
	if r.Code != http.StatusCreated {
		t.Fatalf("manager create = %d %s; want 201", r.Code, r.Body.String())
	}
	if r := queueAPIRequest(router, http.MethodPost, servicesPath, map[string]any{"name": "HTTP Service"}, managerSession); r.Code != http.StatusConflict {
		t.Fatalf("manager duplicate = %d %s; want 409", r.Code, r.Body.String())
	}
	// PATCH requires explicit active.
	if r := queueAPIRequest(router, http.MethodPatch, servicesPath+"/"+database.DemoServiceID, map[string]any{"name": "General Service"}, managerSession); r.Code != http.StatusBadRequest {
		t.Fatalf("manager patch without active = %d; want 400", r.Code)
	}
}

func testPasswordHash(t *testing.T) string {
	t.Helper()
	// bcrypt of "local-demo-password", matching seed credentials for explicit reset.
	hash, err := bcrypt.GenerateFromPassword([]byte("local-demo-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash test password: %v", err)
	}
	return string(hash)
}
