//go:build integration

package queue

import (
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

// Per-queue operator authorization, isolation, and manager assignment APIs on PostgreSQL.
func TestPerQueueOperatorAssignmentPostgres(t *testing.T) {
	ctx, gormDB, sqlDB := newSeededPostgresDB(t)
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("local-demo-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash test password: %v", err)
	}
	for _, userID := range []string{database.DemoCustomerID, database.DemoOperatorID} {
		if _, err := sqlDB.ExecContext(ctx, `UPDATE users SET password_hash = $1 WHERE id = $2`, passwordHash, userID); err != nil {
			t.Fatalf("set test account password: %v", err)
		}
	}
	// The shared test helper does not seed a manager account.
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO users (id, role, display_name, email, password_hash)
		VALUES ($1, 'BRANCH_MANAGER', 'Demo Branch Manager', 'manager@quevo.local', $2)`, database.DemoManagerID, passwordHash); err != nil {
		t.Fatalf("seed manager: %v", err)
	}
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO branch_managers (branch_id, manager_id) VALUES ($1, $2)`, database.DemoBranchID, database.DemoManagerID); err != nil {
		t.Fatalf("assign manager: %v", err)
	}
	authService := auth.NewService(auth.NewGORMRepository(gormDB), time.Hour)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	api := router.Group("/api/v1")
	auth.RegisterRoutes(api, authService)
	RegisterRoutes(api, authService, NewRepository(gormDB))

	customer := loginQueueAPIUser(t, router, "customer@quevo.local")
	operator := loginQueueAPIUser(t, router, "operator@quevo.local")
	manager := loginQueueAPIUser(t, router, "manager@quevo.local")
	branchID := database.DemoBranchID

	// Manager creates a second queue and a customer joins it explicitly.
	create := queueAPIRequest(router, http.MethodPost,
		"/api/v1/manager/branches/"+branchID+"/services/"+database.DemoServiceID+"/queues",
		map[string]string{"name": "Priority queue"}, manager)
	if create.Code != http.StatusCreated {
		t.Fatalf("create queue = %d: %s", create.Code, create.Body.String())
	}
	queuesResponse := queueAPIRequest(router, http.MethodGet, "/api/v1/manager/branches/"+branchID+"/queues", nil, manager)
	var queues ManagerQueuesResponse
	if queuesResponse.Code != http.StatusOK || json.Unmarshal(queuesResponse.Body.Bytes(), &queues) != nil {
		t.Fatalf("list queues = %d %s", queuesResponse.Code, queuesResponse.Body.String())
	}
	var priorityID string
	for _, q := range queues.Items {
		if q.Name == "Priority queue" {
			priorityID = q.ID
		}
	}
	if priorityID == "" {
		t.Fatalf("created queue missing from listing: %s", queuesResponse.Body.String())
	}

	// Customer service discovery exposes every active queue, so the browser can
	// submit a queueId instead of always joining the compatible main queue.
	servicesResponse := queueAPIRequest(router, http.MethodGet, "/api/v1/services", nil, customer)
	var available ServicesResponse
	if servicesResponse.Code != http.StatusOK || json.Unmarshal(servicesResponse.Body.Bytes(), &available) != nil {
		t.Fatalf("customer service discovery = %d %s", servicesResponse.Code, servicesResponse.Body.String())
	}
	var discoveredMain, discoveredPriority bool
	for _, service := range available.Items {
		if service.ID != database.DemoServiceID {
			continue
		}
		for _, queue := range service.Queues {
			discoveredMain = discoveredMain || queue.ID == database.DemoServiceID
			discoveredPriority = discoveredPriority || queue.ID == priorityID
		}
	}
	if !discoveredMain || !discoveredPriority {
		t.Fatalf("service queues = %+v; want the main and priority queues", available.Items)
	}

	// Customer without any grant cannot see the queue list yet; joining the
	// specific queue works while it is active.
	join := queueAPIRequest(router, http.MethodPost,
		"/api/v1/branches/"+branchID+"/services/"+database.DemoServiceID+"/tickets",
		map[string]string{"queueId": priorityID}, customer)
	if join.Code != http.StatusCreated {
		t.Fatalf("join queue = %d: %s", join.Code, join.Body.String())
	}
	var ticket TicketResponse
	if err := json.Unmarshal(join.Body.Bytes(), &ticket); err != nil {
		t.Fatalf("decode ticket: %v", err)
	}
	if ticket.QueueID != priorityID || ticket.QueueName != "Priority queue" {
		t.Fatalf("ticket queue fields = %q/%q; want %q/Priority queue", ticket.QueueID, ticket.QueueName, priorityID)
	}
	if ticket.TicketNumber != "1" {
		t.Fatalf("ticket number = %q; want per-queue 1", ticket.TicketNumber)
	}

	// Operator has no grant on the new queue yet.
	operatorPath := "/api/v1/operator/branches/" + branchID + "/queues/" + priorityID
	if resp := queueAPIRequest(router, http.MethodGet, operatorPath+"/tickets", nil, operator); resp.Code != http.StatusForbidden {
		t.Fatalf("unassigned operator read = %d; want 403", resp.Code)
	}
	if resp := queueAPIRequest(router, http.MethodPost, operatorPath+"/call-next", nil, operator); resp.Code != http.StatusForbidden {
		t.Fatalf("unassigned operator call-next = %d; want 403", resp.Code)
	}

	// Manager grants the operator directly on the queue.
	operators := queueAPIRequest(router, http.MethodGet, "/api/v1/manager/branches/"+branchID+"/operators", nil, manager)
	if operators.Code != http.StatusOK {
		t.Fatalf("list assignable operators = %d: %s", operators.Code, operators.Body.String())
	}
	assign := queueAPIRequest(router, http.MethodPut, operatorPathForManager(branchID, priorityID)+"/assignments",
		map[string][]string{"operatorIds": {database.DemoOperatorID}}, manager)
	if assign.Code != http.StatusNoContent {
		t.Fatalf("assign operator = %d: %s", assign.Code, assign.Body.String())
	}

	// Now the per-queue reads and call-next succeed and expose queue identity.
	detail := queueAPIRequest(router, http.MethodGet, operatorPath+"/tickets", nil, operator)
	if detail.Code != http.StatusOK {
		t.Fatalf("assigned operator read = %d: %s", detail.Code, detail.Body.String())
	}
	var detailBody OperatorQueueDetailResponse
	if err := json.Unmarshal(detail.Body.Bytes(), &detailBody); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if detailBody.Queue.QueueID != priorityID || len(detailBody.Waiting) != 1 {
		t.Fatalf("detail = %+v; want one waiting on %s", detailBody, priorityID)
	}
	called := queueAPIRequest(router, http.MethodPost, operatorPath+"/call-next", nil, operator)
	if called.Code != http.StatusOK {
		t.Fatalf("call-next = %d: %s", called.Code, called.Body.String())
	}
	var calledTicket OperatorTicketResponse
	if err := json.Unmarshal(called.Body.Bytes(), &calledTicket); err != nil {
		t.Fatalf("decode called ticket: %v", err)
	}
	if calledTicket.QueueID != priorityID || calledTicket.QueueName != "Priority queue" {
		t.Fatalf("called queue fields = %q/%q", calledTicket.QueueID, calledTicket.QueueName)
	}

	// Operator's per-queue listing contains only assigned queues.
	list := queueAPIRequest(router, http.MethodGet, "/api/v1/operator/queues", nil, operator)
	var listBody OperatorQueuesResponse
	if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &listBody) != nil {
		t.Fatalf("operator queues = %d %s", list.Code, list.Body.String())
	}
	var sawPriority bool
	for _, q := range listBody.Items {
		if q.HasCurrentTicket != (q.QueueID == priorityID) {
			t.Fatalf("queue %s hasCurrentTicket = %t; want only priority queue marked", q.QueueID, q.HasCurrentTicket)
		}
		if q.QueueID == priorityID {
			sawPriority = true
		}
	}
	if !sawPriority {
		t.Fatalf("assigned queue missing from operator listing: %s", list.Body.String())
	}
	// Only assigned queues are listed: main queue (operator-service) + priority.
	if len(listBody.Items) != 2 {
		t.Fatalf("operator listing = %s; want exactly the two assigned queues", list.Body.String())
	}

	// The claimed ticket can be completed after grants are revoked.
	revoke := queueAPIRequest(router, http.MethodPut, operatorPathForManager(branchID, priorityID)+"/assignments",
		map[string][]string{"operatorIds": {}}, manager)
	if revoke.Code != http.StatusNoContent {
		t.Fatalf("revoke = %d: %s", revoke.Code, revoke.Body.String())
	}

	// The revoked queue stays discoverable only because this operator still owns
	// a ticket there. The listing and detail must not reopen queue-wide work.
	listAfterRevoke := queueAPIRequest(router, http.MethodGet, "/api/v1/operator/queues", nil, operator)
	var revokedList OperatorQueuesResponse
	if listAfterRevoke.Code != http.StatusOK || json.Unmarshal(listAfterRevoke.Body.Bytes(), &revokedList) != nil {
		t.Fatalf("operator queues after revoke = %d %s", listAfterRevoke.Code, listAfterRevoke.Body.String())
	}
	var revokedQueue *OperatorQueueResponse
	for i := range revokedList.Items {
		if revokedList.Items[i].QueueID == priorityID {
			revokedQueue = &revokedList.Items[i]
		}
	}
	if revokedQueue == nil || !revokedQueue.AssignedOnly || !revokedQueue.HasCurrentTicket {
		t.Fatalf("revoked queue listing = %s; want an assigned-only current ticket entry for %s", listAfterRevoke.Body.String(), priorityID)
	}
	detailAfterRevoke := queueAPIRequest(router, http.MethodGet, operatorPath+"/tickets", nil, operator)
	var revokedDetail OperatorQueueDetailResponse
	if detailAfterRevoke.Code != http.StatusOK || json.Unmarshal(detailAfterRevoke.Body.Bytes(), &revokedDetail) != nil {
		t.Fatalf("queue detail after revoke = %d %s", detailAfterRevoke.Code, detailAfterRevoke.Body.String())
	}
	if !revokedDetail.Queue.AssignedOnly || len(revokedDetail.Waiting) != 0 ||
		revokedDetail.Current == nil || revokedDetail.Current.ID != calledTicket.ID {
		t.Fatalf("revoked detail = %+v; want only the assigned ticket", revokedDetail)
	}
	if resp := queueAPIRequest(router, http.MethodPost, operatorPath+"/call-next", nil, operator); resp.Code != http.StatusForbidden {
		t.Fatalf("call-next after revoke = %d; want 403", resp.Code)
	}

	// Start needs no queue grant: assignment is the authorization boundary.
	if resp := queueAPIRequest(router, http.MethodPost, "/api/v1/operator/tickets/"+calledTicket.ID+"/start", nil, operator); resp.Code != http.StatusOK {
		t.Fatalf("start after revoke = %d: %s", resp.Code, resp.Body.String())
	}
	if resp := queueAPIRequest(router, http.MethodPost, "/api/v1/operator/tickets/"+calledTicket.ID+"/complete", nil, operator); resp.Code != http.StatusOK {
		t.Fatalf("complete after revoke = %d: %s", resp.Code, resp.Body.String())
	}

	// Disabling a queue blocks new joins without losing existing tickets.
	disable := queueAPIRequest(router, http.MethodPatch, "/api/v1/manager/branches/"+branchID+"/queues/"+priorityID,
		map[string]any{"name": "Priority queue", "active": false}, manager)
	if disable.Code != http.StatusNoContent {
		t.Fatalf("disable queue = %d: %s", disable.Code, disable.Body.String())
	}
	otherCustomer := uuid.NewString()
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO users (id, role, display_name, email, password_hash)
		VALUES ($1, 'CUSTOMER', 'Second Customer', $2, $3)`, otherCustomer, otherCustomer+"@quevo.local", passwordHash); err != nil {
		t.Fatalf("insert second customer: %v", err)
	}
	repo := NewRepository(gormDB)
	if _, err := repo.JoinQueue(ctx, JoinQueueInput{CustomerID: otherCustomer, BranchID: branchID, ServiceID: database.DemoServiceID, QueueID: priorityID}); err != ErrServiceUnavailable {
		t.Fatalf("join disabled queue err = %v; want ErrServiceUnavailable", err)
	}

	// A service with every queue deactivated must not be advertised as joinable.
	disableMain := queueAPIRequest(router, http.MethodPatch, "/api/v1/manager/branches/"+branchID+"/queues/"+database.DemoServiceID,
		map[string]any{"name": "Main queue", "active": false}, manager)
	if disableMain.Code != http.StatusNoContent {
		t.Fatalf("disable main queue = %d: %s", disableMain.Code, disableMain.Body.String())
	}
	unavailableServices := queueAPIRequest(router, http.MethodGet, "/api/v1/services", nil, customer)
	var unavailable ServicesResponse
	if unavailableServices.Code != http.StatusOK || json.Unmarshal(unavailableServices.Body.Bytes(), &unavailable) != nil {
		t.Fatalf("customer service discovery with no active queues = %d %s", unavailableServices.Code, unavailableServices.Body.String())
	}
	for _, service := range unavailable.Items {
		if service.ID == database.DemoServiceID {
			t.Fatalf("service with no active queues is still joinable: %s", unavailableServices.Body.String())
		}
	}
}

func operatorPathForManager(branchID, queueID string) string {
	return "/api/v1/manager/branches/" + branchID + "/queues/" + queueID
}
