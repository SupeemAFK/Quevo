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
	CustomerID string `json:"customerId"`
	QueueID    string `json:"queueId"`
	TicketID   string `json:"ticketId"`
}

type queueUpdateSubscription struct {
	customerID string
	queueIDs   map[string]struct{}
	ticketIDs  map[string]struct{}
	updates    chan queueUpdateNotice
}

// QueueUpdateHub fans committed PostgreSQL notifications out to authorized
// SSE subscribers in this API instance. PostgreSQL provides cross-instance
// delivery, so requests routed to different Cloud Run instances stay in sync.
type QueueUpdateHub struct {
	mu          sync.RWMutex
	nextID      uint64
	subscribers map[uint64]queueUpdateSubscription
}

func NewQueueUpdateHub() *QueueUpdateHub {
	return &QueueUpdateHub{subscribers: make(map[uint64]queueUpdateSubscription)}
}

func (h *QueueUpdateHub) Subscribe(customerID string, queueIDs, ticketIDs []string) (<-chan queueUpdateNotice, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.nextID++
	id := h.nextID
	queueSet := make(map[string]struct{}, len(queueIDs))
	for _, queueID := range queueIDs {
		queueSet[queueID] = struct{}{}
	}
	ticketSet := make(map[string]struct{}, len(ticketIDs))
	for _, ticketID := range ticketIDs {
		ticketSet[ticketID] = struct{}{}
	}
	updates := make(chan queueUpdateNotice, 1)
	h.subscribers[id] = queueUpdateSubscription{
		customerID: customerID,
		queueIDs:   queueSet,
		ticketIDs:  ticketSet,
		updates:    updates,
	}
	return updates, func() {
		h.mu.Lock()
		delete(h.subscribers, id)
		h.mu.Unlock()
	}
}

func (h *QueueUpdateHub) publish(notice queueUpdateNotice) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, subscriber := range h.subscribers {
		_, queueMatch := subscriber.queueIDs[notice.QueueID]
		_, ticketMatch := subscriber.ticketIDs[notice.TicketID]
		if subscriber.customerID == notice.CustomerID || queueMatch || ticketMatch {
			select {
			case subscriber.updates <- notice:
			default:
				// Keep the newest hint; clients refetch the authoritative snapshot.
				select {
				case <-subscriber.updates:
				default:
				}
				select {
				case subscriber.updates <- notice:
				default:
				}
			}
		}
	}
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
				if notice.CustomerID == "" || notice.QueueID == "" {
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
	customerID := ""
	var queueIDs, ticketIDs []string
	switch actor.Role {
	case auth.RoleCustomer:
		customerID = actor.ID
	case auth.RoleOperator:
		queues, err := h.repository.ListOperatorQueues(c.Request.Context(), actor.ID)
		if err != nil {
			writeQueueError(c, http.StatusInternalServerError, "internal_error", "The request could not be completed")
			return
		}
		var hasAssignedOnlyQueue bool
		queueIDs, hasAssignedOnlyQueue = operatorQueueUpdateScope(queues)
		if hasAssignedOnlyQueue {
			ticketIDs, err = h.repository.listOperatorCurrentTicketIDs(c.Request.Context(), actor.ID)
			if err != nil {
				writeQueueError(c, http.StatusInternalServerError, "internal_error", "The request could not be completed")
				return
			}
		}
	default:
		writeQueueError(c, http.StatusForbidden, "forbidden", "This role cannot subscribe to queue updates")
		return
	}

	updates, unsubscribe := h.eventHub.Subscribe(customerID, queueIDs, ticketIDs)
	defer unsubscribe()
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
		case notice := <-updates:
			if actor.Role == auth.RoleOperator {
				allowed, err := h.repository.operatorCanReceiveQueueUpdate(c.Request.Context(), actor.ID, notice)
				if err != nil {
					// Fail closed and let EventSource reconnect with a freshly resolved scope.
					zap.L().Warn("closing queue update stream after authorization check failed", zap.Error(err))
					return false
				}
				if !allowed {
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
