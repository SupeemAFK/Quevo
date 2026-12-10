package queue

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"example.com/quevo/apps/api/internal/auth"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type TicketEvent struct {
	ID         string    `json:"id" binding:"required"`
	FromStatus *string   `json:"fromStatus,omitempty"`
	ToStatus   string    `json:"toStatus" binding:"required"`
	ActorID    *string   `json:"actorId,omitempty"`
	OccurredAt time.Time `json:"occurredAt" binding:"required"`
}

type TicketHistoryPage struct {
	Items []TicketEvent `json:"items" binding:"required"`
	Total int64         `json:"total"`
}

type HistoryTicket struct {
	ID           string `json:"id" binding:"required"`
	TicketNumber string `json:"ticketNumber" binding:"required"`
	ServiceName  string `json:"serviceName" binding:"required"`
	QueueName    string `json:"queueName" binding:"required"`
	BusinessDate string `json:"businessDate" binding:"required"`
}

type HistoryTicketsPage struct {
	Items   []HistoryTicket `json:"items" binding:"required"`
	HasMore bool            `json:"hasMore"`
}

func (r *Repository) TicketHistory(ctx context.Context, actorID, ticketID string, limit, offset int) (TicketHistoryPage, error) {
	page := TicketHistoryPage{Items: []TicketEvent{}}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var allowed bool
		err := tx.Raw(`SELECT EXISTS (
			SELECT 1 FROM tickets t
			JOIN service_queues q ON q.id = t.queue_id AND q.branch_id = t.branch_id
			JOIN users u ON u.id = ?
			WHERE t.id = ? AND (
				(u.role = 'BRANCH_MANAGER' AND EXISTS (
					SELECT 1 FROM branch_managers bm WHERE bm.branch_id = t.branch_id AND bm.manager_id = u.id
				)) OR `+OperatorQueueAuthSQL+`
				OR (u.role = 'OPERATOR' AND t.assigned_operator_id = u.id AND t.status IN ('PENDING', 'OPERATING'))
			))`, actorID, ticketID).Row().Scan(&allowed)
		if err != nil {
			return fmt.Errorf("check ticket history access: %w", err)
		}
		if !allowed {
			return ErrQueueUnauthorized
		}
		if err := tx.Table("ticket_events").Where("ticket_id = ?", ticketID).Count(&page.Total).Error; err != nil {
			return fmt.Errorf("count ticket events: %w", err)
		}
		if err := tx.Table("ticket_events").
			Select("id::text AS id, from_status, to_status, actor_id::text AS actor_id, occurred_at").
			Where("ticket_id = ?", ticketID).Order("occurred_at, id").
			Limit(limit).Offset(offset).Scan(&page.Items).Error; err != nil {
			return fmt.Errorf("read ticket history: %w", err)
		}
		return nil
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	return page, err
}

func (r *Repository) ListHistoryTickets(ctx context.Context, managerID, branchID string, limit, offset int) (HistoryTicketsPage, error) {
	page := HistoryTicketsPage{Items: []HistoryTicket{}}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := NewRepository(tx).requireManagerBranch(ctx, managerID, branchID); err != nil {
			return err
		}
		if err := tx.Raw(`SELECT t.id::text AS id, t.ticket_number, s.name AS service_name, q.name AS queue_name,
			to_char(t.business_date, 'YYYY-MM-DD') AS business_date
			FROM tickets t JOIN services s ON s.id = t.service_id
			JOIN service_queues q ON q.id = t.queue_id
			WHERE t.branch_id = ? ORDER BY t.joined_at DESC, t.id LIMIT ? OFFSET ?`,
			branchID, limit+1, offset).Scan(&page.Items).Error; err != nil {
			return fmt.Errorf("list branch history tickets: %w", err)
		}
		page.HasMore = len(page.Items) > limit
		if page.HasMore {
			page.Items = page.Items[:limit]
		}
		return nil
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	return page, err
}

// @Summary Get a managed branch ticket's status history
// @Tags manager
// @ID getManagerTicketHistory
// @Produce json
// @Param ticketId path string true "Ticket ID" format(uuid)
// @Param limit query int false "Maximum events" default(50)
// @Param offset query int false "Events to skip" default(0)
// @Security BearerAuth
// @Success 200 {object} TicketHistoryPage
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Failure 503 {object} auth.ErrorResponse
// @Router /manager/tickets/{ticketId}/history [get]
func (h Handler) getManagerTicketHistory(c *gin.Context) {
	h.getTicketHistory(c)
}

// @Summary Get an authorized queue ticket's status history
// @Tags operator
// @ID getOperatorTicketHistory
// @Produce json
// @Param ticketId path string true "Ticket ID" format(uuid)
// @Param limit query int false "Maximum events" default(50)
// @Param offset query int false "Events to skip" default(0)
// @Security BearerAuth
// @Success 200 {object} TicketHistoryPage
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Failure 503 {object} auth.ErrorResponse
// @Router /operator/tickets/{ticketId}/history [get]
func (h Handler) getOperatorTicketHistory(c *gin.Context) {
	h.getTicketHistory(c)
}

func (h Handler) getTicketHistory(c *gin.Context) {
	if h.repository == nil {
		writeQueueError(c, http.StatusServiceUnavailable, "service_unavailable", "Ticket history is temporarily unavailable")
		return
	}
	ticketID, ok := parsePathUUID(c, "ticketID")
	if !ok {
		return
	}
	limit, offset, ok := historyPagination(c)
	if !ok {
		return
	}
	actor, _ := auth.ActorFromContext(c)
	page, err := h.repository.TicketHistory(c.Request.Context(), actor.ID, ticketID, limit, offset)
	if err != nil {
		operatorError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

// @Summary List tickets in an assigned branch for history lookup
// @Tags manager
// @ID getManagerHistoryTickets
// @Produce json
// @Param branchId path string true "Branch ID" format(uuid)
// @Param limit query int false "Maximum tickets" default(50)
// @Param offset query int false "Tickets to skip" default(0)
// @Security BearerAuth
// @Success 200 {object} HistoryTicketsPage
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Failure 503 {object} auth.ErrorResponse
// @Router /manager/branches/{branchId}/history-tickets [get]
func (h Handler) listHistoryTickets(c *gin.Context) {
	if h.repository == nil {
		writeQueueError(c, http.StatusServiceUnavailable, "service_unavailable", "Ticket history is temporarily unavailable")
		return
	}
	branchID, ok := parsePathUUID(c, "branchID")
	if !ok {
		return
	}
	limit, offset, ok := historyPagination(c)
	if !ok {
		return
	}
	actor, _ := auth.ActorFromContext(c)
	page, err := h.repository.ListHistoryTickets(c.Request.Context(), actor.ID, branchID, limit, offset)
	if err != nil {
		catalogError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

func historyPagination(c *gin.Context) (int, int, bool) {
	limit, limitErr := strconv.Atoi(c.DefaultQuery("limit", "50"))
	offset, offsetErr := strconv.Atoi(c.DefaultQuery("offset", "0"))
	if limitErr != nil || offsetErr != nil || limit < 1 || limit > 100 || offset < 0 {
		writeQueueError(c, http.StatusBadRequest, "invalid_request", "Invalid history pagination")
		return 0, 0, false
	}
	return limit, offset, true
}
