package queue

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"example.com/quevo/apps/api/internal/auth"
	"github.com/gin-gonic/gin"
)

type ServiceSummary struct {
	Completed             int64    `json:"completed" binding:"required"`
	Skipped               int64    `json:"skipped" binding:"required"`
	Cancelled             int64    `json:"cancelled" binding:"required"`
	NoShow                int64    `json:"noShow" binding:"required"`
	AverageWaitSeconds    *float64 `json:"averageWaitSeconds,omitempty"`
	AverageServiceSeconds *float64 `json:"averageServiceSeconds,omitempty"`
}

func (r *Repository) ServiceSummary(ctx context.Context, managerID, branchID, serviceID string, from, to time.Time) (ServiceSummary, error) {
	if err := r.requireManagerBranch(ctx, managerID, branchID); err != nil {
		return ServiceSummary{}, err
	}
	var allowed bool
	if err := r.db.WithContext(ctx).Raw(`SELECT EXISTS (SELECT 1 FROM services WHERE id = ? AND branch_id = ?)`, serviceID, branchID).Row().Scan(&allowed); err != nil {
		return ServiceSummary{}, err
	}
	if !allowed {
		return ServiceSummary{}, ErrServiceNotFound
	}
	var result ServiceSummary
	err := r.db.WithContext(ctx).Raw(`SELECT
		count(*) FILTER (WHERE status = 'COMPLETED' AND completed_at >= ? AND completed_at < ?) AS completed,
		count(*) FILTER (WHERE status = 'SKIPPED' AND skipped_at >= ? AND skipped_at < ?) AS skipped,
		count(*) FILTER (WHERE status = 'CANCELLED' AND cancelled_at >= ? AND cancelled_at < ?) AS cancelled,
		count(*) FILTER (WHERE status = 'NO_SHOW' AND no_show_at >= ? AND no_show_at < ?) AS no_show,
		avg(EXTRACT(EPOCH FROM (called_at - joined_at))) FILTER (WHERE called_at >= ? AND called_at < ?) AS average_wait_seconds,
		avg(EXTRACT(EPOCH FROM (completed_at - started_at))) FILTER (WHERE completed_at >= ? AND completed_at < ? AND status = 'COMPLETED') AS average_service_seconds
		FROM tickets WHERE branch_id = ? AND service_id = ?`,
		from, to, from, to, from, to, from, to, from, to, from, to, branchID, serviceID).Scan(&result).Error
	if err != nil {
		return ServiceSummary{}, fmt.Errorf("summarize service queue: %w", err)
	}
	return result, nil
}

// managerGetSummary returns branch-scoped service outcomes for a date range.
// @Summary Get service summary
// @Tags manager
// @Produce json
// @ID getManagerServiceSummary
// @Param branchId path string true "Branch ID" format(uuid)
// @Param serviceId path string true "Service ID" format(uuid)
// @Param from query string true "Start UTC date" format(date)
// @Param to query string true "End UTC date" format(date)
// @Security BearerAuth
// @Success 200 {object} ServiceSummary
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 404 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Failure 503 {object} auth.ErrorResponse
// @Router /manager/branches/{branchId}/services/{serviceId}/summary [get]
func (h Handler) getServiceSummary(c *gin.Context) {
	if h.repository == nil {
		writeQueueError(c, http.StatusServiceUnavailable, "service_unavailable", "Service summaries are temporarily unavailable")
		return
	}
	branchID, ok := parsePathUUID(c, "branchID")
	if !ok {
		return
	}
	serviceID, ok := parsePathUUID(c, "serviceID")
	if !ok {
		return
	}
	fromValue, toValue := strings.TrimSpace(c.Query("from")), strings.TrimSpace(c.Query("to"))
	fromDate, fromErr := time.Parse("2006-01-02", fromValue)
	toDate, toErr := time.Parse("2006-01-02", toValue)
	if fromErr != nil || toErr != nil || toDate.Before(fromDate) || toDate.Sub(fromDate) > 365*24*time.Hour {
		writeQueueError(c, http.StatusBadRequest, "invalid_request", "A valid UTC date range of at most 366 days is required")
		return
	}
	actor, _ := auth.ActorFromContext(c)
	toExclusive := toDate.AddDate(0, 0, 1)
	result, err := h.repository.ServiceSummary(c.Request.Context(), actor.ID, branchID, serviceID, fromDate.UTC(), toExclusive.UTC())
	if err != nil {
		catalogError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}
