//go:build integration

package queue

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"example.com/quevo/apps/api/internal/platform/database"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestTicketHandoffPublishesScopedQueueUpdatePostgres(t *testing.T) {
	ctx, gormDB, sqlDB, databaseURL := newSeededPostgresDBWithURL(t)
	listener, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect PostgreSQL notification listener: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close(context.Background()) })

	recipientID := uuid.NewString()
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO users (id, role, display_name, email, password_hash)
		VALUES ($1, 'OPERATOR', 'Handoff recipient', $2, 'test-password-hash')`, recipientID, recipientID+"@quevo.local"); err != nil {
		t.Fatalf("insert recipient operator: %v", err)
	}
	if _, err := sqlDB.ExecContext(ctx, `INSERT INTO operator_services (operator_id, service_id)
		VALUES ($1, $2)`, recipientID, database.DemoServiceID); err != nil {
		t.Fatalf("authorize recipient operator: %v", err)
	}

	repository := NewRepository(gormDB)
	ticket, err := repository.JoinQueue(ctx, JoinQueueInput{
		CustomerID: database.DemoCustomerID,
		BranchID:   database.DemoBranchID,
		ServiceID:  database.DemoServiceID,
	})
	if err != nil {
		t.Fatalf("join queue: %v", err)
	}
	if _, found, err := repository.CallNext(ctx, CallNextInput{
		OperatorID: database.DemoOperatorID,
		BranchID:   database.DemoBranchID,
		ServiceID:  database.DemoServiceID,
	}); err != nil || !found {
		t.Fatalf("call next: found %v, err %v", found, err)
	}
	// Ignore the JoinQueue and CallNext notifications so the next notification
	// read is unambiguously the handoff being asserted below.
	if _, err := listener.Exec(ctx, "LISTEN "+queueUpdatesChannel); err != nil {
		t.Fatalf("listen for queue updates after setup: %v", err)
	}

	waitForNotice := func() queueUpdateNotice {
		t.Helper()
		notificationContext, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		notification, err := listener.WaitForNotification(notificationContext)
		if err != nil {
			t.Fatalf("wait for queue update notification: %v", err)
		}
		var notice queueUpdateNotice
		if err := json.Unmarshal([]byte(notification.Payload), &notice); err != nil {
			t.Fatalf("decode queue update notification: %v", err)
		}
		return notice
	}

	queues, err := repository.ListOperatorQueues(ctx, recipientID)
	if err != nil {
		t.Fatalf("list recipient queues before handoff: %v", err)
	}
	queueIDs, hasAssignedOnlyQueue := operatorQueueUpdateScope(queues)
	if hasAssignedOnlyQueue || len(queueIDs) != 1 || queueIDs[0] != database.DemoServiceID {
		t.Fatalf("recipient queue scope = %v, assigned-only=%v; want authorized queue %s", queueIDs, hasAssignedOnlyQueue, database.DemoServiceID)
	}

	recipientHub := NewQueueUpdateHub()
	recipientUpdates, unsubscribeRecipient := recipientHub.Subscribe("", queueIDs, nil)
	defer unsubscribeRecipient()
	if _, err := repository.HandoffTicket(ctx, database.DemoOperatorID, ticket.ID, recipientID); err != nil {
		t.Fatalf("handoff ticket: %v", err)
	}
	handoffNotice := waitForNotice()
	if handoffNotice.CustomerID != database.DemoCustomerID || handoffNotice.QueueID != database.DemoServiceID || handoffNotice.TicketID != ticket.ID {
		t.Fatalf("handoff notification = %#v; want customer, queue, and ticket IDs", handoffNotice)
	}
	recipientHub.publish(handoffNotice)
	select {
	case <-recipientUpdates:
	case <-time.After(time.Second):
		t.Fatal("authorized recipient queue did not receive the committed handoff update")
	}

	if _, err := sqlDB.ExecContext(ctx, `DELETE FROM operator_services WHERE operator_id = $1 AND service_id = $2`, recipientID, database.DemoServiceID); err != nil {
		t.Fatalf("revoke recipient's queue grant: %v", err)
	}
	queues, err = repository.ListOperatorQueues(ctx, recipientID)
	if err != nil {
		t.Fatalf("list recipient assigned-only queue: %v", err)
	}
	queueIDs, hasAssignedOnlyQueue = operatorQueueUpdateScope(queues)
	if len(queueIDs) != 0 || !hasAssignedOnlyQueue {
		t.Fatalf("assigned-only queue scope = %v, assigned-only=%v; want no queue-wide scope", queueIDs, hasAssignedOnlyQueue)
	}
	ticketIDs, err := repository.listOperatorCurrentTicketIDs(ctx, recipientID)
	if err != nil {
		t.Fatalf("list recipient's current ticket IDs: %v", err)
	}
	if len(ticketIDs) != 1 || ticketIDs[0] != ticket.ID {
		t.Fatalf("assigned-only ticket scope = %v; want only %s", ticketIDs, ticket.ID)
	}

	// The stream subscribed while the operator still had a queue grant. Keep
	// using that same open subscription after revocation and verify delivery is
	// re-authorized against the latest grants for each notification.
	otherTicketNotice := queueUpdateNotice{CustomerID: "other-customer", QueueID: database.DemoServiceID, TicketID: "other-ticket"}
	recipientHub.publish(otherTicketNotice)
	select {
	case notice := <-recipientUpdates:
		allowed, err := repository.operatorCanReceiveQueueUpdate(ctx, recipientID, notice)
		if err != nil {
			t.Fatalf("revalidate revoked queue scope: %v", err)
		}
		if allowed {
			t.Fatal("open stream remained authorized for another ticket after queue grant revocation")
		}
	case <-time.After(time.Second):
		t.Fatal("existing queue-wide subscription did not receive the simulated stale-scope update")
	}

	if _, err := repository.TransitionTicket(ctx, recipientID, ticket.ID, "start"); err != nil {
		t.Fatalf("assigned-only operator starts current ticket: %v", err)
	}
	currentTicketNotice := waitForNotice()
	if currentTicketNotice.TicketID != ticket.ID {
		t.Fatalf("current ticket notification = %#v; want ticket %s", currentTicketNotice, ticket.ID)
	}
	recipientHub.publish(currentTicketNotice)
	select {
	case notice := <-recipientUpdates:
		allowed, err := repository.operatorCanReceiveQueueUpdate(ctx, recipientID, notice)
		if err != nil {
			t.Fatalf("revalidate assigned ticket scope: %v", err)
		}
		if !allowed {
			t.Fatal("open stream did not authorize the operator's own active ticket after queue grant revocation")
		}
	case <-time.After(time.Second):
		t.Fatal("existing open stream did not receive the operator's assigned-ticket update")
	}
}
