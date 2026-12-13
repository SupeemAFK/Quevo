package queue

import (
	"errors"
	"net/http"
	"strings"

	"example.com/quevo/apps/api/internal/auth"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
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

type setQueueAssignmentsRequest struct {
	OperatorIDs []string `json:"operatorIds" binding:"required"`
}

func registerQueueManagementRoutes(group *gin.RouterGroup, repository *Repository) {
	h := Handler{repository: repository}
	group.POST("/branches/:branchID/services/:serviceID/queues", h.createQueue)
	group.PATCH("/branches/:branchID/queues/:queueID", h.updateQueue)
	group.PUT("/branches/:branchID/queues/:queueID/join-control", h.setQueueJoinControl)
	group.GET("/branches/:branchID/operations", h.getBranchOperations)
	group.PUT("/branches/:branchID/queues/:queueID/wait-threshold", h.setWaitThreshold)
	group.POST("/branches/:branchID/counters", h.createCounter)
	group.PATCH("/branches/:branchID/counters/:counterID", h.updateCounter)
	group.PUT("/branches/:branchID/counters/:counterID/assignments", h.setCounterAssignments)
	group.GET("/branches/:branchID/counters", h.listCounters)
	group.GET("/branches/:branchID/queues", h.listQueues)
	group.PUT("/branches/:branchID/queues/:queueID/assignments", h.setQueueAssignments)
	group.GET("/branches/:branchID/operators", h.listAssignableOperators)
}

// createQueue godoc
// @Summary Create a queue
// @Description Adds an active queue under a branch service. Queue names are unique per service (case-insensitive).
// @Tags manager
// @ID postManagerQueue
// @Accept json
// @Param branchId path string true "Branch ID" format(uuid)
// @Param serviceId path string true "Service ID" format(uuid)
// @Param request body createQueueRequest true "Queue name"
// @Security BearerAuth
// @Success 201 "Created"
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 404 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Router /manager/branches/{branchId}/services/{serviceId}/queues [post]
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

// updateQueue godoc
// @Summary Update a queue
// @Description Renames a queue and enables or disables it. Disabling blocks new joins without touching existing tickets.
// @Tags manager
// @ID patchManagerQueue
// @Accept json
// @Param branchId path string true "Branch ID" format(uuid)
// @Param queueId path string true "Queue ID" format(uuid)
// @Param request body updateQueueRequest true "Queue name and active state"
// @Security BearerAuth
// @Success 204 "Updated"
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 404 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Router /manager/branches/{branchId}/queues/{queueId} [patch]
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

// createCounter godoc
// @Summary Create a counter
// @Description Adds an active branch counter. Counter names are unique per branch (case-insensitive).
// @Tags manager
// @ID postManagerCounter
// @Accept json
// @Param branchId path string true "Branch ID" format(uuid)
// @Param request body createCounterRequest true "Counter name"
// @Security BearerAuth
// @Success 201 "Created"
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Router /manager/branches/{branchId}/counters [post]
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

// updateCounter godoc
// @Summary Update a counter
// @Description Renames a counter and enables or disables it. Disabling removes its processing grants without touching in-flight tickets.
// @Tags manager
// @ID patchManagerCounter
// @Accept json
// @Param branchId path string true "Branch ID" format(uuid)
// @Param counterId path string true "Counter ID" format(uuid)
// @Param request body updateCounterRequest true "Counter name and active state"
// @Security BearerAuth
// @Success 204 "Updated"
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 404 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Router /manager/branches/{branchId}/counters/{counterId} [patch]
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

// setCounterAssignments godoc
// @Summary Replace counter assignments
// @Description Atomically replaces a counter's queues and operators. Operators must belong to the branch; duplicate or cross-branch IDs are rejected.
// @Tags manager
// @ID putManagerCounterAssignments
// @Accept json
// @Param branchId path string true "Branch ID" format(uuid)
// @Param counterId path string true "Counter ID" format(uuid)
// @Param request body setCounterAssignmentsRequest true "Queue and operator assignments"
// @Security BearerAuth
// @Success 204 "Updated"
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 404 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Router /manager/branches/{branchId}/counters/{counterId}/assignments [put]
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

// listCounters godoc
// @Summary List branch counters
// @Description Returns counters with their queue and operator grants.
// @Tags manager
// @ID getManagerCounters
// @Param branchId path string true "Branch ID" format(uuid)
// @Security BearerAuth
// @Success 200 {object} ManagerCountersResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Router /manager/branches/{branchId}/counters [get]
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
	c.JSON(http.StatusOK, ManagerCountersResponse{Items: counters})
}

// listQueues godoc
// @Summary List branch queues
// @Description Returns queues scoped to a manager's branch, optionally filtered by serviceId, with operator grants.
// @Tags manager
// @ID getManagerQueues
// @Param branchId path string true "Branch ID" format(uuid)
// @Param serviceId query string false "Filter by service ID" format(uuid)
// @Security BearerAuth
// @Success 200 {object} ManagerQueuesResponse
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Router /manager/branches/{branchId}/queues [get]
func (h Handler) listQueues(c *gin.Context) {
	branchID, ok := parsePathUUID(c, "branchID")
	if !ok {
		return
	}
	serviceID := strings.TrimSpace(c.Query("serviceId"))
	if serviceID != "" {
		if _, err := uuid.Parse(serviceID); err != nil {
			writeQueueError(c, http.StatusBadRequest, "invalid_request", "A valid service ID is required")
			return
		}
	}
	actor, _ := auth.ActorFromContext(c)
	queues, err := h.repository.ListQueues(c.Request.Context(), actor.ID, branchID, serviceID)
	if err != nil {
		queueManagementError(c, err)
		return
	}
	c.JSON(http.StatusOK, ManagerQueuesResponse{Items: queues})
}

// setQueueAssignments godoc
// @Summary Replace queue operator assignments
// @Description Atomically replaces a queue's direct operator grants. Operators must belong to the branch; duplicate or cross-branch IDs are rejected. Revoking a grant never removes existing tickets.
// @Tags manager
// @ID putManagerQueueAssignments
// @Accept json
// @Param branchId path string true "Branch ID" format(uuid)
// @Param queueId path string true "Queue ID" format(uuid)
// @Param request body setQueueAssignmentsRequest true "Operator assignments"
// @Security BearerAuth
// @Success 204 "Updated"
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 404 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Router /manager/branches/{branchId}/queues/{queueId}/assignments [put]
func (h Handler) setQueueAssignments(c *gin.Context) {
	branchID, ok := parsePathUUID(c, "branchID")
	if !ok {
		return
	}
	queueID, ok := parsePathUUID(c, "queueID")
	if !ok {
		return
	}
	var req setQueueAssignmentsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeQueueError(c, http.StatusBadRequest, "invalid_request", "Review operator assignments")
		return
	}
	actor, _ := auth.ActorFromContext(c)
	if err := h.repository.SetQueueOperators(c.Request.Context(), actor.ID, branchID, queueID, req.OperatorIDs); err != nil {
		queueManagementError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// listAssignableOperators godoc
// @Summary List assignable operators
// @Description Returns operators in this branch that can be granted queue or counter assignments.
// @Tags manager
// @ID getManagerAssignableOperators
// @Param branchId path string true "Branch ID" format(uuid)
// @Security BearerAuth
// @Success 200 {object} ManagerOperatorsResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Router /manager/branches/{branchId}/operators [get]
func (h Handler) listAssignableOperators(c *gin.Context) {
	branchID, ok := parsePathUUID(c, "branchID")
	if !ok {
		return
	}
	actor, _ := auth.ActorFromContext(c)
	operators, err := h.repository.ListAssignableOperators(c.Request.Context(), actor.ID, branchID)
	if err != nil {
		queueManagementError(c, err)
		return
	}
	c.JSON(http.StatusOK, ManagerOperatorsResponse{Items: operators})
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
