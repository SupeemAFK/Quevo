//go:build integration

package queue

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"sync"
	"testing"

	"example.com/quevo/apps/api/internal/platform/database"
	"github.com/google/uuid"
)

// Issue #19 (F-013/FR-021/BR-014), standalone on staging (no PR #102 dependency).
// Verification of PENDING -> NO_SHOW operator no-show on a real PostgreSQL DB.
// NO_SHOW is terminal and distinct from Sprint-1 SKIPPED; no timeout; no notifications.

func insertNoShowCustomer(t *testing.T, db *sql.DB, name string) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO users (id, role, display_name, email, password_hash) VALUES ($1, 'CUSTOMER', $2, $3, 'test-hash')`,
		id, name, id+"@quevo.local"); err != nil {
		t.Fatalf("insert customer %s: %v", name, err)
	}
	return id
}

func callNextNoShow(t *testing.T, repo *Repository, ctx context.Context, operatorID, customerID string) Ticket {
	t.Helper()
	if _, err := repo.JoinQueue(ctx, JoinQueueInput{CustomerID: customerID, BranchID: database.DemoBranchID, ServiceID: database.DemoServiceID}); err != nil {
		t.Fatalf("join queue: %v", err)
	}
	called, ok, err := repo.CallNext(ctx, CallNextInput{OperatorID: operatorID, BranchID: database.DemoBranchID, ServiceID: database.DemoServiceID})
	if err != nil || !ok {
		t.Fatalf("call next = found=%v err=%v", ok, err)
	}
	if called.Status != "PENDING" || called.AssignedOperatorID.String != operatorID {
		t.Fatalf("called ticket = %#v; want PENDING assigned to %s", called, operatorID)
	}
	return called
}

func TestNoShowPersistsNoShowAtAndActingOperatorPostgres(t *testing.T) {
	ctx, gormDB, db := newSeededPostgresDB(t)
	repo := NewRepository(gormDB)
	customer := insertNoShowCustomer(t, db, "No-Show Customer")
	assigned := callNextNoShow(t, repo, ctx, database.DemoOperatorID, customer)

	noShow, err := repo.MarkNoShow(ctx, database.DemoOperatorID, assigned.ID)
	if err != nil || noShow.Status != "NO_SHOW" {
		t.Fatalf("no-show = %#v, err %v", noShow, err)
	}

	var status string
	var calledAt, startedAt, completedAt, skippedAt, noShowAt sql.NullTime
	var assignedOperator sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT status, called_at, started_at, completed_at, skipped_at, no_show_at, assigned_operator_id::text
		FROM tickets WHERE id = $1`, assigned.ID).
		Scan(&status, &calledAt, &startedAt, &completedAt, &skippedAt, &noShowAt, &assignedOperator); err != nil {
		t.Fatalf("read no-show ticket: %v", err)
	}
	if status != "NO_SHOW" || !noShowAt.Valid {
		t.Fatalf("persisted %s no_show_at=%v; want NO_SHOW with timestamp", status, noShowAt)
	}
	if !calledAt.Valid || startedAt.Valid || completedAt.Valid || skippedAt.Valid {
		t.Fatalf("timestamps called=%v started=%v completed=%v skipped=%v; want only called + no_show_at", calledAt, startedAt, completedAt, skippedAt)
	}
	if assignedOperator.String != database.DemoOperatorID {
		t.Fatalf("assigned_operator_id=%v; want acting operator %s", assignedOperator, database.DemoOperatorID)
	}

	var fromStatus, toStatus string
	var actorID sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT from_status, to_status, actor_id::text FROM ticket_events
		WHERE ticket_id = $1 ORDER BY occurred_at DESC, id DESC LIMIT 1`, assigned.ID).Scan(&fromStatus, &toStatus, &actorID); err != nil {
		t.Fatalf("read ticket event: %v", err)
	}
	if fromStatus != "PENDING" || toStatus != "NO_SHOW" || actorID.String != database.DemoOperatorID {
		t.Fatalf("event=%s->%s actor=%v; want PENDING->NO_SHOW actor=%s", fromStatus, toStatus, actorID, database.DemoOperatorID)
	}

	// Terminal: re-mark no-show invalid; no extra event.
	if _, err := repo.MarkNoShow(ctx, database.DemoOperatorID, assigned.ID); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("re-no-show=%v; want invalid transition", err)
	}
	var eventCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM ticket_events WHERE ticket_id=$1 AND to_status='NO_SHOW'`, assigned.ID).Scan(&eventCount); err != nil || eventCount != 1 {
		t.Fatalf("NO_SHOW events=%d err=%v; want exactly 1", eventCount, err)
	}
}

func TestNoShowOnlyValidForPendingPostgres(t *testing.T) {
	ctx, gormDB, db := newSeededPostgresDB(t)
	repo := NewRepository(gormDB)

	// WAITING not assigned + not PENDING -> rejected, unchanged.
	waitingCustomer := insertNoShowCustomer(t, db, "Waiting Customer")
	if _, err := repo.JoinQueue(ctx, JoinQueueInput{CustomerID: waitingCustomer, BranchID: database.DemoBranchID, ServiceID: database.DemoServiceID}); err != nil {
		t.Fatalf("join waiting customer: %v", err)
	}
	var waitingID string
	if err := db.QueryRowContext(ctx, `SELECT id::text FROM tickets WHERE customer_id=$1 AND status='WAITING'`, waitingCustomer).Scan(&waitingID); err != nil {
		t.Fatalf("find waiting ticket: %v", err)
	}
	if _, err := repo.MarkNoShow(ctx, database.DemoOperatorID, waitingID); err == nil {
		t.Fatal("WAITING ticket marked no-show; want rejection")
	} else if !errors.Is(err, ErrTicketNotFound) && !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("WAITING no-show=%v; want not-found or invalid transition", err)
	}
	var waitingStatus string
	if err := db.QueryRowContext(ctx, `SELECT status FROM tickets WHERE id=$1`, waitingID).Scan(&waitingStatus); err != nil || waitingStatus != "WAITING" {
		t.Fatalf("WAITING after rejected no-show=%s err=%v", waitingStatus, err)
	}

	// OPERATING -> invalid transition, unchanged.
	customer := insertNoShowCustomer(t, db, "Operating Customer")
	assigned := callNextNoShow(t, repo, ctx, database.DemoOperatorID, customer)
	if _, err := repo.TransitionTicket(ctx, database.DemoOperatorID, assigned.ID, "start"); err != nil {
		t.Fatalf("start service: %v", err)
	}
	if _, err := repo.MarkNoShow(ctx, database.DemoOperatorID, assigned.ID); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("OPERATING no-show=%v; want invalid transition", err)
	}
	var status string
	if err := db.QueryRowContext(ctx, `SELECT status FROM tickets WHERE id=$1`, assigned.ID).Scan(&status); err != nil || status != "OPERATING" {
		t.Fatalf("OPERATING after rejected no-show=%s err=%v", status, err)
	}
}

func TestNoShowRequiresAssignedAuthorizedOperatorPostgres(t *testing.T) {
	ctx, gormDB, db := newSeededPostgresDB(t)
	repo := NewRepository(gormDB)
	customer := insertNoShowCustomer(t, db, "Assignment Customer")
	assigned := callNextNoShow(t, repo, ctx, database.DemoOperatorID, customer)

	otherID := uuid.NewString()
	if _, err := db.ExecContext(ctx, `INSERT INTO users (id, role, display_name, email, password_hash) VALUES ($1, 'OPERATOR', 'Other Operator', $2, 'test-hash')`, otherID, otherID+"@quevo.local"); err != nil {
		t.Fatalf("insert other operator: %v", err)
	}
	if _, err := repo.MarkNoShow(ctx, otherID, assigned.ID); !errors.Is(err, ErrTicketNotFound) {
		t.Fatalf("wrong-operator no-show=%v; want not-found", err)
	}
	if _, err := repo.MarkNoShow(ctx, database.DemoOperatorID, uuid.NewString()); !errors.Is(err, ErrTicketNotFound) {
		t.Fatalf("unknown ticket no-show=%v; want not-found", err)
	}
	var status string
	if err := db.QueryRowContext(ctx, `SELECT status FROM tickets WHERE id=$1`, assigned.ID).Scan(&status); err != nil || status != "PENDING" {
		t.Fatalf("ticket after rejected no-show=%s err=%v; want PENDING", status, err)
	}
	if _, err := repo.MarkNoShow(ctx, database.DemoOperatorID, assigned.ID); err != nil {
		t.Fatalf("assigned operator no-show after rejections: %v", err)
	}
}

func TestNoShowReleasesSlotAndAllowsRejoinPostgres(t *testing.T) {
	ctx, gormDB, db := newSeededPostgresDB(t)
	repo := NewRepository(gormDB)
	customer := insertNoShowCustomer(t, db, "Rejoin Customer")
	second := insertNoShowCustomer(t, db, "Next Customer")
	assigned := callNextNoShow(t, repo, ctx, database.DemoOperatorID, customer)
	noShowNumber := assigned.TicketNumber

	if _, err := repo.MarkNoShow(ctx, database.DemoOperatorID, assigned.ID); err != nil {
		t.Fatalf("no-show: %v", err)
	}

	// Operator slot released: next WAITING can be called.
	if _, err := repo.JoinQueue(ctx, JoinQueueInput{CustomerID: second, BranchID: database.DemoBranchID, ServiceID: database.DemoServiceID}); err != nil {
		t.Fatalf("join second: %v", err)
	}
	next, ok, err := repo.CallNext(ctx, CallNextInput{OperatorID: database.DemoOperatorID, BranchID: database.DemoBranchID, ServiceID: database.DemoServiceID})
	if err != nil || !ok || next.ID == assigned.ID {
		t.Fatalf("call-next after no-show=%#v ok=%v err=%v; want next WAITING", next, ok, err)
	}

	// Number not reused; customer rejoins as NEW WAITING ticket.
	rejoined, err := repo.JoinQueue(ctx, JoinQueueInput{CustomerID: customer, BranchID: database.DemoBranchID, ServiceID: database.DemoServiceID})
	if err != nil {
		t.Fatalf("rejoin after no-show: %v", err)
	}
	if rejoined.ID == assigned.ID || rejoined.Status != "WAITING" || rejoined.TicketNumber == noShowNumber {
		t.Fatalf("rejoined=%#v; want WAITING new ticket, number!=%s", rejoined, noShowNumber)
	}
	if oldNum, err1 := strconv.Atoi(noShowNumber); err1 == nil {
		if newNum, err2 := strconv.Atoi(rejoined.TicketNumber); err2 == nil && newNum <= oldNum {
			t.Fatalf("rejoined number %d not after no-show %d", newNum, oldNum)
		}
	}
}

func TestNoShowConcurrentActionsPostgres(t *testing.T) {
	ctx, gormDB, db := newSeededPostgresDB(t)
	repo := NewRepository(gormDB)

	t.Run("no-show vs no-show", func(t *testing.T) {
		for attempt := 0; attempt < 10; attempt++ {
			customer := insertNoShowCustomer(t, db, "Concurrent No-Show")
			assigned := callNextNoShow(t, repo, ctx, database.DemoOperatorID, customer)
			var start = make(chan struct{})
			var wg sync.WaitGroup
			var errA, errB error
			wg.Add(2)
			go func() { defer wg.Done(); <-start; _, errA = repo.MarkNoShow(ctx, database.DemoOperatorID, assigned.ID) }()
			go func() { defer wg.Done(); <-start; _, errB = repo.MarkNoShow(ctx, database.DemoOperatorID, assigned.ID) }()
			close(start)
			wg.Wait()
			successes := 0
			for _, err := range []error{errA, errB} {
				if err == nil {
					successes++
				} else if !errors.Is(err, ErrInvalidTransition) {
					t.Fatalf("attempt %d losing no-show=%v; want invalid transition", attempt, err)
				}
			}
			if successes != 1 {
				t.Fatalf("attempt %d: %d succeeded; want exactly 1 (errA=%v errB=%v)", attempt, successes, errA, errB)
			}
			var noShowEvents int
			if err := db.QueryRowContext(ctx, `SELECT count(*) FROM ticket_events WHERE ticket_id=$1 AND to_status='NO_SHOW'`, assigned.ID).Scan(&noShowEvents); err != nil || noShowEvents != 1 {
				t.Fatalf("attempt %d NO_SHOW events=%d err=%v; want exactly 1", attempt, noShowEvents, err)
			}
		}
	})

	t.Run("no-show vs start", func(t *testing.T) {
		for attempt := 0; attempt < 10; attempt++ {
			customer := insertNoShowCustomer(t, db, "Concurrent Start")
			assigned := callNextNoShow(t, repo, ctx, database.DemoOperatorID, customer)
			var start = make(chan struct{})
			var wg sync.WaitGroup
			var noShowErr, startErr error
			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				_, noShowErr = repo.MarkNoShow(ctx, database.DemoOperatorID, assigned.ID)
			}()
			go func() {
				defer wg.Done()
				<-start
				_, startErr = repo.TransitionTicket(ctx, database.DemoOperatorID, assigned.ID, "start")
			}()
			close(start)
			wg.Wait()
			noShowWon := noShowErr == nil
			startWon := startErr == nil
			if noShowWon == startWon {
				t.Fatalf("attempt %d noShowErr=%v startErr=%v; want exactly one winner", attempt, noShowErr, startErr)
			}
			if !noShowWon && !errors.Is(noShowErr, ErrInvalidTransition) {
				t.Fatalf("attempt %d losing no-show=%v; want invalid transition", attempt, noShowErr)
			}
			if !startWon && !errors.Is(startErr, ErrInvalidTransition) {
				t.Fatalf("attempt %d losing start=%v; want invalid transition", attempt, startErr)
			}
			var status string
			var noShowAt, startedAt sql.NullTime
			if err := db.QueryRowContext(ctx, `SELECT status, no_show_at, started_at FROM tickets WHERE id=$1`, assigned.ID).Scan(&status, &noShowAt, &startedAt); err != nil {
				t.Fatalf("attempt %d read ticket: %v", attempt, err)
			}
			if noShowWon {
				if status != "NO_SHOW" || !noShowAt.Valid || startedAt.Valid {
					t.Fatalf("attempt %d no-show won persisted %s no_show_at=%v started_at=%v", attempt, status, noShowAt, startedAt)
				}
			} else {
				if status != "OPERATING" || noShowAt.Valid || !startedAt.Valid {
					t.Fatalf("attempt %d start won persisted %s no_show_at=%v started_at=%v", attempt, status, noShowAt, startedAt)
				}
				if _, err := repo.TransitionTicket(ctx, database.DemoOperatorID, assigned.ID, "complete"); err != nil {
					t.Fatalf("attempt %d clear operating: %v", attempt, err)
				}
			}
		}
	})
}
