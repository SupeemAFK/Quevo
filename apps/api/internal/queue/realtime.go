package queue

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"example.com/quevo/apps/api/internal/auth"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"go.uber.org/zap"
)

const queueUpdatesChannel = "quevo_queue_updates"

type queueUpdateNotice struct {
	CustomerID         string `json:"customerId"`
	QueueID            string `json:"queueId"`
	TicketID           string `json:"ticketId"`
	AssignedOperatorID string `json:"assignedOperatorId"`
}

type queueUpdateSubscription struct {
	customerID string
	operatorID string
	queueIDs   map[string]struct{}
	ticketIDs  map[string]struct{}
	updates    chan struct{}
	pending    map[string]queueUpdateNotice
}

type queueUpdateSubscriptionHandle struct {
	updates     <-chan struct{}
	drain       func() []queueUpdateNotice
	updateScope func(queueIDs, ticketIDs []string)
	unsubscribe func()
}

// QueueUpdateHub fans committed PostgreSQL notifications out to authorized
// SSE subscribers in this API instance. PostgreSQL provides cross-instance
// delivery, so requests routed to different Cloud Run instances stay in sync.
type QueueUpdateHub struct {
	mu          sync.Mutex
	nextID      uint64
	subscribers map[uint64]*queueUpdateSubscription
}

func NewQueueUpdateHub() *QueueUpdateHub {
	return &QueueUpdateHub{subscribers: make(map[uint64]*queueUpdateSubscription)}
}

func (h *QueueUpdateHub) Subscribe(customerID, operatorID string, queueIDs, ticketIDs []string) queueUpdateSubscriptionHandle {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.nextID++
	id := h.nextID
	updates := make(chan struct{}, 1)
	h.subscribers[id] = &queueUpdateSubscription{
		customerID: customerID,
		operatorID: operatorID,
		queueIDs:   stringSet(queueIDs),
		ticketIDs:  stringSet(ticketIDs),
		updates:    updates,
		pending:    make(map[string]queueUpdateNotice),
	}
	return queueUpdateSubscriptionHandle{
		updates: updates,
		drain: func() []queueUpdateNotice {
			h.mu.Lock()
			defer h.mu.Unlock()
			current := h.subscribers[id]
			if current == nil || len(current.pending) == 0 {
				return nil
			}
			notices := make([]queueUpdateNotice, 0, len(current.pending))
			for _, notice := range current.pending {
				notices = append(notices, notice)
			}
			clear(current.pending)
			return notices
		},
		updateScope: func(queueIDs, ticketIDs []string) {
			h.mu.Lock()
			defer h.mu.Unlock()
			if current := h.subscribers[id]; current != nil {
				current.queueIDs = stringSet(queueIDs)
				current.ticketIDs = stringSet(ticketIDs)
			}
		},
		unsubscribe: func() {
			h.mu.Lock()
			delete(h.subscribers, id)
			h.mu.Unlock()
		},
	}
}

func (h *QueueUpdateHub) publish(notice queueUpdateNotice) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, subscriber := range h.subscribers {
		_, queueMatch := subscriber.queueIDs[notice.QueueID]
		_, ticketMatch := subscriber.ticketIDs[notice.TicketID]
		key := ""
		switch {
		case subscriber.customerID != "" && subscriber.customerID == notice.CustomerID:
			key = "customer"
		case ticketMatch, subscriber.operatorID != "" && subscriber.operatorID == notice.AssignedOperatorID:
			// The notification's assignee also covers tickets assigned since the last scope refresh.
			// Keep these updates separate from queue-wide hints until delivery authorization.
			key = "ticket:" + notice.TicketID
		case queueMatch:
			// One queue hint is enough to refresh the queue snapshot.
			key = "queue:" + notice.QueueID
		}
		if key != "" {
			subscriber.pending[key] = notice
			select {
			case subscriber.updates <- struct{}{}:
			default:
				// A wakeup is already queued; drain() retains independent candidates.
			}
		}
	}
}

func stringSet(values []string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		set[value] = struct{}{}
	}
	return set
}

func (h *QueueUpdateHub) Run(ctx context.Context, databaseURL string, logger *zap.Logger) {
	backoff := time.Second
	for ctx.Err() == nil {
		connection, err := pgx.Connect(ctx, databaseURL)
		if err == nil {
			_, err = connection.Exec(ctx, "LISTEN "+queueUpdatesChannel)
		}
		if err == nil {
			logger.Info("queue update listener connected")
			backoff = time.Second
			for ctx.Err() == nil {
				var notification *pgconn.Notification
				notification, err = connection.WaitForNotification(ctx)
				if err != nil {
					break
				}
				var notice queueUpdateNotice
				if err := json.Unmarshal([]byte(notification.Payload), &notice); err != nil {
					logger.Warn("discarding malformed queue update notification", zap.Error(err))
					continue
				}
				if notice.CustomerID == "" || notice.QueueID == "" || notice.TicketID == "" {
					logger.Warn("discarding incomplete queue update notification")
					continue
				}
				h.publish(notice)
			}
		}
		if connection != nil {
			closeContext, cancel := context.WithTimeout(context.Background(), time.Second)
			_ = connection.Close(closeContext)
			cancel()
		}
		if ctx.Err() != nil {
			return
		}
		logger.Warn("queue update listener disconnected; retrying", zap.Error(err), zap.Duration("retryIn", backoff))
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

// StreamQueueUpdates streams authorized queue-change hints. Clients fetch the
// normal ticket or queue endpoint to read the latest state.
//
// @Summary Subscribe to live queue updates
// @Tags queue
// @Produce text/event-stream
// @Security BearerAuth
// @Success 200 {string} string "Server-sent queue update events"
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 503 {object} QueueErrorResponse
// @Router /events/queue [get]
func (h Handler) streamQueueUpdates(c *gin.Context) {
	if h.repository == nil || h.eventHub == nil {
		writeQueueError(c, http.StatusServiceUnavailable, "service_unavailable", "Queue updates are temporarily unavailable")
		return
	}
	actor, ok := auth.ActorFromContext(c)
	if !ok {
		writeQueueError(c, http.StatusUnauthorized, "unauthorized", "Authentication is required")
		return
	}
	var customerID, operatorID string
	var queueIDs, ticketIDs []string
	switch actor.Role {
	case auth.RoleCustomer:
		customerID = actor.ID
	case auth.RoleOperator:
		operatorID = actor.ID
		var err error
		queueIDs, ticketIDs, err = h.repository.operatorQueueUpdateScopes(c.Request.Context(), operatorID)
		if err != nil {
			writeQueueError(c, http.StatusInternalServerError, "internal_error", "The request could not be completed")
			return
		}
	default:
		writeQueueError(c, http.StatusForbidden, "forbidden", "This role cannot subscribe to queue updates")
		return
	}

	subscription := h.eventHub.Subscribe(customerID, operatorID, queueIDs, ticketIDs)
	defer subscription.unsubscribe()
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache, no-transform")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	// Reopen the stream before the API server's two-minute write deadline. The
	// browser's EventSource reconnects automatically and the web client refetches.
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	rotation := time.NewTimer(90 * time.Second)
	defer rotation.Stop()
	connected := false
	c.Stream(func(w io.Writer) bool {
		if !connected {
			connected = true
			c.SSEvent("queue.connected", struct{}{})
			return true
		}
		select {
		case <-c.Request.Context().Done():
			return false
		case <-rotation.C:
			return false
		case <-heartbeat.C:
			_, _ = io.WriteString(w, ": keepalive\n\n")
			return true
		case <-subscription.updates:
			notices := subscription.drain()
			if len(notices) == 0 {
				return true
			}
			if actor.Role == auth.RoleOperator {
				queueIDs, ticketIDs, err := h.repository.operatorQueueUpdateScopes(c.Request.Context(), operatorID)
				if err != nil {
					// Fail closed and let EventSource reconnect with a freshly resolved scope.
					zap.L().Warn("closing queue update stream after authorization check failed", zap.Error(err))
					return false
				}
				subscription.updateScope(queueIDs, ticketIDs)
				allowedAny := false
				for _, notice := range notices {
					allowed, err := h.repository.operatorCanReceiveQueueUpdate(c.Request.Context(), operatorID, notice, queueIDs, ticketIDs)
					if err != nil {
						zap.L().Warn("closing queue update stream after authorization check failed", zap.Error(err))
						return false
					}
					allowedAny = allowedAny || allowed
				}
				if !allowedAny {
					return true
				}
			}
			c.SSEvent("queue.updated", struct{}{})
			return true
		}
	})
}

func operatorQueueUpdateScope(queues []OperatorQueue) (queueIDs []string, hasAssignedOnlyQueue bool) {
	queueIDs = make([]string, 0, len(queues))
	for _, queue := range queues {
		if queue.AssignedOnly {
			hasAssignedOnlyQueue = true
			continue
		}
		queueIDs = append(queueIDs, queue.QueueID)
	}
	return queueIDs, hasAssignedOnlyQueue
}
