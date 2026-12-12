package queue

import (
	"testing"
)

func TestQueueUpdateHubScopesAndCoalescesNotifications(t *testing.T) {
	hub := NewQueueUpdateHub()
	customerUpdates, unsubscribeCustomer := hub.Subscribe("customer-1", nil, nil)
	defer unsubscribeCustomer()
	operatorUpdates, unsubscribeOperator := hub.Subscribe("", []string{"queue-1", "queue-2"}, nil)
	defer unsubscribeOperator()
	assignedOnlyUpdates, unsubscribeAssignedOnly := hub.Subscribe("", nil, []string{"ticket-1"})
	defer unsubscribeAssignedOnly()
	unrelatedUpdates, unsubscribeUnrelated := hub.Subscribe("customer-2", []string{"queue-3"}, nil)
	defer unsubscribeUnrelated()

	hub.publish(queueUpdateNotice{CustomerID: "customer-1", QueueID: "queue-1", TicketID: "ticket-2"})
	hub.publish(queueUpdateNotice{CustomerID: "customer-1", QueueID: "queue-1", TicketID: "ticket-2"})

	if got := len(customerUpdates); got != 1 {
		t.Fatalf("customer notifications = %d; want one coalesced notification", got)
	}
	if got := len(operatorUpdates); got != 1 {
		t.Fatalf("operator notifications = %d; want one coalesced notification", got)
	}
	if got := len(unrelatedUpdates); got != 0 {
		t.Fatalf("unrelated notifications = %d; want none", got)
	}
	if got := len(assignedOnlyUpdates); got != 0 {
		t.Fatalf("assigned-only notifications for another ticket = %d; want none", got)
	}

	hub.publish(queueUpdateNotice{CustomerID: "customer-2", QueueID: "queue-3", TicketID: "ticket-1"})
	if got := len(assignedOnlyUpdates); got != 1 {
		t.Fatalf("assigned-only notifications for its ticket = %d; want one", got)
	}
}

func TestQueueUpdateHubSubscriptionCanBeRemoved(t *testing.T) {
	hub := NewQueueUpdateHub()
	updates, unsubscribe := hub.Subscribe("customer-1", nil, nil)
	unsubscribe()

	hub.publish(queueUpdateNotice{CustomerID: "customer-1", QueueID: "queue-1"})
	if got := len(updates); got != 0 {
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
