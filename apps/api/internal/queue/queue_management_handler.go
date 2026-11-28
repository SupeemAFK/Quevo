package queue

import (
	"errors"
	"net/http"

	"example.com/quevo/apps/api/internal/auth"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type createQueueRequest struct {
	Name string `json:"name" binding:"required" example:"Priority queue"`
}

type updateQueueRequest struct {
	Name   string `json:"name" binding:"required" example:"Priority queue"`
	Active *bool  `json:"active" binding:"required" example:"true"`
}

type createCounterRequest struct {
	Name string `json:"name" binding:"required" example:"Counter 2"`
}

type updateCounterRequest struct {
	Name   string `json:"name" binding:"required" example:"Counter 2"`
	Active *bool  `json:"active" binding:"required" example:"true"`
}

type setCounterAssignmentsRequest struct {
	QueueIDs    []string `json:"queueIds" binding:"required"`
	OperatorIDs []string `json:"operatorIds" binding:"required"`
}

func registerQueueManagementRoutes(group *gin.RouterGroup, repository *Repository) {
	h := Handler{repository: repository}
	group.POST("/branches/:branchID/services/:serviceID/queues", h.createQueue)
	group.PATCH("/branches/:branchID/queues/:queueID", h.updateQueue)
	group.POST("/branches/:branchID/counters", h.createCounter)
	group.PATCH("/branches/:branchID/counters/:counterID", h.updateCounter)
	group.PUT("/branches/:branchID/counters/:counterID/assignments", h.setCounterAssignments)
	group.GET("/branches/:branchID/counters", h.listCounters)
}

func (h Handler) createQueue(c *gin.Context) {
	branchID, ok := parsePathUUID(c, "branchID")
	if !ok {
		return
	}
	serviceID, ok := parsePathUUID(c, "serviceID")
	if !ok {
		return
	}
	var req createQueueRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeQueueError(c, http.StatusBadRequest, "invalid_request", "Enter a queue name between 1 and 80 characters")
		return
	}
	actor, _ := auth.ActorFromContext(c)
	if err := h.repository.CreateQueue(c.Request.Context(), actor.ID, branchID, serviceID, req.Name); err != nil {
		queueManagementError(c, err)
		return
	}
	c.Status(http.StatusCreated)
}

func (h Handler) updateQueue(c *gin.Context) {
	branchID, ok := parsePathUUID(c, "branchID")
	if !ok {
		return
	}
	queueID, ok := parsePathUUID(c, "queueID")
	if !ok {
		return
	}
	var req updateQueueRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Active == nil {
		writeQueueError(c, http.StatusBadRequest, "invalid_request", "Review the queue name and active state")
		return
	}
	actor, _ := auth.ActorFromContext(c)
	if err := h.repository.UpdateQueue(c.Request.Context(), actor.ID, branchID, queueID, req.Name, *req.Active); err != nil {
		queueManagementError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h Handler) createCounter(c *gin.Context) {
	branchID, ok := parsePathUUID(c, "branchID")
	if !ok {
		return
	}
	var req createCounterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeQueueError(c, http.StatusBadRequest, "invalid_request", "Enter a counter name between 1 and 80 characters")
		return
	}
	actor, _ := auth.ActorFromContext(c)
	if err := h.repository.CreateCounter(c.Request.Context(), actor.ID, branchID, req.Name); err != nil {
		queueManagementError(c, err)
		return
	}
	c.Status(http.StatusCreated)
}

func (h Handler) updateCounter(c *gin.Context) {
	branchID, ok := parsePathUUID(c, "branchID")
	if !ok {
		return
	}
	counterID, ok := parsePathUUID(c, "counterID")
	if !ok {
		return
	}
	var req updateCounterRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Active == nil {
		writeQueueError(c, http.StatusBadRequest, "invalid_request", "Review the counter name and active state")
		return
	}
	actor, _ := auth.ActorFromContext(c)
	if err := h.repository.UpdateCounter(c.Request.Context(), actor.ID, branchID, counterID, req.Name, *req.Active); err != nil {
		queueManagementError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h Handler) setCounterAssignments(c *gin.Context) {
	branchID, ok := parsePathUUID(c, "branchID")
	if !ok {
		return
	}
	counterID, ok := parsePathUUID(c, "counterID")
	if !ok {
		return
	}
	var req setCounterAssignmentsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeQueueError(c, http.StatusBadRequest, "invalid_request", "Review queue and operator assignments")
		return
	}
	actor, _ := auth.ActorFromContext(c)
	if err := h.repository.SetCounterAssignments(c.Request.Context(), actor.ID, branchID, counterID, req.QueueIDs, req.OperatorIDs); err != nil {
		queueManagementError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h Handler) listCounters(c *gin.Context) {
	branchID, ok := parsePathUUID(c, "branchID")
	if !ok {
		return
	}
	actor, _ := auth.ActorFromContext(c)
	counters, err := h.repository.ListCounters(c.Request.Context(), actor.ID, branchID)
	if err != nil {
		queueManagementError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": counters})
}

func queueManagementError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrManagerForbidden):
		writeQueueError(c, http.StatusForbidden, "forbidden", "You do not have permission to manage this branch")
	case errors.Is(err, ErrInvalidInput):
		writeQueueError(c, http.StatusBadRequest, "invalid_request", "Review the name and branch-scoped assignments")
	case errors.Is(err, gorm.ErrRecordNotFound):
		writeQueueError(c, http.StatusNotFound, "resource_not_found", "The resource could not be found")
	default:
		writeQueueError(c, http.StatusInternalServerError, "internal_error", "The request could not be completed")
	}
}
