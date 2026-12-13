package queue

import (
	"context"
	"net/http"
	"time"

	"example.com/quevo/apps/api/internal/auth"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type BranchOperations struct {
	BusinessDate      string            `json:"businessDate" binding:"required"`
	Timezone          string            `json:"timezone" binding:"required"`
	EnabledCounters   int               `json:"enabledCounters" binding:"required"`
	AssignedOperators int               `json:"assignedOperators" binding:"required"`
	AlertCount        int               `json:"alertCount" binding:"required"`
	Queues            []QueueOperations `json:"queues" binding:"required" gorm:"-"`
	AsOf              time.Time         `json:"-"`
}

type QueueOperations struct {
	ID                   string `json:"id" binding:"required"`
	Name                 string `json:"name" binding:"required"`
	ServiceName          string `json:"serviceName" binding:"required"`
	Active               bool   `json:"active" binding:"required"`
	Paused               bool   `json:"paused" binding:"required"`
	Waiting              int    `json:"waiting" binding:"required"`
	LongestWaitSeconds   int    `json:"longestWaitSeconds" binding:"required"`
	Called               int    `json:"called" binding:"required"`
	InService            int    `json:"inService" binding:"required"`
	Completed            int    `json:"completed" binding:"required"`
	Cancelled            int    `json:"cancelled" binding:"required"`
	NoShow               int    `json:"noShow" binding:"required"`
	WaitThresholdMinutes int    `json:"waitThresholdMinutes" binding:"required"`
	WaitAlert            bool   `json:"waitAlert" binding:"required"`
}

func (r *Repository) BranchOperations(ctx context.Context, managerID, branchID string) (BranchOperations, error) {
	db := r.db.WithContext(ctx)
	var result BranchOperations
	err := db.Raw(`SELECT (now() AT TIME ZONE b.timezone)::date::text AS business_date, b.timezone, now() AS as_of,
		(SELECT count(*) FROM branch_counters c WHERE c.branch_id = b.id AND c.active) AS enabled_counters,
		(SELECT count(*) FROM (
			SELECT qo.operator_id FROM queue_operators qo
			JOIN service_queues q ON q.id = qo.queue_id AND q.active
			JOIN services s ON s.id = q.service_id AND s.active WHERE q.branch_id = b.id
			UNION
			SELECT co.operator_id FROM counter_operators co
			JOIN branch_counters c ON c.id = co.counter_id AND c.active
			JOIN counter_queues cq ON cq.counter_id = c.id
			JOIN service_queues q ON q.id = cq.queue_id AND q.active
			JOIN services s ON s.id = q.service_id AND s.active WHERE c.branch_id = b.id
			UNION
			SELECT os.operator_id FROM operator_services os
			JOIN service_queues q ON q.id = os.service_id AND q.active
			JOIN services s ON s.id = q.service_id AND s.active WHERE q.branch_id = b.id
		) assigned) AS assigned_operators
		FROM branches b
		JOIN branch_managers bm ON bm.branch_id = b.id AND bm.manager_id = ?
		JOIN users m ON m.id = bm.manager_id AND m.role = 'BRANCH_MANAGER'
		WHERE b.id = ?`, managerID, branchID).Scan(&result).Error
	if err != nil {
		return result, err
	}
	if result.BusinessDate == "" {
		return result, ErrManagerForbidden
	}
	result.Queues = []QueueOperations{}
	err = db.Raw(`WITH bounds AS (
		SELECT CAST(? AS date) AS day,
			CAST(? AS date)::timestamp AT TIME ZONE ? AS starts_at,
			(CAST(? AS date) + 1)::timestamp AT TIME ZONE ? AS ends_at,
			CAST(? AS timestamptz) AS as_of
	)
	SELECT q.id::text, q.name, s.name AS service_name, q.active AND s.active AS active, `+queuePausedSQL+` AS paused,
		q.wait_threshold_minutes, metrics.waiting,
		GREATEST(0, FLOOR(EXTRACT(EPOCH FROM (bounds.as_of - metrics.oldest))))::bigint AS longest_wait_seconds,
		COALESCE(bounds.as_of - metrics.oldest > make_interval(mins => q.wait_threshold_minutes), false) AS wait_alert,
		metrics.called, metrics.in_service, metrics.completed, metrics.cancelled, metrics.no_show
	FROM service_queues q
	JOIN services s ON s.id = q.service_id AND s.branch_id = q.branch_id
	CROSS JOIN bounds
	CROSS JOIN LATERAL (
		SELECT count(*) FILTER (WHERE t.status = 'WAITING') AS waiting,
			min(t.joined_at) FILTER (WHERE t.status = 'WAITING') AS oldest,
			count(*) FILTER (WHERE t.status = 'PENDING') AS called,
			count(*) FILTER (WHERE t.status = 'OPERATING') AS in_service,
			count(*) FILTER (WHERE t.status = 'COMPLETED') AS completed,
			count(*) FILTER (WHERE t.status = 'CANCELLED') AS cancelled,
			count(*) FILTER (WHERE t.status = 'NO_SHOW') AS no_show
		FROM tickets t
		WHERE t.branch_id = q.branch_id AND t.queue_id = q.id AND (
			(t.status = 'WAITING' AND t.business_date = bounds.day)
			OR t.status IN ('PENDING', 'OPERATING')
			OR (t.status = 'COMPLETED' AND t.completed_at >= bounds.starts_at AND t.completed_at < bounds.ends_at)
			OR (t.status = 'CANCELLED' AND t.cancelled_at >= bounds.starts_at AND t.cancelled_at < bounds.ends_at)
			OR (t.status = 'NO_SHOW' AND t.no_show_at >= bounds.starts_at AND t.no_show_at < bounds.ends_at)
		)
	) metrics
	WHERE q.branch_id = ? ORDER BY s.name, q.name, q.id`,
		result.BusinessDate, result.BusinessDate, result.Timezone, result.BusinessDate, result.Timezone,
		result.AsOf, branchID).Scan(&result.Queues).Error
	if err != nil {
		return result, err
	}
	for _, queue := range result.Queues {
		if queue.WaitAlert {
			result.AlertCount++
		}
	}
	return result, nil
}

type waitThresholdRequest struct {
	Minutes int `json:"minutes" binding:"required,min=1,max=1440"`
}

func (r *Repository) SetWaitThreshold(ctx context.Context, managerID, branchID, queueID string, minutes int) error {
	if minutes < 1 || minutes > 1440 {
		return ErrInvalidInput
	}
	if err := r.requireManagerBranch(ctx, managerID, branchID); err != nil {
		return err
	}
	update := r.db.WithContext(ctx).Exec(`UPDATE service_queues SET wait_threshold_minutes = ? WHERE id = ? AND branch_id = ?`, minutes, queueID, branchID)
	if update.Error != nil {
		return update.Error
	}
	if update.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// getBranchOperations godoc
// @Summary Get the current branch operations dashboard
// @Tags manager
// @ID getManagerBranchOperations
// @Produce json
// @Param branchId path string true "Branch ID" format(uuid)
// @Security BearerAuth
// @Success 200 {object} BranchOperations
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Router /manager/branches/{branchId}/operations [get]
func (h Handler) getBranchOperations(c *gin.Context) {
	branchID, ok := parsePathUUID(c, "branchID")
	if !ok {
		return
	}
	actor, _ := auth.ActorFromContext(c)
	result, err := h.repository.BranchOperations(c.Request.Context(), actor.ID, branchID)
	if err != nil {
		queueManagementError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// setWaitThreshold godoc
// @Summary Set the wait alert threshold for a queue
// @Tags manager
// @ID putManagerQueueWaitThreshold
// @Accept json
// @Param branchId path string true "Branch ID" format(uuid)
// @Param queueId path string true "Queue ID" format(uuid)
// @Param request body waitThresholdRequest true "Wait threshold in minutes"
// @Security BearerAuth
// @Success 204 "Updated"
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 404 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Router /manager/branches/{branchId}/queues/{queueId}/wait-threshold [put]
func (h Handler) setWaitThreshold(c *gin.Context) {
	branchID, ok := parsePathUUID(c, "branchID")
	if !ok {
		return
	}
	queueID, ok := parsePathUUID(c, "queueID")
	if !ok {
		return
	}
	var req waitThresholdRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10)
	if err := c.ShouldBindJSON(&req); err != nil {
		writeQueueError(c, http.StatusBadRequest, "invalid_request", "Use a wait threshold between 1 and 1440 minutes.")
		return
	}
	actor, _ := auth.ActorFromContext(c)
	if err := h.repository.SetWaitThreshold(c.Request.Context(), actor.ID, branchID, queueID, req.Minutes); err != nil {
		queueManagementError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
