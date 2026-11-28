//go:build integration

package queue

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"example.com/quevo/apps/api/internal/auth"
	"example.com/quevo/apps/api/internal/platform/database"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// Issue #17 (F-011/FR-019). Branch-scoped queue, counter, and operator
// assignment coverage against real PostgreSQL. The tests exercise the
// acceptance criteria for management, revocation, and multi-queue isolation.

func insertIssue17User(t *testing.T, db *sql.DB, role, name, email, passwordHash string) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO users (id, role, display_name, email, password_hash)
		VALUES ($1, $2, $3, $4, $5)`, id, role, name, email, passwordHash); err != nil {
		t.Fatalf("insert %s user %s: %v", role, name, err)
	}
	return id
}

func insertIssue17Branch(t *testing.T, db *sql.DB, name string) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO branches (id, name, timezone) VALUES ($1, $2, 'UTC')`, id, name); err != nil {
		t.Fatalf("insert branch %s: %v", name, err)
	}
	return id
}

func insertIssue17Service(t *testing.T, db *sql.DB, branchID, name string) (serviceID, queueID string) {
	t.Helper()
	serviceID, queueID = uuid.NewString(), uuid.NewString()
	if _, err := db.Exec(`INSERT INTO services (id, branch_id, name, active) VALUES ($1, $2, $3, true)`,
		serviceID, branchID, name); err != nil {
		t.Fatalf("insert service %s: %v", name, err)
	}
	if _, err := db.Exec(`INSERT INTO service_queues (id, branch_id, service_id, name, active)
		VALUES ($1, $2, $3, 'Main queue', true)`, queueID, branchID, serviceID); err != nil {
		t.Fatalf("insert queue for %s: %v", name, err)
	}
	return serviceID, queueID
}

func assignIssue17Manager(t *testing.T, db *sql.DB, branchID, managerID string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO branch_managers (branch_id, manager_id) VALUES ($1, $2)`,
		branchID, managerID); err != nil {
		t.Fatalf("assign manager %s to branch %s: %v", managerID, branchID, err)
	}
}

func associateIssue17Operator(t *testing.T, db *sql.DB, operatorID, serviceID string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO operator_services (operator_id, service_id) VALUES ($1, $2)`,
		operatorID, serviceID); err != nil {
		t.Fatalf("associate operator %s with service %s: %v", operatorID, serviceID, err)
	}
}

func issue17Catalog(t *testing.T, repo *Repository, ctx context.Context, managerID, branchID string) ManagerCatalog {
	t.Helper()
	catalog, err := repo.GetManagerCatalog(ctx, managerID, branchID)
	if err != nil {
		t.Fatalf("get manager catalog: %v", err)
	}
	return catalog
}

func issue17ServiceCatalog(t *testing.T, catalog ManagerCatalog, serviceID string) ManagerService {
	t.Helper()
	for _, service := range catalog.Services {
		if service.ID == serviceID {
			return service
		}
	}
	t.Fatalf("service %s not found in catalog", serviceID)
	return ManagerService{}
}

func issue17QueueByName(t *testing.T, queues []ManagerQueue, name string) ManagerQueue {
	t.Helper()
	for _, queue := range queues {
		if queue.Name == name {
			return queue
		}
	}
	t.Fatalf("queue %q not found in %#v", name, queues)
	return ManagerQueue{}
}

func issue17CounterByName(t *testing.T, counters []ManagerCounter, name string) ManagerCounter {
	t.Helper()
	for _, counter := range counters {
		if counter.Name == name {
			return counter
		}
	}
	t.Fatalf("counter %q not found in %#v", name, counters)
	return ManagerCounter{}
}

func issue17ListedQueue(t *testing.T, repo *Repository, ctx context.Context, operatorID, queueID string) bool {
	t.Helper()
	queues, err := repo.ListOperatorQueues(ctx, operatorID)
	if err != nil {
		t.Fatalf("list operator queues: %v", err)
	}
	for _, queue := range queues {
		if queue.QueueID == queueID {
			return true
		}
	}
	return false
}

func TestIssue17QueueCounterManagementPostgres(t *testing.T) {
	ctx, gormDB, db := newSeededPostgresDB(t)
	repo := NewRepository(gormDB)

	manager := insertIssue17User(t, db, "BRANCH_MANAGER", "Catalog Manager", uuid.NewString()+"@quevo.local", "test-hash")
	assignIssue17Manager(t, db, database.DemoBranchID, manager)
	otherBranch := insertIssue17Branch(t, db, "Other Branch")
	otherManager := insertIssue17User(t, db, "BRANCH_MANAGER", "Other Manager", uuid.NewString()+"@quevo.local", "test-hash")
	assignIssue17Manager(t, db, otherBranch, otherManager)
	otherService, otherQueue := insertIssue17Service(t, db, otherBranch, "Other Service")

	// AC-11.1: only a manager assigned to the branch can read or mutate its
	// queues and counters. Customers, operators, and other-branch managers
	// are denied independently of the UI.
	for _, actor := range []string{database.DemoCustomerID, database.DemoOperatorID, otherManager} {
		if _, err := repo.GetManagerCatalog(ctx, actor, database.DemoBranchID); !errors.Is(err, ErrManagerForbidden) {
			t.Fatalf("actor %s catalog = %v; want forbidden", actor, err)
		}
	}
	if err := repo.CreateQueue(ctx, database.DemoOperatorID, database.DemoBranchID, database.DemoServiceID, "Operator queue"); !errors.Is(err, ErrManagerForbidden) {
		t.Fatalf("operator create queue = %v; want forbidden", err)
	}
	if err := repo.UpdateCounter(ctx, database.DemoCustomerID, database.DemoBranchID, database.DemoCounterID, "Customer counter", true); !errors.Is(err, ErrManagerForbidden) {
		t.Fatalf("customer update counter = %v; want forbidden", err)
	}
	if err := repo.CreateQueue(ctx, manager, database.DemoBranchID, otherService, "Cross branch queue"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("create queue under another branch's service = %v; want not found", err)
	}
	if err := repo.UpdateQueue(ctx, manager, database.DemoBranchID, otherQueue, "Cross branch", true); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("update another branch's queue = %v; want not found", err)
	}
	if err := repo.CreateCounter(ctx, manager, otherBranch, "Cross branch counter"); !errors.Is(err, ErrManagerForbidden) {
		t.Fatalf("create counter in another branch = %v; want forbidden", err)
	}

	// Create, reload, rename, and disable multiple queues under one service.
	if err := repo.CreateQueue(ctx, manager, database.DemoBranchID, database.DemoServiceID, "  Priority queue  "); err != nil {
		t.Fatalf("create priority queue: %v", err)
	}
	catalog := issue17Catalog(t, repo, ctx, manager, database.DemoBranchID)
	service := issue17ServiceCatalog(t, catalog, database.DemoServiceID)
	priority := issue17QueueByName(t, service.Queues, "Priority queue")
	mainQueue := issue17QueueByName(t, service.Queues, "Main queue")
	if priority.Active != true || priority.ID == "" {
		t.Fatalf("created queue = %#v; want an active queue with an ID", priority)
	}
	if err := repo.CreateQueue(ctx, manager, database.DemoBranchID, database.DemoServiceID, "priority QUEUE"); err == nil {
		t.Fatal("duplicate queue name within a service was accepted")
	}
	// The same name is allowed under a different service in the same branch.
	if err := repo.CreateQueue(ctx, manager, database.DemoBranchID, "10000000-0000-4000-8000-000000000011", "Priority queue"); err != nil {
		t.Fatalf("same queue name under another service: %v", err)
	}
	if err := repo.UpdateQueue(ctx, manager, database.DemoBranchID, priority.ID, "Appointments", false); err != nil {
		t.Fatalf("rename and disable queue: %v", err)
	}
	if err := repo.UpdateQueue(ctx, manager, database.DemoBranchID, priority.ID, " main QUEUE ", true); err == nil {
		t.Fatal("queue rename to an existing name was accepted")
	}
	catalog = issue17Catalog(t, repo, ctx, manager, database.DemoBranchID)
	service = issue17ServiceCatalog(t, catalog, database.DemoServiceID)
	renamed := issue17QueueByName(t, service.Queues, "Appointments")
	if renamed.Active {
		t.Fatalf("queue after disable = %#v; want inactive", renamed)
	}
	if renamed.ID != priority.ID {
		t.Fatalf("queue ID changed on rename: %s -> %s", priority.ID, renamed.ID)
	}
	if mainQueue.ID != database.DemoServiceID {
		t.Fatalf("seeded main queue ID = %s; want %s", mainQueue.ID, database.DemoServiceID)
	}

	// Create, rename, disable, and reload multiple counters in the branch.
	if err := repo.CreateCounter(ctx, manager, database.DemoBranchID, " Counter 2 "); err != nil {
		t.Fatalf("create counter: %v", err)
	}
	if err := repo.CreateCounter(ctx, manager, database.DemoBranchID, "counter 2"); err == nil {
		t.Fatal("duplicate counter name within a branch was accepted")
	}
	catalog = issue17Catalog(t, repo, ctx, manager, database.DemoBranchID)
	counter := issue17CounterByName(t, catalog.Counters, "Counter 2")
	if err := repo.UpdateCounter(ctx, manager, database.DemoBranchID, counter.ID, "Service desk", false); err != nil {
		t.Fatalf("rename and disable counter: %v", err)
	}
	catalog = issue17Catalog(t, repo, ctx, manager, database.DemoBranchID)
	counter = issue17CounterByName(t, catalog.Counters, "Service desk")
	if counter.Active {
		t.Fatalf("counter after disable = %#v; want inactive", counter)
	}

	// Assign an own-branch operator and queue, then reject unsafe input without
	// changing the persisted assignments.
	if err := repo.SetCounterAssignments(ctx, manager, database.DemoBranchID, counter.ID,
		[]string{priority.ID}, []string{database.DemoOperatorID}); err != nil {
		t.Fatalf("save counter assignments: %v", err)
	}
	otherOperator := insertIssue17User(t, db, "OPERATOR", "Other Branch Operator", uuid.NewString()+"@quevo.local", "test-hash")
	associateIssue17Operator(t, db, otherOperator, otherService)
	for name, run := range map[string]func() error{
		"cross branch queue": func() error {
			return repo.SetCounterAssignments(ctx, manager, database.DemoBranchID, counter.ID, []string{otherQueue}, []string{database.DemoOperatorID})
		},
		"cross branch operator": func() error {
			return repo.SetCounterAssignments(ctx, manager, database.DemoBranchID, counter.ID, []string{priority.ID}, []string{otherOperator})
		},
		"duplicate queue IDs": func() error {
			return repo.SetCounterAssignments(ctx, manager, database.DemoBranchID, counter.ID, []string{priority.ID, priority.ID}, []string{database.DemoOperatorID})
		},
		"duplicate operator IDs": func() error {
			return repo.SetCounterAssignments(ctx, manager, database.DemoBranchID, counter.ID, []string{priority.ID}, []string{database.DemoOperatorID, database.DemoOperatorID})
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := run(); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("assignment error = %v; want invalid input", err)
			}
		})
	}
	catalog = issue17Catalog(t, repo, ctx, manager, database.DemoBranchID)
	counter = issue17CounterByName(t, catalog.Counters, "Service desk")
	if len(counter.QueueIDs) != 1 || counter.QueueIDs[0] != priority.ID || len(counter.Operators) != 1 || counter.Operators[0].ID != database.DemoOperatorID {
		t.Fatalf("assignments after rejected writes = %#v; want the last valid set", counter)
	}
}

func TestIssue17OperatorGrantRevocationPostgres(t *testing.T) {
	ctx, gormDB, db := newSeededPostgresDB(t)
	repo := NewRepository(gormDB)

	manager := insertIssue17User(t, db, "BRANCH_MANAGER", "Grant Manager", uuid.NewString()+"@quevo.local", "test-hash")
	assignIssue17Manager(t, db, database.DemoBranchID, manager)
	operator := insertIssue17User(t, db, "OPERATOR", "Grant Operator", uuid.NewString()+"@quevo.local", "test-hash")
	associateIssue17Operator(t, db, operator, database.DemoServiceID)
	if err := repo.CreateQueue(ctx, manager, database.DemoBranchID, database.DemoServiceID, "Priority queue"); err != nil {
		t.Fatalf("create queue: %v", err)
	}
	catalog := issue17Catalog(t, repo, ctx, manager, database.DemoBranchID)
	priority := issue17QueueByName(t, issue17ServiceCatalog(t, catalog, database.DemoServiceID).Queues, "Priority queue")
	if err := repo.CreateCounter(ctx, manager, database.DemoBranchID, "Priority counter"); err != nil {
		t.Fatalf("create counter: %v", err)
	}
	catalog = issue17Catalog(t, repo, ctx, manager, database.DemoBranchID)
	counter := issue17CounterByName(t, catalog.Counters, "Priority counter")
	if err := repo.SetCounterAssignments(ctx, manager, database.DemoBranchID, counter.ID,
		[]string{priority.ID}, []string{operator}); err != nil {
		t.Fatalf("grant counter access: %v", err)
	}
	if !issue17ListedQueue(t, repo, ctx, operator, priority.ID) {
		t.Fatal("granted operator cannot see the assigned queue")
	}

	firstCustomer := insertIssue17User(t, db, "CUSTOMER", "First Customer", uuid.NewString()+"@quevo.local", "test-hash")
	secondCustomer := insertIssue17User(t, db, "CUSTOMER", "Second Customer", uuid.NewString()+"@quevo.local", "test-hash")
	first, err := repo.JoinQueue(ctx, JoinQueueInput{CustomerID: firstCustomer, BranchID: database.DemoBranchID,
		ServiceID: database.DemoServiceID, QueueID: priority.ID})
	if err != nil {
		t.Fatalf("first customer join: %v", err)
	}
	if _, err := repo.JoinQueue(ctx, JoinQueueInput{CustomerID: secondCustomer, BranchID: database.DemoBranchID,
		ServiceID: database.DemoServiceID, QueueID: priority.ID}); err != nil {
		t.Fatalf("second customer join: %v", err)
	}
	claimed, found, err := repo.CallNext(ctx, CallNextInput{OperatorID: operator, BranchID: database.DemoBranchID, QueueID: priority.ID})
	if err != nil || !found || claimed.ID != first.ID {
		t.Fatalf("granted operator call next = %#v, found %v, err %v", claimed, found, err)
	}

	// Disabling the counter removes new-work access immediately.
	if err := repo.UpdateCounter(ctx, manager, database.DemoBranchID, counter.ID, "Priority counter", false); err != nil {
		t.Fatalf("disable counter: %v", err)
	}
	if _, _, err := repo.CallNext(ctx, CallNextInput{OperatorID: operator, BranchID: database.DemoBranchID, QueueID: priority.ID}); !errors.Is(err, ErrQueueUnauthorized) {
		t.Fatalf("call next through a disabled counter = %v; want unauthorized", err)
	}

	// Revoking the grant must not strand the claimed ticket: the assignment is
	// the authorization boundary for finishing it.
	if err := repo.SetCounterAssignments(ctx, manager, database.DemoBranchID, counter.ID, nil, nil); err != nil {
		t.Fatalf("revoke assignments: %v", err)
	}
	if !issue17ListedQueue(t, repo, ctx, operator, priority.ID) {
		t.Fatal("operator lost visibility of their in-flight queue")
	}
	if _, err := repo.TransitionTicket(ctx, operator, claimed.ID, "start"); err != nil {
		t.Fatalf("start in-flight ticket after revocation: %v", err)
	}
	if _, err := repo.TransitionTicket(ctx, operator, claimed.ID, "complete"); err != nil {
		t.Fatalf("complete in-flight ticket after revocation: %v", err)
	}
	if issue17ListedQueue(t, repo, ctx, operator, priority.ID) {
		t.Fatal("revoked operator still sees the queue after finishing the ticket")
	}

	// Re-enabling and reassigning restores access for new work.
	if err := repo.UpdateCounter(ctx, manager, database.DemoBranchID, counter.ID, "Priority counter", true); err != nil {
		t.Fatalf("re-enable counter: %v", err)
	}
	if err := repo.SetCounterAssignments(ctx, manager, database.DemoBranchID, counter.ID,
		[]string{priority.ID}, []string{operator}); err != nil {
		t.Fatalf("restore assignments: %v", err)
	}
	if !issue17ListedQueue(t, repo, ctx, operator, priority.ID) {
		t.Fatal("restored operator cannot see the queue")
	}
	second, found, err := repo.CallNext(ctx, CallNextInput{OperatorID: operator, BranchID: database.DemoBranchID, QueueID: priority.ID})
	if err != nil || !found {
		t.Fatalf("call next after restore = found %v, err %v", found, err)
	}
	if _, err := repo.TransitionTicket(ctx, operator, second.ID, "complete"); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("complete PENDING ticket = %v; want invalid transition", err)
	}
	if _, err := repo.TransitionTicket(ctx, operator, second.ID, "start"); err != nil {
		t.Fatalf("start restored ticket: %v", err)
	}
	if _, err := repo.TransitionTicket(ctx, operator, second.ID, "complete"); err != nil {
		t.Fatalf("complete restored ticket: %v", err)
	}
}

func TestIssue17MultiQueueIsolationPostgres(t *testing.T) {
	ctx, gormDB, db := newSeededPostgresDB(t)
	repo := NewRepository(gormDB)

	manager := insertIssue17User(t, db, "BRANCH_MANAGER", "Isolation Manager", uuid.NewString()+"@quevo.local", "test-hash")
	assignIssue17Manager(t, db, database.DemoBranchID, manager)
	if err := repo.CreateQueue(ctx, manager, database.DemoBranchID, database.DemoServiceID, "Priority queue"); err != nil {
		t.Fatalf("create priority queue: %v", err)
	}
	catalog := issue17Catalog(t, repo, ctx, manager, database.DemoBranchID)
	priority := issue17QueueByName(t, issue17ServiceCatalog(t, catalog, database.DemoServiceID).Queues, "Priority queue")

	firstCustomer := insertIssue17User(t, db, "CUSTOMER", "Isolation One", uuid.NewString()+"@quevo.local", "test-hash")
	secondCustomer := insertIssue17User(t, db, "CUSTOMER", "Isolation Two", uuid.NewString()+"@quevo.local", "test-hash")
	thirdCustomer := insertIssue17User(t, db, "CUSTOMER", "Isolation Three", uuid.NewString()+"@quevo.local", "test-hash")
	fourthCustomer := insertIssue17User(t, db, "CUSTOMER", "Isolation Four", uuid.NewString()+"@quevo.local", "test-hash")

	mainFirst, err := repo.JoinQueue(ctx, JoinQueueInput{CustomerID: firstCustomer, BranchID: database.DemoBranchID,
		ServiceID: database.DemoServiceID, QueueID: database.DemoServiceID})
	if err != nil {
		t.Fatalf("main queue first join: %v", err)
	}
	priorityFirst, err := repo.JoinQueue(ctx, JoinQueueInput{CustomerID: thirdCustomer, BranchID: database.DemoBranchID,
		ServiceID: database.DemoServiceID, QueueID: priority.ID})
	if err != nil {
		t.Fatalf("priority queue join: %v", err)
	}
	mainSecond, err := repo.JoinQueue(ctx, JoinQueueInput{CustomerID: secondCustomer, BranchID: database.DemoBranchID,
		ServiceID: database.DemoServiceID, QueueID: database.DemoServiceID})
	if err != nil {
		t.Fatalf("main queue second join: %v", err)
	}
	if mainFirst.TicketNumber != "1" || mainSecond.TicketNumber != "2" || priorityFirst.TicketNumber != "1" {
		t.Fatalf("queue numbers = main %q,%q priority %q; want each queue to start at 1",
			mainFirst.TicketNumber, mainSecond.TicketNumber, priorityFirst.TicketNumber)
	}
	if mainFirst.QueueID != database.DemoServiceID || priorityFirst.QueueID != priority.ID {
		t.Fatalf("tickets joined the wrong queues: main %q priority %q", mainFirst.QueueID, priorityFirst.QueueID)
	}

	// FIFO is per queue. The main queue serves its first ticket without
	// touching the priority queue's waiting ticket.
	called, found, err := repo.CallNext(ctx, CallNextInput{OperatorID: database.DemoOperatorID,
		BranchID: database.DemoBranchID, QueueID: database.DemoServiceID})
	if err != nil || !found || called.ID != mainFirst.ID {
		t.Fatalf("main FIFO call = %#v, found %v, err %v", called, found, err)
	}
	if _, err := repo.TransitionTicket(ctx, database.DemoOperatorID, called.ID, "start"); err != nil {
		t.Fatalf("start main ticket: %v", err)
	}
	if _, err := repo.TransitionTicket(ctx, database.DemoOperatorID, called.ID, "complete"); err != nil {
		t.Fatalf("complete main ticket: %v", err)
	}
	priorityDetail, err := repo.GetOperatorQueue(ctx, database.DemoOperatorID, database.DemoBranchID, priority.ID)
	if err != nil || len(priorityDetail.Waiting) != 1 || priorityDetail.Waiting[0].ID != priorityFirst.ID {
		t.Fatalf("priority queue detail = %#v, err %v; want its own waiting ticket", priorityDetail, err)
	}

	// Disabling a queue blocks new joins but preserves the existing ticket.
	if err := repo.UpdateQueue(ctx, manager, database.DemoBranchID, priority.ID, "Priority queue", false); err != nil {
		t.Fatalf("disable priority queue: %v", err)
	}
	if _, err := repo.JoinQueue(ctx, JoinQueueInput{CustomerID: fourthCustomer, BranchID: database.DemoBranchID,
		ServiceID: database.DemoServiceID, QueueID: priority.ID}); !errors.Is(err, ErrServiceUnavailable) {
		t.Fatalf("join disabled queue = %v; want unavailable", err)
	}
	preserved, err := repo.FindCustomerTicket(ctx, thirdCustomer, priorityFirst.ID)
	if err != nil || preserved.ID != priorityFirst.ID || preserved.QueueID != priority.ID || preserved.Status != "WAITING" {
		t.Fatalf("existing ticket after disable = %#v, err %v; want unchanged waiting ticket", preserved, err)
	}
	// Operators can still drain the disabled queue's existing tickets.
	called, found, err = repo.CallNext(ctx, CallNextInput{OperatorID: database.DemoOperatorID,
		BranchID: database.DemoBranchID, QueueID: priority.ID})
	if err != nil || !found || called.ID != priorityFirst.ID {
		t.Fatalf("drain disabled queue = %#v, found %v, err %v", called, found, err)
	}
	if _, err := repo.TransitionTicket(ctx, database.DemoOperatorID, called.ID, "start"); err != nil {
		t.Fatalf("start disabled queue ticket: %v", err)
	}
	if _, err := repo.TransitionTicket(ctx, database.DemoOperatorID, called.ID, "complete"); err != nil {
		t.Fatalf("complete disabled queue ticket: %v", err)
	}

	// Renaming a queue does not move tickets: the queue ID is the attachment.
	if err := repo.UpdateQueue(ctx, manager, database.DemoBranchID, database.DemoServiceID, "General queue", true); err != nil {
		t.Fatalf("rename main queue: %v", err)
	}
	mainTicket, err := repo.FindCustomerTicket(ctx, secondCustomer, mainSecond.ID)
	if err != nil || mainTicket.QueueID != database.DemoServiceID || mainTicket.QueueName != "General queue" {
		t.Fatalf("main ticket after rename = %#v, err %v", mainTicket, err)
	}

	var mainSequence, prioritySequence int64
	if err := db.QueryRowContext(ctx, `SELECT last_issued FROM queue_sequences WHERE queue_id = $1 ORDER BY business_date DESC LIMIT 1`,
		database.DemoServiceID).Scan(&mainSequence); err != nil {
		t.Fatalf("read main queue sequence: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT last_issued FROM queue_sequences WHERE queue_id = $1 ORDER BY business_date DESC LIMIT 1`,
		priority.ID).Scan(&prioritySequence); err != nil {
		t.Fatalf("read priority queue sequence: %v", err)
	}
	if mainSequence != 2 || prioritySequence != 1 {
		t.Fatalf("queue sequences = main %d priority %d; want isolated counters 2 and 1", mainSequence, prioritySequence)
	}

	// PostgreSQL integrity: branch/queue linkage, queue-name uniqueness, and
	// sequence isolation cannot be bypassed by writes outside the repository.
	otherBranch := insertIssue17Branch(t, db, "Integrity Branch")
	_, otherQueue := insertIssue17Service(t, db, otherBranch, "Integrity Service")
	if _, err := db.ExecContext(ctx, `UPDATE tickets SET queue_id = $1 WHERE id = $2`, otherQueue, mainSecond.ID); err == nil {
		t.Fatal("ticket was allowed to reference another branch's queue")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM service_queues WHERE id = $1`, database.DemoServiceID); err == nil {
		t.Fatal("queue with tickets was deleted")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO service_queues (id, branch_id, service_id, name, active)
		VALUES ($1, $2, $3, '  GENERAL QUEUE  ', true)`, uuid.NewString(), database.DemoBranchID, database.DemoServiceID); err == nil {
		t.Fatal("duplicate queue name differing by case and whitespace was accepted")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO branch_counters (id, branch_id, name, active)
		VALUES ($1, $2, ' counter 1 ', true)`, uuid.NewString(), database.DemoBranchID); err == nil {
		t.Fatal("duplicate counter name differing by case and whitespace was accepted")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO queue_sequences (branch_id, service_id, queue_id, business_date, last_issued)
		VALUES ($1, $2, $3, $4, 99)`, database.DemoBranchID, database.DemoServiceID, database.DemoServiceID,
		mainSecond.BusinessDate.Format("2006-01-02")); err == nil {
		t.Fatal("duplicate queue sequence for the same day was accepted")
	}
}

func TestIssue17QueueCounterHTTPPermissionsPostgres(t *testing.T) {
	ctx, gormDB, db := newSeededPostgresDB(t)
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("local-demo-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE users SET password_hash = $1 WHERE id IN ($2, $3)`,
		passwordHash, database.DemoCustomerID, database.DemoOperatorID); err != nil {
		t.Fatal(err)
	}
	managerEmail := "issue17-manager@quevo.local"
	manager := insertIssue17User(t, db, "BRANCH_MANAGER", "HTTP Manager", managerEmail, string(passwordHash))
	assignIssue17Manager(t, db, database.DemoBranchID, manager)
	unassignedEmail := uuid.NewString() + "@quevo.local"
	unassignedOperator := insertIssue17User(t, db, "OPERATOR", "Unassigned Operator", unassignedEmail, string(passwordHash))
	associateIssue17Operator(t, db, unassignedOperator, database.DemoServiceID)

	repo := NewRepository(gormDB)
	authService := auth.NewService(auth.NewGORMRepository(gormDB), time.Hour)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	api := router.Group("/api/v1")
	auth.RegisterRoutes(api, authService)
	RegisterRoutes(api, authService, repo)

	managerToken := loginQueueAPIUser(t, router, managerEmail)
	operatorToken := loginQueueAPIUser(t, router, "operator@quevo.local")
	customerToken := loginQueueAPIUser(t, router, "customer@quevo.local")
	base := "/api/v1/manager/branches/" + database.DemoBranchID
	for _, tc := range []struct {
		name, method, path, token string
		body                      any
		want                      int
	}{
		{"anonymous catalog", http.MethodGet, base + "/catalog", "", nil, http.StatusUnauthorized},
		{"customer catalog", http.MethodGet, base + "/catalog", customerToken, nil, http.StatusForbidden},
		{"operator catalog", http.MethodGet, base + "/catalog", operatorToken, nil, http.StatusForbidden},
		{"customer create queue", http.MethodPost, base + "/services/" + database.DemoServiceID + "/queues", customerToken, map[string]string{"name": "Denied"}, http.StatusForbidden},
		{"operator create counter", http.MethodPost, base + "/counters", operatorToken, map[string]string{"name": "Denied"}, http.StatusForbidden},
		{"blank queue name", http.MethodPost, base + "/services/" + database.DemoServiceID + "/queues", managerToken, map[string]string{"name": "   "}, http.StatusBadRequest},
		{"malformed branch", http.MethodGet, "/api/v1/manager/branches/not-a-uuid/catalog", managerToken, nil, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := queueAPIRequest(router, tc.method, tc.path, tc.body, tc.token)
			if response.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", response.Code, tc.want, response.Body.String())
			}
		})
	}

	created := queueAPIRequest(router, http.MethodPost, base+"/services/"+database.DemoServiceID+"/queues",
		map[string]string{"name": "  API priority  "}, managerToken)
	if created.Code != http.StatusCreated {
		t.Fatalf("manager create queue = %d: %s", created.Code, created.Body.String())
	}
	catalogResponse := queueAPIRequest(router, http.MethodGet, base+"/catalog", nil, managerToken)
	var catalog ManagerCatalog
	if catalogResponse.Code != http.StatusOK || json.Unmarshal(catalogResponse.Body.Bytes(), &catalog) != nil {
		t.Fatalf("manager catalog = %d: %s", catalogResponse.Code, catalogResponse.Body.String())
	}
	queue := issue17QueueByName(t, issue17ServiceCatalog(t, catalog, database.DemoServiceID).Queues, "API priority")

	// The operator is associated with the service but not this new queue, and
	// the API denies the read and mutation even though the UI would hide it.
	unassignedToken := loginQueueAPIUser(t, router, unassignedEmail)
	queuePath := "/api/v1/operator/branches/" + database.DemoBranchID + "/queues/" + queue.ID
	if response := queueAPIRequest(router, http.MethodGet, queuePath+"/tickets", nil, unassignedToken); response.Code != http.StatusForbidden {
		t.Fatalf("unassigned operator read = %d: %s", response.Code, response.Body.String())
	}
	if response := queueAPIRequest(router, http.MethodPost, queuePath+"/tickets/call-next", nil, unassignedToken); response.Code != http.StatusForbidden {
		t.Fatalf("unassigned operator call = %d: %s", response.Code, response.Body.String())
	}

	if response := queueAPIRequest(router, http.MethodPatch, base+"/queues/"+queue.ID,
		map[string]any{"name": "API priority", "active": false}, managerToken); response.Code != http.StatusNoContent {
		t.Fatalf("manager disable queue = %d: %s", response.Code, response.Body.String())
	}
	if response := queueAPIRequest(router, http.MethodPost, base+"/counters",
		map[string]string{"name": "API counter"}, managerToken); response.Code != http.StatusCreated {
		t.Fatalf("manager create counter = %d: %s", response.Code, response.Body.String())
	}
	catalogResponse = queueAPIRequest(router, http.MethodGet, base+"/catalog", nil, managerToken)
	if json.Unmarshal(catalogResponse.Body.Bytes(), &catalog) != nil {
		t.Fatal("decode manager catalog")
	}
	counter := issue17CounterByName(t, catalog.Counters, "API counter")
	if response := queueAPIRequest(router, http.MethodPut, base+"/counters/"+counter.ID+"/assignments",
		map[string]any{"queueIds": []string{queue.ID}, "operatorIds": []string{database.DemoOperatorID}}, managerToken); response.Code != http.StatusNoContent {
		t.Fatalf("manager save assignments = %d: %s", response.Code, response.Body.String())
	}
}
