package queue

import (
	"testing"
)

func TestQueueUpdateHubScopesAndCoalescesNotifications(t *testing.T) {
	hub := NewQueueUpdateHub()
	customerUpdates, unsubscribeCustomer := hub.Subscribe("customer-1", nil)
	defer unsubscribeCustomer()
	operatorUpdates, unsubscribeOperator := hub.Subscribe("", []string{"queue-1", "queue-2"})
	defer unsubscribeOperator()
	unrelatedUpdates, unsubscribeUnrelated := hub.Subscribe("customer-2", []string{"queue-3"})
	defer unsubscribeUnrelated()

	hub.publish(queueUpdateNotice{CustomerID: "customer-1", QueueID: "queue-1"})
	hub.publish(queueUpdateNotice{CustomerID: "customer-1", QueueID: "queue-1"})

	if got := len(customerUpdates); got != 1 {
		t.Fatalf("customer notifications = %d; want one coalesced notification", got)
	}
	if got := len(operatorUpdates); got != 1 {
		t.Fatalf("operator notifications = %d; want one coalesced notification", got)
	}
	if got := len(unrelatedUpdates); got != 0 {
		t.Fatalf("unrelated notifications = %d; want none", got)
	}
}

func TestQueueUpdateHubSubscriptionCanBeRemoved(t *testing.T) {
	hub := NewQueueUpdateHub()
	updates, unsubscribe := hub.Subscribe("customer-1", nil)
	unsubscribe()

	hub.publish(queueUpdateNotice{CustomerID: "customer-1", QueueID: "queue-1"})
	if got := len(updates); got != 0 {
		t.Fatalf("notifications after unsubscribe = %d; want none", got)
	}
	if got := len(hub.subscribers); got != 0 {
		t.Fatalf("active subscriptions = %d; want none", got)
	}
}
