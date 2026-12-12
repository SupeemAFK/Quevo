package queue

import (
	"encoding/json"
	"errors"
	"net/http"

	"example.com/quevo/apps/api/internal/auth"
	"github.com/gin-gonic/gin"
)

type ManagedBranchesResponse struct {
	Items []ManagedBranch `json:"items" binding:"required"`
}

type ManagedServicesResponse struct {
	Items []ManagedService `json:"items" binding:"required"`
}

type CreateManagedServiceRequest struct {
	Name string `json:"name" binding:"required" example:"Account Opening"`
}

type UpdateManagedServiceRequest struct {
	// Name is optional; omit it to keep the current service name.
	// When present it must be a non-blank string of 1-80 runes after trimming.
	Name *string `json:"name" minLength:"1" maxLength:"80" example:"Account Opening"`
	// Active is required and must not be null.
	Active *bool `json:"active" binding:"required" example:"true"`
}

// UnmarshalJSON rejects explicit nulls so the accepted body matches the generated contract.
func (r *UpdateManagedServiceRequest) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if raw, ok := fields["name"]; ok {
		if string(raw) == "null" {
			return errors.New("name must not be null")
		}
		var name string
		if err := json.Unmarshal(raw, &name); err != nil {
			return err
		}
		r.Name = &name
	}
	if raw, ok := fields["active"]; ok {
		if string(raw) == "null" {
			return errors.New("active must not be null")
		}
		var active bool
		if err := json.Unmarshal(raw, &active); err != nil {
			return err
		}
		r.Active = &active
	}
	return nil
}

func registerManagerRoutes(routes *gin.RouterGroup, service *auth.Service, repository *Repository) {
	h := Handler{repository: repository}
	group := routes.Group("/manager")
	group.Use(auth.RequireSession(service), auth.RequireRoles(auth.RoleBranchManager))
	group.GET("/branches", h.listManagedBranches)
	group.GET("/branches/:branchID/services", h.listManagedServices)
	group.POST("/branches/:branchID/services", h.createManagedService)
	group.PATCH("/branches/:branchID/services/:serviceID", h.updateManagedService)
	group.GET("/branches/:branchID/services/:serviceID/summary", h.getServiceSummary)
	group.GET("/branches/:branchID/services/:serviceID/feedback", h.getServiceFeedback)
	group.GET("/branches/:branchID/services/:serviceID/request-form", h.getServiceRequestForm)
	group.PUT("/branches/:branchID/services/:serviceID/request-form", h.saveServiceRequestForm)
	group.GET("/tickets/:ticketID/history", h.getManagerTicketHistory)
	group.GET("/branches/:branchID/history-tickets", h.listHistoryTickets)
	registerQueueManagementRoutes(group, repository)
}

// listManagedBranches godoc
// @Summary List branches assigned to the manager
// @Tags manager
// @ID getManagerBranches
// @Produce json
// @Security BearerAuth
// @Success 200 {object} ManagedBranchesResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} auth.ErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Failure 503 {object} auth.ErrorResponse
// @Router /manager/branches [get]
func (h Handler) listManagedBranches(c *gin.Context) {
	if h.repository == nil {
		writeQueueError(c, http.StatusServiceUnavailable, "service_unavailable", "Service catalog management is temporarily unavailable")
		return
	}
	actor, _ := auth.ActorFromContext(c)
	branches, err := h.repository.ListManagedBranches(c.Request.Context(), actor.ID)
	if err != nil {
		catalogError(c, err)
		return
	}
	c.JSON(http.StatusOK, ManagedBranchesResponse{Items: branches})
}

// listManagedServices godoc
// @Summary List a branch service catalog
// @Description Returns every service in a branch assigned to the manager, including disabled services.
// @Tags manager
// @ID getManagerServices
// @Produce json
// @Param branchId path string true "Branch ID" format(uuid)
// @Security BearerAuth
// @Success 200 {object} ManagedServicesResponse
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Failure 503 {object} auth.ErrorResponse
// @Router /manager/branches/{branchId}/services [get]
func (h Handler) listManagedServices(c *gin.Context) {
	if h.repository == nil {
		writeQueueError(c, http.StatusServiceUnavailable, "service_unavailable", "Service catalog management is temporarily unavailable")
		return
	}
	branchID, ok := parsePathUUID(c, "branchID")
	if !ok {
		return
	}
	actor, _ := auth.ActorFromContext(c)
	services, err := h.repository.ListManagedServices(c.Request.Context(), actor.ID, branchID)
	if err != nil {
		catalogError(c, err)
		return
	}
	c.JSON(http.StatusOK, ManagedServicesResponse{Items: services})
}

// createManagedService godoc
// @Summary Create a branch service
// @Description Creates an active service in a branch assigned to the manager.
// @Tags manager
// @ID postManagerService
// @Accept json
// @Produce json
// @Param branchId path string true "Branch ID" format(uuid)
// @Param request body CreateManagedServiceRequest true "Service name"
// @Security BearerAuth
// @Success 201 {object} ManagedService
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 409 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Failure 503 {object} auth.ErrorResponse
// @Router /manager/branches/{branchId}/services [post]
func (h Handler) createManagedService(c *gin.Context) {
	if h.repository == nil {
		writeQueueError(c, http.StatusServiceUnavailable, "service_unavailable", "Service catalog management is temporarily unavailable")
		return
	}
	branchID, ok := parsePathUUID(c, "branchID")
	if !ok {
		return
	}
	var request CreateManagedServiceRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		writeQueueError(c, http.StatusBadRequest, "invalid_request", "Enter a service name")
		return
	}
	actor, _ := auth.ActorFromContext(c)
	service, err := h.repository.CreateManagedService(c.Request.Context(), actor.ID, branchID, request.Name)
	if err != nil {
		catalogError(c, err)
		return
	}
	c.JSON(http.StatusCreated, service)
}

// updateManagedService godoc
// @Summary Update a branch service
// @Description Renames a service or changes its active state. The service must belong to a branch assigned to the manager.
// @Tags manager
// @ID patchManagerService
// @Accept json
// @Produce json
// @Param branchId path string true "Branch ID" format(uuid)
// @Param serviceId path string true "Service ID" format(uuid)
// @Param request body UpdateManagedServiceRequest true "Service name and active state"
// @Security BearerAuth
// @Success 204 "No Content"
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 404 {object} QueueErrorResponse
// @Failure 409 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Failure 503 {object} auth.ErrorResponse
// @Router /manager/branches/{branchId}/services/{serviceId} [patch]
func (h Handler) updateManagedService(c *gin.Context) {
	if h.repository == nil {
		writeQueueError(c, http.StatusServiceUnavailable, "service_unavailable", "Service catalog management is temporarily unavailable")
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
	var request UpdateManagedServiceRequest
	if err := c.ShouldBindJSON(&request); err != nil || request.Active == nil {
		writeQueueError(c, http.StatusBadRequest, "invalid_request", "Review the service name and active state")
		return
	}
	if request.Name != nil {
		if name, ok := normalizeServiceName(*request.Name); !ok {
			writeQueueError(c, http.StatusBadRequest, "invalid_request", "Enter a service name between 1 and 80 characters")
			return
		} else {
			request.Name = &name
		}
	}
	actor, _ := auth.ActorFromContext(c)
	if _, err := h.repository.UpdateManagedService(c.Request.Context(), actor.ID, branchID, serviceID, request.Name, *request.Active); err != nil {
		catalogError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func catalogError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrManagerForbidden):
		writeQueueError(c, http.StatusForbidden, "forbidden", "You do not have permission to manage this branch")
	case errors.Is(err, ErrInvalidServiceName):
		writeQueueError(c, http.StatusBadRequest, "invalid_request", "Enter a service name between 1 and 80 characters")
	case errors.Is(err, ErrDuplicateService):
		writeQueueError(c, http.StatusConflict, "duplicate_resource", "A service with that name already exists in this branch")
	case errors.Is(err, ErrServiceNotFound):
		writeQueueError(c, http.StatusNotFound, "service_not_found", "The service could not be found")
	default:
		writeQueueError(c, http.StatusInternalServerError, "internal_error", "The request could not be completed")
	}
}
