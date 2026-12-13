package queue

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"example.com/quevo/apps/api/internal/auth"
	"github.com/gin-gonic/gin"
)

var (
	ErrFeedbackAlreadySubmitted = errors.New("feedback has already been submitted")
	ErrFeedbackUnavailable      = errors.New("this ticket is not eligible for feedback")
)

const feedbackWindowSQL = `t.completed_at + make_interval(secs => ?) > statement_timestamp()`

const feedbackStateSQL = `CASE WHEN t.status = 'COMPLETED' THEN
	CASE WHEN EXISTS (SELECT 1 FROM ticket_feedback tf WHERE tf.ticket_id = t.id) THEN 'submitted'
		WHEN ` + feedbackWindowSQL + ` THEN 'eligible' ELSE 'closed' END
	ELSE '' END`

type submitTicketFeedbackRequest struct {
	Rating  int    `json:"rating" binding:"required,min=1,max=5"`
	Comment string `json:"comment,omitempty"`
}

type ServiceFeedback struct {
	ResponseCount  int64    `json:"responseCount" binding:"required"`
	AverageRating  *float64 `json:"averageRating,omitempty"`
	RecentComments []string `json:"recentComments" binding:"required"`
}

func (r *Repository) SubmitTicketFeedback(ctx context.Context, customerID, ticketID string, rating int, comment string) error {
	comment = strings.TrimSpace(comment)
	if rating < 1 || rating > 5 || utf8.RuneCountInString(comment) > 500 || strings.ContainsRune(comment, 0) {
		return ErrInvalidInput
	}
	db := r.db.WithContext(ctx)
	insert := db.Exec(`INSERT INTO ticket_feedback (ticket_id, customer_id, rating, comment)
		SELECT t.id, t.customer_id, ?, ? FROM tickets t
		WHERE t.id = ? AND t.customer_id = ? AND t.status = 'COMPLETED' AND `+feedbackWindowSQL+`
		ON CONFLICT (ticket_id) DO NOTHING`, rating, comment, ticketID, customerID, r.settings.FeedbackWindow.Seconds())
	if insert.Error != nil {
		return insert.Error
	}
	if insert.RowsAffected == 1 {
		return nil
	}
	// Read again so a concurrently committed submission is visible.
	var state string
	err := db.Raw(`SELECT `+feedbackStateSQL+` FROM tickets t WHERE t.id = ? AND t.customer_id = ?`,
		r.settings.FeedbackWindow.Seconds(), ticketID, customerID).Row().Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrTicketNotFound
	}
	if err != nil {
		return err
	}
	if state == "submitted" {
		return ErrFeedbackAlreadySubmitted
	}
	return ErrFeedbackUnavailable
}

func (r *Repository) ServiceFeedback(ctx context.Context, managerID, branchID, serviceID string) (ServiceFeedback, error) {
	if err := r.requireManagerBranch(ctx, managerID, branchID); err != nil {
		return ServiceFeedback{}, err
	}
	var result ServiceFeedback
	var comments []byte
	err := r.db.WithContext(ctx).Raw(`WITH responses AS (
		SELECT f.rating, f.comment, f.created_at, f.ticket_id FROM ticket_feedback f
		JOIN tickets t ON t.id = f.ticket_id WHERE t.branch_id = ? AND t.service_id = ?
	), stats AS (
		SELECT count(*) AS response_count, avg(rating) AS average_rating FROM responses
	), latest AS (
		SELECT comment, created_at, ticket_id FROM responses WHERE comment <> ''
		ORDER BY created_at DESC, ticket_id DESC LIMIT 10
	)
	SELECT stats.response_count, stats.average_rating,
		(SELECT COALESCE(json_agg(comment ORDER BY created_at DESC, ticket_id DESC), '[]'::json) FROM latest)
	FROM stats, services s WHERE s.branch_id = ? AND s.id = ?`, branchID, serviceID, branchID, serviceID).
		Row().Scan(&result.ResponseCount, &result.AverageRating, &comments)
	if errors.Is(err, sql.ErrNoRows) {
		return result, ErrServiceNotFound
	}
	if err != nil {
		return result, err
	}
	err = json.Unmarshal(comments, &result.RecentComments)
	return result, err
}

// submitTicketFeedback godoc
// @Summary Submit post-service feedback for my completed ticket
// @Tags tickets
// @ID postCustomerTicketFeedback
// @Accept json
// @Param ticketId path string true "Ticket ID" format(uuid)
// @Param request body submitTicketFeedbackRequest true "Rating and optional comment"
// @Security BearerAuth
// @Success 204 "Submitted"
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} auth.ErrorResponse
// @Failure 404 {object} QueueErrorResponse
// @Failure 409 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Failure 503 {object} auth.ErrorResponse
// @Router /tickets/{ticketId}/feedback [post]
func (h Handler) submitTicketFeedback(c *gin.Context) {
	if h.repository == nil {
		writeQueueError(c, http.StatusServiceUnavailable, "service_unavailable", "Feedback is temporarily unavailable.")
		return
	}
	ticketID, ok := parsePathUUID(c, "ticketID")
	if !ok {
		return
	}
	var req submitTicketFeedbackRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
	if err := c.ShouldBindJSON(&req); err != nil {
		writeQueueError(c, http.StatusBadRequest, "invalid_request", "Choose a rating from 1 to 5.")
		return
	}
	actor, _ := auth.ActorFromContext(c)
	err := h.repository.SubmitTicketFeedback(c.Request.Context(), actor.ID, ticketID, req.Rating, req.Comment)
	switch {
	case err == nil:
		c.Status(http.StatusNoContent)
	case errors.Is(err, ErrInvalidInput):
		writeQueueError(c, http.StatusBadRequest, "invalid_request", "Choose a rating from 1 to 5 and use at most 500 characters for your comment.")
	case errors.Is(err, ErrTicketNotFound):
		writeQueueError(c, http.StatusNotFound, "ticket_not_found", "The ticket could not be found.")
	case errors.Is(err, ErrFeedbackAlreadySubmitted):
		writeQueueError(c, http.StatusConflict, "feedback_already_submitted", "Feedback has already been submitted for this ticket.")
	case errors.Is(err, ErrFeedbackUnavailable):
		writeQueueError(c, http.StatusConflict, "feedback_unavailable", "Feedback is closed for this ticket.")
	default:
		writeQueueError(c, http.StatusInternalServerError, "internal_error", "Could not submit feedback. Please try again.")
	}
}

// getServiceFeedback godoc
// @Summary Get private service feedback aggregates and recent comments
// @Tags manager
// @ID getManagerServiceFeedback
// @Produce json
// @Param branchId path string true "Branch ID" format(uuid)
// @Param serviceId path string true "Service ID" format(uuid)
// @Security BearerAuth
// @Success 200 {object} ServiceFeedback
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 404 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Router /manager/branches/{branchId}/services/{serviceId}/feedback [get]
func (h Handler) getServiceFeedback(c *gin.Context) {
	branchID, ok := parsePathUUID(c, "branchID")
	if !ok {
		return
	}
	serviceID, ok := parsePathUUID(c, "serviceID")
	if !ok {
		return
	}
	actor, _ := auth.ActorFromContext(c)
	result, err := h.repository.ServiceFeedback(c.Request.Context(), actor.ID, branchID, serviceID)
	if err != nil {
		catalogError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}
