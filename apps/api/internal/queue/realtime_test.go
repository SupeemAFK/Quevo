package queue

import (
	"testing"
)

func TestQueueUpdateHubScopesAndCoalescesNotifications(t *testing.T) {
	hub := NewQueueUpdateHub()
	customerUpdates := hub.Subscribe("customer-1", "", nil, nil)
	defer customerUpdates.unsubscribe()
	operatorUpdates := hub.Subscribe("", "operator-1", []string{"queue-1", "queue-2"}, nil)
	defer operatorUpdates.unsubscribe()
	assignedOnlyUpdates := hub.Subscribe("", "operator-2", nil, []string{"ticket-1"})
	defer assignedOnlyUpdates.unsubscribe()
	unrelatedUpdates := hub.Subscribe("customer-2", "", []string{"queue-3"}, nil)
	defer unrelatedUpdates.unsubscribe()

	hub.publish(queueUpdateNotice{CustomerID: "customer-1", QueueID: "queue-1", TicketID: "ticket-2"})
	hub.publish(queueUpdateNotice{CustomerID: "customer-1", QueueID: "queue-1", TicketID: "ticket-2"})

	if got := len(customerUpdates.updates); got != 1 {
		t.Fatalf("customer notifications = %d; want one coalesced notification", got)
	}
	if got := len(operatorUpdates.updates); got != 1 {
		t.Fatalf("operator notifications = %d; want one coalesced notification", got)
	}
	if got := len(unrelatedUpdates.updates); got != 0 {
		t.Fatalf("unrelated notifications = %d; want none", got)
	}
	if got := len(assignedOnlyUpdates.updates); got != 0 {
		t.Fatalf("assigned-only notifications for another ticket = %d; want none", got)
	}

	hub.publish(queueUpdateNotice{CustomerID: "customer-2", QueueID: "queue-3", TicketID: "ticket-1"})
	if got := len(assignedOnlyUpdates.updates); got != 1 {
		t.Fatalf("assigned-only notifications for its ticket = %d; want one", got)
	}
}

func TestQueueUpdateHubPreservesAssignedTicketAlongsideQueueHint(t *testing.T) {
	hub := NewQueueUpdateHub()
	subscription := hub.Subscribe("", "operator-1", []string{"queue-1"}, []string{"ticket-1"})
	defer subscription.unsubscribe()

	// Model an assigned-ticket update followed by an unrelated update in the
	// same queue before the stream handler wakes and revalidates authorization.
	hub.publish(queueUpdateNotice{CustomerID: "customer-1", QueueID: "queue-1", TicketID: "ticket-1"})
	hub.publish(queueUpdateNotice{CustomerID: "customer-2", QueueID: "queue-1", TicketID: "ticket-2"})

	if got := len(subscription.updates); got != 1 {
		t.Fatalf("pending wakeups = %d; want one coalesced wakeup", got)
	}
	notices := subscription.drain()
	if len(notices) != 2 {
		t.Fatalf("pending notices = %d; want assigned-ticket and queue hints preserved", len(notices))
	}
	seen := map[string]bool{}
	for _, notice := range notices {
		seen[notice.TicketID] = true
	}
	if !seen["ticket-1"] || !seen["ticket-2"] {
		t.Fatalf("pending ticket IDs = %v; want ticket-1 and ticket-2", seen)
	}
}

func TestQueueUpdateHubRoutesNewAssignmentToItsOperator(t *testing.T) {
	hub := NewQueueUpdateHub()
	recipient := hub.Subscribe("", "recipient", nil, nil)
	defer recipient.unsubscribe()
	other := hub.Subscribe("", "other", nil, nil)
	defer other.unsubscribe()

	notice := queueUpdateNotice{
		CustomerID: "customer-1", QueueID: "queue-1", TicketID: "ticket-1",
		AssignedOperatorID: "recipient",
	}
	hub.publish(notice)

	select {
	case <-recipient.updates:
	default:
		t.Fatal("new assignee was not notified before their subscription scope refreshed")
	}
	if notices := recipient.drain(); len(notices) != 1 || notices[0] != notice {
		t.Fatalf("recipient notices = %#v; want the new assignment", notices)
	}
	select {
	case <-other.updates:
		t.Fatal("unrelated operator was notified of the new assignment")
	default:
	}
}

func TestQueueUpdateHubSubscriptionCanBeRemoved(t *testing.T) {
	hub := NewQueueUpdateHub()
	subscription := hub.Subscribe("customer-1", "", nil, nil)
	subscription.unsubscribe()

	hub.publish(queueUpdateNotice{CustomerID: "customer-1", QueueID: "queue-1"})
	if got := len(subscription.updates); got != 0 {
		t.Fatalf("notifications after unsubscribe = %d; want none", got)
	}
	if got := len(hub.subscribers); got != 0 {
		t.Fatalf("active subscriptions = %d; want none", got)
	}
}

func TestOperatorQueueUpdateScopeExcludesAssignedOnlyQueues(t *testing.T) {
	queueIDs, hasAssignedOnlyQueue := operatorQueueUpdateScope([]OperatorQueue{
		{QueueID: "granted-queue"},
		{QueueID: "assigned-only-queue", AssignedOnly: true, HasCurrentTicket: true},
	})
	if len(queueIDs) != 1 || queueIDs[0] != "granted-queue" {
		t.Fatalf("queue subscription IDs = %v; want only granted-queue", queueIDs)
	}
	if !hasAssignedOnlyQueue {
		t.Fatal("assigned-only queue flag = false; want true")
	}
}
