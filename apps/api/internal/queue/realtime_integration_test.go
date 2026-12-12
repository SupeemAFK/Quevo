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
	recipientUpdates := recipientHub.Subscribe("", queueIDs, nil)
	defer recipientUpdates.unsubscribe()
	if _, err := repository.HandoffTicket(ctx, database.DemoOperatorID, ticket.ID, recipientID); err != nil {
		t.Fatalf("handoff ticket: %v", err)
	}
	handoffNotice := waitForNotice()
	if handoffNotice.CustomerID != database.DemoCustomerID || handoffNotice.QueueID != database.DemoServiceID || handoffNotice.TicketID != ticket.ID {
		t.Fatalf("handoff notification = %#v; want customer, queue, and ticket IDs", handoffNotice)
	}
	recipientHub.publish(handoffNotice)
	select {
	case <-recipientUpdates.updates:
	case <-time.After(time.Second):
		t.Fatal("authorized recipient queue did not receive the committed handoff update")
	}
	if notices := recipientUpdates.drain(); len(notices) != 1 || notices[0].TicketID != ticket.ID {
		t.Fatalf("handoff notices = %#v; want the transferred ticket", notices)
	}
	queueIDs, ticketIDs, err := repository.operatorQueueUpdateScopes(ctx, recipientID)
	if err != nil {
		t.Fatalf("resolve recipient's post-handoff scopes: %v", err)
	}
	recipientUpdates.updateScope(queueIDs, ticketIDs)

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
	ticketIDs, err = repository.listOperatorCurrentTicketIDs(ctx, recipientID)
	if err != nil {
		t.Fatalf("list recipient's current ticket IDs: %v", err)
	}
	if len(ticketIDs) != 1 || ticketIDs[0] != ticket.ID {
		t.Fatalf("assigned-only ticket scope = %v; want only %s", ticketIDs, ticket.ID)
	}

	// The stream subscribed while the operator still had a queue grant. If the
	// assigned ticket and an unrelated ticket change before it wakes, both
	// candidates must survive coalescing so authorization can keep only the
	// assigned ticket's update.
	currentTicketNotice := queueUpdateNotice{CustomerID: database.DemoCustomerID, QueueID: database.DemoServiceID, TicketID: ticket.ID}
	otherTicketNotice := queueUpdateNotice{CustomerID: uuid.NewString(), QueueID: database.DemoServiceID, TicketID: uuid.NewString()}
	recipientHub.publish(currentTicketNotice)
	recipientHub.publish(otherTicketNotice)
	select {
	case <-recipientUpdates.updates:
	case <-time.After(time.Second):
		t.Fatal("existing queue-wide subscription did not wake for pending ticket updates")
	}
	notices := recipientUpdates.drain()
	if len(notices) != 2 {
		t.Fatalf("pending notices after revocation = %#v; want own and unrelated tickets", notices)
	}
	queueIDs, ticketIDs, err = repository.operatorQueueUpdateScopes(ctx, recipientID)
	if err != nil {
		t.Fatalf("resolve scopes after grant revocation: %v", err)
	}
	recipientUpdates.updateScope(queueIDs, ticketIDs)
	allowedTickets := map[string]bool{}
	for _, notice := range notices {
		allowed, err := repository.operatorCanReceiveQueueUpdate(ctx, recipientID, notice, queueIDs, ticketIDs)
		if err != nil {
			t.Fatalf("revalidate notice for ticket %s: %v", notice.TicketID, err)
		}
		if allowed {
			allowedTickets[notice.TicketID] = true
		}
	}
	if !allowedTickets[ticket.ID] {
		t.Fatal("authorized assigned-ticket update was lost after queue grant revocation")
	}
	if allowedTickets[otherTicketNotice.TicketID] {
		t.Fatal("open stream remained authorized for another ticket after queue grant revocation")
	}

	if _, err := repository.TransitionTicket(ctx, recipientID, ticket.ID, "start"); err != nil {
		t.Fatalf("assigned-only operator starts current ticket: %v", err)
	}
	currentTicketNotice = waitForNotice()
	if currentTicketNotice.TicketID != ticket.ID {
		t.Fatalf("current ticket notification = %#v; want ticket %s", currentTicketNotice, ticket.ID)
	}
	recipientHub.publish(currentTicketNotice)
	select {
	case <-recipientUpdates.updates:
	case <-time.After(time.Second):
		t.Fatal("existing open stream did not receive the operator's assigned-ticket update")
	}
	notices = recipientUpdates.drain()
	if len(notices) != 1 || notices[0].TicketID != ticket.ID {
		t.Fatalf("active-ticket notices = %#v; want the assigned ticket", notices)
	}
	queueIDs, ticketIDs, err = repository.operatorQueueUpdateScopes(ctx, recipientID)
	if err != nil {
		t.Fatalf("resolve scopes for active assigned ticket: %v", err)
	}
	for _, notice := range notices {
		allowed, err := repository.operatorCanReceiveQueueUpdate(ctx, recipientID, notice, queueIDs, ticketIDs)
		if err != nil {
			t.Fatalf("revalidate assigned ticket scope: %v", err)
		}
		if !allowed {
			t.Fatal("open stream did not authorize the operator's own active ticket after queue grant revocation")
		}
	}

	if _, err := repository.TransitionTicket(ctx, recipientID, ticket.ID, "complete"); err != nil {
		t.Fatalf("assigned-only operator completes current ticket: %v", err)
	}
	completionNotice := waitForNotice()
	if completionNotice.TicketID != ticket.ID {
		t.Fatalf("completion notification = %#v; want ticket %s", completionNotice, ticket.ID)
	}
	recipientHub.publish(completionNotice)
	select {
	case <-recipientUpdates.updates:
	case <-time.After(time.Second):
		t.Fatal("open stream did not receive the assigned ticket's final completion update")
	}
	notices = recipientUpdates.drain()
	if len(notices) != 1 || notices[0].TicketID != ticket.ID {
		t.Fatalf("completion notices = %#v; want the assigned ticket", notices)
	}
	queueIDs, ticketIDs, err = repository.operatorQueueUpdateScopes(ctx, recipientID)
	if err != nil {
		t.Fatalf("resolve scopes after ticket completion: %v", err)
	}
	for _, notice := range notices {
		allowed, err := repository.operatorCanReceiveQueueUpdate(ctx, recipientID, notice, queueIDs, ticketIDs)
		if err != nil {
			t.Fatalf("revalidate completed ticket scope: %v", err)
		}
		if !allowed {
			t.Fatal("open stream dropped the assigned operator's final completion update")
		}
	}
}
