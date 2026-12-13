//go:build integration

package queue

import (
	"errors"
	"testing"
	"time"

	"example.com/quevo/apps/api/internal/platform/database"
)

func TestQueueJoinControlAuthorizationContinuityAndResume(t *testing.T) {
	ctx, db, sqlDB := newSeededPostgresDB(t)
	if _, err := database.SeedDemo(ctx, db, database.SeedCredentials{CustomerPasswordHash: "customer-hash", OperatorPasswordHash: "operator-hash", ManagerPasswordHash: "manager-hash"}, nil); err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	branch, queue := database.DemoBranchID, database.DemoServiceID
	join := JoinQueueInput{CustomerID: database.DemoCustomerID, BranchID: branch, ServiceID: queue}
	if _, err := sqlDB.ExecContext(ctx, "UPDATE branches SET timezone = 'Asia/Bangkok' WHERE id = $1", branch); err != nil {
		t.Fatal(err)
	}
	first, err := repo.JoinQueue(ctx, join)
	if err != nil || first.TicketNumber != "1" {
		t.Fatalf("first join = %+v, err = %v", first, err)
	}
	if err := repo.SetQueueJoinControl(ctx, database.DemoCustomerID, branch, queue, true, "", ""); !errors.Is(err, ErrManagerForbidden) {
		t.Fatalf("customer pause = %v", err)
	}
	location, err := time.LoadLocation("Asia/Bangkok")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Hour).Truncate(time.Minute)
	if err := repo.SetQueueJoinControl(ctx, database.DemoManagerID, branch, queue, true, "Staff break", deadline.In(location).Format("2006-01-02T15:04")); err != nil {
		t.Fatal(err)
	}
	services, err := repo.ListAvailableServices(ctx, branch)
	if err != nil || len(services) != 1 || len(services[0].Queues) != 1 {
		t.Fatalf("discovery = %+v, err = %v", services, err)
	}
	paused := services[0].Queues[0]
	if !paused.Paused || paused.PauseReason != "Staff break" || paused.ResumeAt == nil || !paused.ResumeAt.Equal(deadline) {
		t.Fatalf("queue pause = %+v, want resume at %v", paused, deadline)
	}

	called, ok, err := repo.CallNext(ctx, CallNextInput{OperatorID: database.DemoOperatorID, BranchID: branch, ServiceID: queue})
	if err != nil || !ok || called.ID != first.ID {
		t.Fatalf("paused call next = %+v, found = %v, err = %v", called, ok, err)
	}
	for _, action := range []string{"start", "complete"} {
		if _, err := repo.TransitionTicket(ctx, database.DemoOperatorID, first.ID, action); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if _, err := repo.JoinQueue(ctx, join); !errors.Is(err, ErrQueuePaused) {
			t.Fatalf("paused join = %v", err)
		}
	}
	if _, err := sqlDB.ExecContext(ctx, `UPDATE service_queues
		SET paused_at=now()-interval '2h', resume_at=now()-interval '1h' WHERE id=$1`, queue); err != nil {
		t.Fatal(err)
	}
	second, err := repo.JoinQueue(ctx, join)
	if err != nil || second.TicketNumber != "2" {
		t.Fatalf("join after expiry = %+v, err = %v", second, err)
	}

	if _, err := repo.CancelCustomerTicket(ctx, database.DemoCustomerID, second.ID); err != nil {
		t.Fatal(err)
	}
	// Hold the updated queue row uncommitted. The joining transaction must
	// wait and then observe the committed pause, rather than allocate number 3.
	pauseTx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pauseTx.Rollback() })
	if _, err := pauseTx.ExecContext(ctx, `UPDATE service_queues SET paused_at=now(), resume_at=NULL WHERE id=$1`, queue); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := repo.JoinQueue(ctx, join)
		done <- err
	}()
	for deadline := time.Now().Add(5 * time.Second); ; {
		var blocked bool
		if err := sqlDB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%FOR SHARE OF s, q%')`).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("join did not wait for the queue pause lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := pauseTx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, ErrQueuePaused) {
		t.Fatalf("concurrent join = %v", err)
	}
	if err := repo.SetQueueJoinControl(ctx, database.DemoManagerID, branch, queue, false, "", ""); err != nil {
		t.Fatal(err)
	}
	third, err := repo.JoinQueue(ctx, join)
	if err != nil || third.TicketNumber != "3" {
		t.Fatalf("join after resume = %+v, err = %v", third, err)
	}
}
