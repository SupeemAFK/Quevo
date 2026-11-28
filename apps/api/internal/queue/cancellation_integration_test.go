//go:build integration

package queue

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"example.com/quevo/apps/api/internal/apidocs"
	"example.com/quevo/apps/api/internal/auth"
	"example.com/quevo/apps/api/internal/platform/database"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

func TestCustomerCancellationAPIWithPostgres(t *testing.T) {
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
	if _, err := sqlDB.ExecContext(ctx, `UPDATE branches SET timezone = 'Asia/Bangkok' WHERE id = $1`, database.DemoBranchID); err != nil {
		t.Fatalf("set demo branch timezone: %v", err)
	}
	otherCustomerID := uuid.NewString()
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO users (id, role, display_name, email, password_hash)
		VALUES ($1, 'CUSTOMER', 'Other Customer', 'cancellation-other@quevo.local', $2)`, otherCustomerID, passwordHash); err != nil {
		t.Fatalf("seed second customer: %v", err)
	}

	authService := auth.NewService(auth.NewGORMRepository(gormDB), time.Hour)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	api := router.Group("/api/v1")
	auth.RegisterRoutes(api, authService)
	RegisterRoutes(api, authService, NewRepository(gormDB))
	contractDoc, err := openapi3.NewLoader().LoadFromData(apidocs.Spec)
	if err != nil {
		t.Fatalf("load OpenAPI contract: %v", err)
	}
	if err := contractDoc.Validate(ctx); err != nil {
		t.Fatalf("validate OpenAPI contract: %v", err)
	}
	contractRouter, err := gorillamux.NewRouter(contractDoc)
	if err != nil {
		t.Fatalf("create OpenAPI router: %v", err)
	}
	assertContractResponse := func(method, path string, response *httptest.ResponseRecorder) {
		t.Helper()
		contractRequest := httptest.NewRequest(method, "http://api.test"+path, nil)
		route, pathParams, err := contractRouter.FindRoute(contractRequest)
		if err != nil {
			t.Fatalf("match OpenAPI route for %s %s: %v", method, path, err)
		}
		requestInput := &openapi3filter.RequestValidationInput{
			Request:    contractRequest,
			PathParams: pathParams,
			Route:      route,
			Options:    &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc},
		}
		if err := openapi3filter.ValidateRequest(ctx, requestInput); err != nil {
			t.Fatalf("validate %s %s request: %v", method, path, err)
		}
		responseInput := &openapi3filter.ResponseValidationInput{
			RequestValidationInput: requestInput,
			Status:                 response.Code,
			Header:                 response.Header(),
		}
		responseInput.SetBodyBytes(response.Body.Bytes())
		if err := openapi3filter.ValidateResponse(ctx, responseInput); err != nil {
			t.Fatalf("validate %s %s response: %v", method, path, err)
		}
	}

	customerSession := loginQueueAPIUser(t, router, "customer@quevo.local")
	otherSession := loginQueueAPIUser(t, router, "cancellation-other@quevo.local")
	operatorSession := loginQueueAPIUser(t, router, "operator@quevo.local")
	joinPath := "/api/v1/branches/" + database.DemoBranchID + "/services/" + database.DemoServiceID + "/tickets"

	joinTicket := func() TicketResponse {
		t.Helper()
		response := queueAPIRequest(router, http.MethodPost, joinPath, nil, customerSession)
		if response.Code != http.StatusCreated {
			t.Fatalf("join status = %d, want %d: %s", response.Code, http.StatusCreated, response.Body.String())
		}
		assertContractResponse(http.MethodPost, joinPath, response)
		var ticket TicketResponse
		if err := json.Unmarshal(response.Body.Bytes(), &ticket); err != nil {
			t.Fatalf("decode joined ticket: %v", err)
		}
		return ticket
	}
	cancelTicket := func(token, ticketID string) *httptest.ResponseRecorder {
		t.Helper()
		path := "/api/v1/tickets/" + ticketID + "/cancel"
		response := queueAPIRequest(router, http.MethodPost, path, nil, token)
		assertContractResponse(http.MethodPost, path, response)
		return response
	}
	operatorAction := func(ticketID, action string) {
		t.Helper()
		path := "/api/v1/operator/tickets/" + ticketID + "/" + action
		if action == "call" {
			path = "/api/v1/operator/branches/" + database.DemoBranchID + "/services/" + database.DemoServiceID + "/tickets/call-next"
		}
		response := queueAPIRequest(router, http.MethodPost, path, nil, operatorSession)
		if response.Code != http.StatusOK {
			t.Fatalf("operator %s status = %d: %s", action, response.Code, response.Body.String())
		}
	}
	assertPersistedState := func(ticketID, wantStatus string, wantCancelledAt bool) {
		t.Helper()
		var status string
		var cancelledAt sql.NullTime
		if err := sqlDB.QueryRowContext(ctx, `SELECT status, cancelled_at FROM tickets WHERE id = $1`, ticketID).
			Scan(&status, &cancelledAt); err != nil {
			t.Fatalf("read persisted ticket %s: %v", ticketID, err)
		}
		if status != wantStatus || cancelledAt.Valid != wantCancelledAt {
			t.Fatalf("persisted ticket = %s, cancelled_at=%v; want %s, cancelled_at present=%v",
				status, cancelledAt, wantStatus, wantCancelledAt)
		}
	}

	first := joinTicket()
	cancelled := cancelTicket(customerSession, first.ID)
	if cancelled.Code != http.StatusOK {
		t.Fatalf("cancel status = %d: %s", cancelled.Code, cancelled.Body.String())
	}
	var cancelledTicket TicketResponse
	if err := json.Unmarshal(cancelled.Body.Bytes(), &cancelledTicket); err != nil {
		t.Fatalf("decode cancelled ticket: %v", err)
	}
	if cancelledTicket.ID != first.ID || cancelledTicket.Status != "CANCELLED" {
		t.Fatalf("cancelled ticket = %#v; want the same ticket in CANCELLED", cancelledTicket)
	}
	assertPersistedState(first.ID, "CANCELLED", true)

	readBack := queueAPIRequest(router, http.MethodGet, "/api/v1/tickets/"+first.ID, nil, customerSession)
	if readBack.Code != http.StatusOK || !strings.Contains(readBack.Body.String(), `"status":"CANCELLED"`) {
		t.Fatalf("cancelled ticket reread = %d %s; want persisted CANCELLED", readBack.Code, readBack.Body.String())
	}
	assertContractResponse(http.MethodGet, "/api/v1/tickets/"+first.ID, readBack)

	if duplicate := cancelTicket(customerSession, first.ID); duplicate.Code != http.StatusConflict {
		t.Fatalf("second cancel status = %d, want %d: %s", duplicate.Code, http.StatusConflict, duplicate.Body.String())
	}

	second := joinTicket()
	if second.TicketNumber != "2" || second.ID == first.ID {
		t.Fatalf("rejoined ticket = %#v; want next number 2 and a new ticket ID", second)
	}
	if duplicate := queueAPIRequest(router, http.MethodPost, joinPath, nil, customerSession); duplicate.Code != http.StatusConflict {
		t.Fatalf("duplicate rejoin status = %d, want %d: %s", duplicate.Code, http.StatusConflict, duplicate.Body.String())
	}

	if stolen := cancelTicket(otherSession, second.ID); stolen.Code != http.StatusNotFound || strings.Contains(stolen.Body.String(), second.ID) {
		t.Fatalf("other customer cancel = %d %s; want safe 404 without ticket data", stolen.Code, stolen.Body.String())
	}
	assertPersistedState(second.ID, "WAITING", false)

	operatorAction(second.ID, "call")
	assertPersistedState(second.ID, "PENDING", false)
	invalidTransitions := []struct {
		name         string
		currentState string
		action       string
	}{
		{name: "called", currentState: "PENDING"},
		{name: "operating", currentState: "PENDING", action: "start"},
		{name: "completed", currentState: "OPERATING", action: "complete"},
	}
	for _, step := range invalidTransitions {
		rejected := cancelTicket(customerSession, second.ID)
		if rejected.Code != http.StatusConflict || !strings.Contains(rejected.Body.String(), `"code":"invalid_transition"`) {
			t.Fatalf("%s ticket cancel = %d %s; want invalid-transition conflict", step.name, rejected.Code, rejected.Body.String())
		}
		assertPersistedState(second.ID, step.currentState, false)
		if step.action != "" {
			operatorAction(second.ID, step.action)
		}
	}
	assertPersistedState(second.ID, "COMPLETED", false)
	if completedCancel := cancelTicket(customerSession, second.ID); completedCancel.Code != http.StatusConflict {
		t.Fatalf("completed ticket cancel = %d %s; want invalid-transition conflict", completedCancel.Code, completedCancel.Body.String())
	}

	skipped := joinTicket()
	operatorAction(skipped.ID, "call")
	operatorAction(skipped.ID, "skip")
	skippedCancel := cancelTicket(customerSession, skipped.ID)
	if skippedCancel.Code != http.StatusConflict {
		t.Fatalf("skipped ticket cancel = %d %s; want invalid-transition conflict", skippedCancel.Code, skippedCancel.Body.String())
	}
	assertPersistedState(skipped.ID, "SKIPPED", false)

	rejoined := joinTicket()
	if rejoined.TicketNumber != "4" || rejoined.ID == skipped.ID {
		t.Fatalf("ticket after terminal states = %#v; want next number 4 and a new ID", rejoined)
	}

	if malformed := queueAPIRequest(router, http.MethodPost, "/api/v1/tickets/not-a-uuid/cancel", nil, customerSession); malformed.Code != http.StatusBadRequest {
		t.Fatalf("malformed cancel ID status = %d, want %d", malformed.Code, http.StatusBadRequest)
	}
}

// TestCustomerCancellationCallRacePostgres proves that an overlapping call and
// cancellation of the same WAITING ticket can apply exactly one valid mutation.
func TestCustomerCancellationCallRacePostgres(t *testing.T) {
	ctx, gormDB, db := newSeededPostgresDB(t)
	repo := NewRepository(gormDB)
	customerID := uuid.NewString()
	if _, err := db.ExecContext(ctx, `INSERT INTO users (id, role, display_name, email, password_hash)
		VALUES ($1, 'CUSTOMER', 'Race Customer', $2, 'test-hash')`, customerID, customerID+"@quevo.local"); err != nil {
		t.Fatalf("insert race customer: %v", err)
	}

	cancelWins, callWins := 0, 0
	for attempt := 0; attempt < 10; attempt++ {
		waiting, err := repo.JoinQueue(ctx, JoinQueueInput{
			CustomerID: customerID, BranchID: database.DemoBranchID, ServiceID: database.DemoServiceID,
		})
		if err != nil {
			t.Fatalf("attempt %d join: %v", attempt, err)
		}

		var (
			start       = make(chan struct{})
			wg          sync.WaitGroup
			called      Ticket
			calledFound bool
			callErr     error
			cancelErr   error
		)
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			called, calledFound, callErr = repo.CallNext(ctx, CallNextInput{
				OperatorID: database.DemoOperatorID, BranchID: database.DemoBranchID, ServiceID: database.DemoServiceID,
			})
		}()
		go func() {
			defer wg.Done()
			<-start
			if attempt%2 == 1 {
				// Alternate the head start so both outcomes are exercised.
				time.Sleep(3 * time.Millisecond)
			}
			_, cancelErr = repo.CancelCustomerTicket(ctx, customerID, waiting.ID)
		}()
		close(start)
		wg.Wait()

		var status string
		var cancelledAt sql.NullTime
		if err := db.QueryRowContext(ctx, `SELECT status, cancelled_at FROM tickets WHERE id = $1`, waiting.ID).
			Scan(&status, &cancelledAt); err != nil {
			t.Fatalf("attempt %d read ticket: %v", attempt, err)
		}

		cancelWon := cancelErr == nil
		callWon := callErr == nil && calledFound
		if cancelWon == callWon {
			t.Fatalf("attempt %d: cancel err=%v, call found=%v err=%v; want exactly one successful mutation",
				attempt, cancelErr, calledFound, callErr)
		}

		if cancelWon {
			cancelWins++
			if calledFound || callErr != nil {
				t.Fatalf("attempt %d: cancel won but call returned found=%v err=%v; want no ticket called", attempt, calledFound, callErr)
			}
			if status != "CANCELLED" || !cancelledAt.Valid {
				t.Fatalf("attempt %d: cancelled ticket persisted as %s at %v; want CANCELLED with a timestamp", attempt, status, cancelledAt)
			}
			continue
		}

		if cancelErr != nil && !errors.Is(cancelErr, ErrInvalidTransition) {
			t.Fatalf("attempt %d: losing cancel error = %v; want invalid transition", attempt, cancelErr)
		}
		callWins++
		if called.ID != waiting.ID || called.Status != "PENDING" {
			t.Fatalf("attempt %d: called ticket = %#v; want the raced ticket in PENDING", attempt, called)
		}
		if status != "PENDING" || cancelledAt.Valid {
			t.Fatalf("attempt %d: called ticket persisted as %s at %v; want PENDING without a cancellation time", attempt, status, cancelledAt)
		}
		if _, err := repo.TransitionTicket(ctx, database.DemoOperatorID, waiting.ID, "skip"); err != nil {
			t.Fatalf("attempt %d clear called ticket: %v", attempt, err)
		}
	}
	t.Logf("race outcomes: cancel won %d, call won %d", cancelWins, callWins)
}
