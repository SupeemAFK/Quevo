package queue

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"example.com/quevo/apps/api/internal/auth"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const queuePausedSQL = `(q.paused_at IS NOT NULL AND (q.resume_at IS NULL OR q.resume_at > now()))`
const queuePauseColumns = queuePausedSQL + ` AS paused,
	CASE WHEN ` + queuePausedSQL + ` THEN q.resume_at END AS resume_at,
	CASE WHEN ` + queuePausedSQL + ` THEN q.pause_reason ELSE '' END AS pause_reason`

type QueuePause struct {
	Paused      bool       `json:"paused,omitempty"`
	ResumeAt    *time.Time `json:"resumeAt,omitempty"`
	PauseReason string     `json:"pauseReason,omitempty"`
}

type queueJoinControlRequest struct {
	Paused        *bool  `json:"paused" binding:"required"`
	Reason        string `json:"reason,omitempty"`
	ResumeLocalAt string `json:"resumeLocalAt,omitempty" example:"2026-12-11T15:30"`
}

func (r *Repository) SetQueueJoinControl(ctx context.Context, managerID, branchID, queueID string, paused bool, reason, resumeLocalAt string) error {
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > 200 || (!paused && (reason != "" || resumeLocalAt != "")) {
		return ErrInvalidInput
	}
	if resumeLocalAt != "" {
		const layout = "2006-01-02T15:04"
		parsed, err := time.Parse(layout, resumeLocalAt)
		if err != nil || parsed.Format(layout) != resumeLocalAt {
			return ErrInvalidInput
		}
	}
	if err := r.requireManagerBranch(ctx, managerID, branchID); err != nil {
		return err
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var deadline *time.Time
		var valid bool
		if err := tx.Raw(`SELECT d.resume_at,
			d.resume_at IS NULL OR (
				d.resume_at > now() AND d.resume_at AT TIME ZONE b.timezone = CAST(NULLIF(?, '') AS timestamp)
			)
			FROM service_queues q JOIN branches b ON b.id = q.branch_id
			CROSS JOIN LATERAL (SELECT CAST(NULLIF(?, '') AS timestamp) AT TIME ZONE b.timezone AS resume_at) d
			WHERE q.branch_id = ? AND q.id = ? FOR UPDATE OF q`, resumeLocalAt, resumeLocalAt, branchID, queueID).Row().Scan(&deadline, &valid); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return gorm.ErrRecordNotFound
			}
			return err
		}
		if !valid {
			return ErrInvalidInput
		}
		return tx.Exec(`UPDATE service_queues SET paused_at = CASE WHEN ? THEN now() END,
			resume_at = ?, pause_reason = ? WHERE branch_id = ? AND id = ?`,
			paused, deadline, reason, branchID, queueID).Error
	})
}

// setQueueJoinControl godoc
// @Summary Pause or resume joins on a queue
// @Tags manager
// @ID putManagerQueueJoinControl
// @Accept json
// @Param branchId path string true "Branch ID" format(uuid)
// @Param queueId path string true "Queue ID" format(uuid)
// @Param request body queueJoinControlRequest true "Pause state and optional branch-local resume time"
// @Security BearerAuth
// @Success 204 "Updated"
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 404 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Router /manager/branches/{branchId}/queues/{queueId}/join-control [put]
func (h Handler) setQueueJoinControl(c *gin.Context) {
	branchID, ok := parsePathUUID(c, "branchID")
	if !ok {
		return
	}
	queueID, ok := parsePathUUID(c, "queueID")
	if !ok {
		return
	}
	var req queueJoinControlRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10)
	if err := c.ShouldBindJSON(&req); err != nil || req.Paused == nil {
		writeQueueError(c, http.StatusBadRequest, "invalid_request", "Provide the requested pause state.")
		return
	}
	actor, _ := auth.ActorFromContext(c)
	err := h.repository.SetQueueJoinControl(c.Request.Context(), actor.ID, branchID, queueID, *req.Paused, req.Reason, req.ResumeLocalAt)
	if errors.Is(err, ErrInvalidInput) {
		writeQueueError(c, http.StatusBadRequest, "invalid_request", "Use a future time in the branch timezone and a reason of up to 200 characters.")
		return
	}
	if err != nil {
		queueManagementError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
