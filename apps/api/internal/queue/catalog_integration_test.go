//go:build integration

package queue

import (
	"encoding/json"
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
)

func TestBranchServiceCatalogAPIWithPostgres(t *testing.T) {
	ctx, gormDB, sqlDB := newSeededPostgresDB(t)
	repo := NewRepository(gormDB)
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("local-demo-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash test password: %v", err)
	}
	for _, userID := range []string{database.DemoCustomerID, database.DemoOperatorID} {
		if _, err := sqlDB.ExecContext(ctx, `UPDATE users SET password_hash = $1 WHERE id = $2`, passwordHash, userID); err != nil {
			t.Fatalf("set test account password: %v", err)
		}
	}

	managerID, unassignedManagerID, otherManagerID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	otherBranchID := uuid.NewString()
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO branches (id, name, timezone) VALUES ($1, 'Other Branch', 'UTC')`, otherBranchID); err != nil {
		t.Fatalf("insert other branch: %v", err)
	}
	for _, manager := range []struct {
		id, email, name string
	}{
		{managerID, "manager@quevo.local", "Demo Branch Manager"},
		{unassignedManagerID, "unassigned-manager@quevo.local", "Unassigned Manager"},
		{otherManagerID, "other-manager@quevo.local", "Other Branch Manager"},
	} {
		if _, err := sqlDB.ExecContext(ctx, `INSERT INTO users (id, role, display_name, email, password_hash)
			VALUES ($1, 'BRANCH_MANAGER', $2, $3, $4)`, manager.id, manager.name, manager.email, passwordHash); err != nil {
			t.Fatalf("insert manager %s: %v", manager.email, err)
		}
	}
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO branch_managers (branch_id, manager_id) VALUES
		($1, $2), ($3, $4)`, database.DemoBranchID, managerID, otherBranchID, otherManagerID); err != nil {
		t.Fatalf("assign managers: %v", err)
	}

	authService := auth.NewService(auth.NewGORMRepository(gormDB), time.Hour)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	api := router.Group("/api/v1")
	auth.RegisterRoutes(api, authService)
	RegisterRoutes(api, authService, repo)

	if response := queueAPIRequest(router, http.MethodGet, "/api/v1/manager/branches", nil, ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous manager branches status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
	customerSession := loginQueueAPIUser(t, router, database.DemoCustomerEmail)
	operatorSession := loginQueueAPIUser(t, router, database.DemoOperatorEmail)
	managerSession := loginQueueAPIUser(t, router, database.DemoManagerEmail)
	unassignedSession := loginQueueAPIUser(t, router, "unassigned-manager@quevo.local")
	otherManagerSession := loginQueueAPIUser(t, router, "other-manager@quevo.local")

	for _, test := range []struct {
		name    string
		session string
	}{
		{"customer", customerSession},
		{"operator", operatorSession},
	} {
		if response := queueAPIRequest(router, http.MethodGet, "/api/v1/manager/branches", nil, test.session); response.Code != http.StatusForbidden {
			t.Fatalf("%s manager branches status = %d, want %d: %s", test.name, response.Code, http.StatusForbidden, response.Body.String())
		}
	}
	unassignedBranches := queueAPIRequest(router, http.MethodGet, "/api/v1/manager/branches", nil, unassignedSession)
	if unassignedBranches.Code != http.StatusOK {
		t.Fatalf("unassigned manager branch list = %d: %s", unassignedBranches.Code, unassignedBranches.Body.String())
	}
	var unassignedList ManagedBranchesResponse
	if err := json.Unmarshal(unassignedBranches.Body.Bytes(), &unassignedList); err != nil {
		t.Fatalf("decode unassigned branches: %v", err)
	}
	if len(unassignedList.Items) != 0 {
		t.Fatalf("unassigned manager branches = %#v; want none", unassignedList.Items)
	}
	for _, test := range []struct {
		name    string
		session string
	}{
		{"unassigned manager", unassignedSession},
		{"other-branch manager", otherManagerSession},
	} {
		response := queueAPIRequest(router, http.MethodGet, "/api/v1/manager/branches/"+database.DemoBranchID+"/services", nil, test.session)
		if response.Code != http.StatusForbidden {
			t.Fatalf("%s branch services status = %d, want %d: %s", test.name, response.Code, http.StatusForbidden, response.Body.String())
		}
		var body QueueErrorResponse
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode %s denial: %v", test.name, err)
		}
		if body.Code != "forbidden" || strings.Contains(strings.ToLower(body.Message), "branch_managers") {
			t.Fatalf("%s denial = %#v; want a safe forbidden response", test.name, body)
		}
	}

	managerBranches := queueAPIRequest(router, http.MethodGet, "/api/v1/manager/branches", nil, managerSession)
	if managerBranches.Code != http.StatusOK {
		t.Fatalf("manager branches status = %d: %s", managerBranches.Code, managerBranches.Body.String())
	}
	var branchList ManagedBranchesResponse
	if err := json.Unmarshal(managerBranches.Body.Bytes(), &branchList); err != nil {
		t.Fatalf("decode manager branches: %v", err)
	}
	if len(branchList.Items) != 1 || branchList.Items[0].ID != database.DemoBranchID {
		t.Fatalf("manager branches = %#v; want only the assigned demo branch", branchList.Items)
	}

	servicesPath := "/api/v1/manager/branches/" + database.DemoBranchID + "/services"
	initialServices := queueAPIRequest(router, http.MethodGet, servicesPath, nil, managerSession)
	if initialServices.Code != http.StatusOK {
		t.Fatalf("manager service list status = %d: %s", initialServices.Code, initialServices.Body.String())
	}
	var initialList ManagedServicesResponse
	if err := json.Unmarshal(initialServices.Body.Bytes(), &initialList); err != nil {
		t.Fatalf("decode manager services: %v", err)
	}
	if len(initialList.Items) != 1 || initialList.Items[0].ID != database.DemoServiceID || !initialList.Items[0].Active {
		t.Fatalf("initial manager services = %#v; want only the seeded active service", initialList.Items)
	}

	for _, test := range []struct {
		name string
		body map[string]string
	}{
		{"empty name", map[string]string{"name": ""}},
		{"whitespace name", map[string]string{"name": "   "}},
		{"overlong name", map[string]string{"name": strings.Repeat("a", 81)}},
	} {
		response := queueAPIRequest(router, http.MethodPost, servicesPath, test.body, managerSession)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want %d: %s", test.name, response.Code, http.StatusBadRequest, response.Body.String())
		}
	}

	createResponse := queueAPIRequest(router, http.MethodPost, servicesPath, map[string]string{"name": "  Account Opening  "}, managerSession)
	if createResponse.Code != http.StatusCreated {
		t.Fatalf("create service status = %d: %s", createResponse.Code, createResponse.Body.String())
	}
	var created ManagedService
	if err := json.Unmarshal(createResponse.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created service: %v", err)
	}
	if created.Name != "Account Opening" || !created.Active || created.ID == "" {
		t.Fatalf("created service = %#v; want trimmed active service", created)
	}
	if response := queueAPIRequest(router, http.MethodPost, servicesPath, map[string]string{"name": " account opening "}, managerSession); response.Code != http.StatusConflict {
		t.Fatalf("duplicate service status = %d, want %d: %s", response.Code, http.StatusConflict, response.Body.String())
	}
	if response := queueAPIRequest(router, http.MethodPost, servicesPath, map[string]string{"name": "General Service"}, managerSession); response.Code != http.StatusConflict {
		t.Fatalf("existing seeded service duplicate status = %d, want %d", response.Code, http.StatusConflict)
	}

	servicePath := servicesPath + "/" + created.ID
	if response := queueAPIRequest(router, http.MethodPatch, servicePath, map[string]string{"name": "Account Opening 2"}, managerSession); response.Code != http.StatusBadRequest {
		t.Fatalf("update without active status = %d, want %d", response.Code, http.StatusBadRequest)
	}
	if response := queueAPIRequest(router, http.MethodPatch, servicePath, map[string]any{"name": "Account Opening", "active": nil}, managerSession); response.Code != http.StatusBadRequest {
		t.Fatalf("update with null active status = %d, want %d", response.Code, http.StatusBadRequest)
	}
	if response := queueAPIRequest(router, http.MethodPatch, servicePath, map[string]any{"name": nil, "active": true}, managerSession); response.Code != http.StatusBadRequest {
		t.Fatalf("update with null name status = %d, want %d", response.Code, http.StatusBadRequest)
	}
	if response := queueAPIRequest(router, http.MethodPatch, servicePath, map[string]any{"name": "General Service", "active": true}, managerSession); response.Code != http.StatusConflict {
		t.Fatalf("rename to duplicate status = %d, want %d", response.Code, http.StatusConflict)
	}
	if response := queueAPIRequest(router, http.MethodPatch, servicePath, map[string]any{"name": "  ", "active": true}, managerSession); response.Code != http.StatusBadRequest {
		t.Fatalf("rename to whitespace status = %d, want %d", response.Code, http.StatusBadRequest)
	}
	if response := queueAPIRequest(router, http.MethodPatch, servicesPath+"/"+uuid.NewString(), map[string]any{"name": "Missing", "active": true}, managerSession); response.Code != http.StatusNotFound {
		t.Fatalf("unknown service update status = %d, want %d", response.Code, http.StatusNotFound)
	}

	otherServiceResponse := queueAPIRequest(router, http.MethodPost, "/api/v1/manager/branches/"+otherBranchID+"/services",
		map[string]string{"name": "Other Branch Service"}, otherManagerSession)
	if otherServiceResponse.Code != http.StatusCreated {
		t.Fatalf("other manager create status = %d: %s", otherServiceResponse.Code, otherServiceResponse.Body.String())
	}
	var otherService ManagedService
	if err := json.Unmarshal(otherServiceResponse.Body.Bytes(), &otherService); err != nil {
		t.Fatalf("decode other branch service: %v", err)
	}
	if response := queueAPIRequest(router, http.MethodPatch, servicesPath+"/"+otherService.ID,
		map[string]any{"name": "Other Branch Service", "active": false}, managerSession); response.Code != http.StatusNotFound {
		t.Fatalf("cross-branch update status = %d, want %d", response.Code, http.StatusNotFound)
	}

	customerServices := queueAPIRequest(router, http.MethodGet, "/api/v1/services", nil, customerSession)
	if customerServices.Code != http.StatusOK {
		t.Fatalf("customer service list status = %d: %s", customerServices.Code, customerServices.Body.String())
	}
	var available ServicesResponse
	if err := json.Unmarshal(customerServices.Body.Bytes(), &available); err != nil {
		t.Fatalf("decode available services: %v", err)
	}
	if !hasService(available.Items, database.DemoServiceID) || !hasService(available.Items, created.ID) {
		t.Fatalf("available services = %#v; want both active services", available.Items)
	}

	joinResponse := queueAPIRequest(router, http.MethodPost,
		"/api/v1/branches/"+database.DemoBranchID+"/services/"+created.ID+"/tickets", nil, customerSession)
	if joinResponse.Code != http.StatusCreated {
		t.Fatalf("join new service status = %d: %s", joinResponse.Code, joinResponse.Body.String())
	}
	var joined TicketResponse
	if err := json.Unmarshal(joinResponse.Body.Bytes(), &joined); err != nil {
		t.Fatalf("decode joined ticket: %v", err)
	}
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO operator_services (operator_id, service_id) VALUES ($1, $2)`,
		database.DemoOperatorID, created.ID); err != nil {
		t.Fatalf("authorize operator for new service: %v", err)
	}

	disableResponse := queueAPIRequest(router, http.MethodPatch, servicePath,
		map[string]any{"name": "Account Opening", "active": false}, managerSession)
	if disableResponse.Code != http.StatusNoContent {
		t.Fatalf("disable service status = %d: %s", disableResponse.Code, disableResponse.Body.String())
	}

	customerServices = queueAPIRequest(router, http.MethodGet, "/api/v1/services", nil, customerSession)
	if err := json.Unmarshal(customerServices.Body.Bytes(), &available); err != nil {
		t.Fatalf("decode available services after disable: %v", err)
	}
	if hasService(available.Items, created.ID) {
		t.Fatalf("available services = %#v; disabled service must be hidden", available.Items)
	}

	secondCustomerID := uuid.NewString()
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO users (id, role, display_name, email, password_hash)
		VALUES ($1, 'CUSTOMER', 'Second Customer', $2, $3)`, secondCustomerID, secondCustomerID+"@quevo.local", passwordHash); err != nil {
		t.Fatalf("insert second customer: %v", err)
	}
	if _, err := repo.JoinQueue(ctx, JoinQueueInput{CustomerID: secondCustomerID, BranchID: database.DemoBranchID, ServiceID: created.ID}); !errors.Is(err, ErrServiceUnavailable) {
		t.Fatalf("join disabled service error = %v; want ErrServiceUnavailable", err)
	}
	preserved, err := repo.FindCustomerTicket(ctx, database.DemoCustomerID, joined.ID)
	if err != nil || preserved.Status != "WAITING" {
		t.Fatalf("existing ticket after disable = %#v, err %v; want WAITING", preserved, err)
	}
	var ticketCount int
	if err := sqlDB.QueryRowContext(ctx, `SELECT count(*) FROM tickets WHERE service_id = $1`, created.ID).Scan(&ticketCount); err != nil || ticketCount != 1 {
		t.Fatalf("tickets after disable = %d, err %v; want the existing ticket only", ticketCount, err)
	}

	operatorQueues := queueAPIRequest(router, http.MethodGet, "/api/v1/operator/queues", nil, operatorSession)
	if operatorQueues.Code != http.StatusOK {
		t.Fatalf("operator queues status = %d: %s", operatorQueues.Code, operatorQueues.Body.String())
	}
	var queueList OperatorQueuesResponse
	if err := json.Unmarshal(operatorQueues.Body.Bytes(), &queueList); err != nil {
		t.Fatalf("decode operator queues: %v", err)
	}
	if !hasOperatorQueue(queueList.Items, created.ID) {
		t.Fatalf("operator queues = %#v; disabled service with unfinished work must remain accessible", queueList.Items)
	}

	callNextResponse := queueAPIRequest(router, http.MethodPost,
		"/api/v1/operator/branches/"+database.DemoBranchID+"/services/"+created.ID+"/tickets/call-next", nil, operatorSession)
	if callNextResponse.Code != http.StatusOK {
		t.Fatalf("call next on disabled service status = %d: %s", callNextResponse.Code, callNextResponse.Body.String())
	}
	var called OperatorTicketResponse
	if err := json.Unmarshal(callNextResponse.Body.Bytes(), &called); err != nil {
		t.Fatalf("decode called ticket: %v", err)
	}
	if called.ID != joined.ID || called.Status != "PENDING" {
		t.Fatalf("called ticket = %#v; want joined ticket in PENDING", called)
	}
	for _, action := range []string{"start", "complete"} {
		response := queueAPIRequest(router, http.MethodPost, "/api/v1/operator/tickets/"+joined.ID+"/"+action, nil, operatorSession)
		if response.Code != http.StatusOK {
			t.Fatalf("%s disabled-service ticket status = %d: %s", action, response.Code, response.Body.String())
		}
	}

	operatorQueues = queueAPIRequest(router, http.MethodGet, "/api/v1/operator/queues", nil, operatorSession)
	if err := json.Unmarshal(operatorQueues.Body.Bytes(), &queueList); err != nil {
		t.Fatalf("decode operator queues after completion: %v", err)
	}
	if hasOperatorQueue(queueList.Items, created.ID) {
		t.Fatalf("operator queues = %#v; inactive service without unfinished work must be hidden", queueList.Items)
	}

	enableResponse := queueAPIRequest(router, http.MethodPatch, servicePath,
		map[string]any{"name": "Account Opening", "active": true}, managerSession)
	if enableResponse.Code != http.StatusNoContent {
		t.Fatalf("enable service status = %d: %s", enableResponse.Code, enableResponse.Body.String())
	}
	rejoined, err := repo.JoinQueue(ctx, JoinQueueInput{CustomerID: secondCustomerID, BranchID: database.DemoBranchID, ServiceID: created.ID})
	if err != nil || rejoined.Status != "WAITING" {
		t.Fatalf("join re-enabled service = %#v, err %v; want a new WAITING ticket", rejoined, err)
	}
}

func hasService(services []ServiceResponse, serviceID string) bool {
	for _, service := range services {
		if service.ID == serviceID {
			return true
		}
	}
	return false
}

func hasOperatorQueue(queues []OperatorQueueResponse, serviceID string) bool {
	for _, q := range queues {
		if q.ServiceID == serviceID {
			return true
		}
	}
	return false
}
