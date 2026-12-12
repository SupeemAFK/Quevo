package queue

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"example.com/quevo/apps/api/internal/auth"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type ServiceQueueResponse struct {
	ID   string `json:"id" binding:"required" example:"10000000-0000-4000-8000-000000000002"`
	Name string `json:"name" binding:"required" example:"Main queue"`
	QueuePause
}

type ServiceResponse struct {
	ID               string                 `json:"id" binding:"required" example:"10000000-0000-4000-8000-000000000002"`
	BranchID         string                 `json:"branchId" binding:"required" example:"10000000-0000-4000-8000-000000000001"`
	BranchName       string                 `json:"branchName" binding:"required" example:"Quevo Demo Branch"`
	Name             string                 `json:"name" binding:"required" example:"General Service"`
	Queues           []ServiceQueueResponse `json:"queues" binding:"required"`
	RequestFields    []ServiceRequestField  `json:"requestFields,omitempty"`
	DocumentGuidance string                 `json:"documentGuidance,omitempty"`
}

type ServicesResponse struct {
	Items []ServiceResponse `json:"items" binding:"required"`
}

type CustomerTicketsResponse struct {
	Items []TicketResponse `json:"items" binding:"required"`
}

type QueueProgress struct {
	CurrentBusinessDate  bool   `json:"currentBusinessDate" binding:"required"`
	Position             int64  `json:"position" binding:"required"`
	EstimateAvailable    bool   `json:"estimateAvailable" binding:"required"`
	EstimatedWaitMinutes *int64 `json:"estimatedWaitMinutes,omitempty"`
}

type TicketResponse struct {
	ID             string                 `json:"id" binding:"required" example:"d6d26a41-5c50-4ca9-b4f7-e82d7558da79"`
	BranchID       string                 `json:"branchId" binding:"required" example:"10000000-0000-4000-8000-000000000001"`
	BranchName     string                 `json:"branchName" binding:"required" example:"Quevo Demo Branch"`
	ServiceID      string                 `json:"serviceId" binding:"required" example:"10000000-0000-4000-8000-000000000002"`
	ServiceName    string                 `json:"serviceName" binding:"required" example:"General Service"`
	QueueID        string                 `json:"queueId" binding:"required" example:"10000000-0000-4000-8000-000000000002"`
	QueueName      string                 `json:"queueName" binding:"required" example:"Main queue"`
	BusinessDate   string                 `json:"businessDate" binding:"required" example:"2026-11-07"`
	TicketNumber   string                 `json:"ticketNumber" binding:"required" example:"1"`
	Status         string                 `json:"status" binding:"required" example:"WAITING"`
	RequestAnswers []ServiceRequestAnswer `json:"requestAnswers,omitempty"`
	QueueProgress  *QueueProgress         `json:"queueProgress,omitempty"`
	FeedbackState  string                 `json:"feedbackState,omitempty" enums:"eligible,submitted,closed"`
	JoinedAt       time.Time              `json:"joinedAt" binding:"required" example:"2026-11-07T12:00:00Z"`
}

type QueueErrorResponse struct {
	Code      string `json:"code" binding:"required" example:"active_ticket_exists"`
	Message   string `json:"message" binding:"required" example:"You already have an active ticket. Wait until it is completed, skipped, cancelled, or marked as a no-show before joining another service."`
	RequestID string `json:"requestId" binding:"required" example:"0e85b5d4-fdda-48fd-a026-45128b73afc3"`
}

type Handler struct {
	repository *Repository
	eventHub   *QueueUpdateHub
}

func RegisterRoutes(routes *gin.RouterGroup, authService *auth.Service, repository *Repository, eventHubs ...*QueueUpdateHub) {
	var eventHub *QueueUpdateHub
	if len(eventHubs) > 0 {
		eventHub = eventHubs[0]
	}
	handler := Handler{repository: repository, eventHub: eventHub}
	streamRoutes := routes.Group("", auth.RequireSession(authService))
	streamRoutes.GET("/events/queue", handler.streamQueueUpdates)
	customerRoutes := routes.Group("")
	customerRoutes.Use(auth.RequireSession(authService), auth.RequireRoles(auth.RoleCustomer))
	customerRoutes.GET("/services", handler.listServices)
	customerRoutes.POST("/branches/:branchID/services/:serviceID/tickets", handler.joinQueue)
	customerRoutes.POST("/branches/:branchID/services/:serviceID/tickets/with-documents", handler.joinQueueWithDocuments)
	customerRoutes.GET("/tickets/active", handler.listActiveTickets)
	customerRoutes.GET("/tickets/:ticketID", handler.getTicket)
	customerRoutes.POST("/tickets/:ticketID/cancel", handler.cancelTicket)
	customerRoutes.POST("/tickets/:ticketID/feedback", handler.submitTicketFeedback)
	documentRoutes := routes.Group("/tickets/:ticketID/documents", auth.RequireSession(authService))
	documentRoutes.GET("", handler.listTicketDocuments)
	documentRoutes.GET("/:documentID", handler.getTicketDocument)
	registerOperatorRoutes(routes, authService, repository)
	registerManagerRoutes(routes, authService, repository)
}

// ListServices returns active services available to customers.
//
// ListServices godoc
// @Summary List available services
// @Description Returns active services. An optional branch ID filters the list.
// @Tags services
// @ID getServices
// @Produce json
// @Param branchId query string false "Filter by branch ID" format(uuid)
// @Security BearerAuth
// @Success 200 {object} ServicesResponse
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} auth.ErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Failure 503 {object} auth.ErrorResponse
// @Router /services [get]
func (h Handler) listServices(c *gin.Context) {
	if h.repository == nil {
		writeQueueError(c, http.StatusServiceUnavailable, "service_unavailable", "Services are temporarily unavailable")
		return
	}
	branchID := strings.TrimSpace(c.Query("branchId"))
	if branchID != "" {
		if _, err := uuid.Parse(branchID); err != nil {
			writeQueueError(c, http.StatusBadRequest, "invalid_request", "A valid branch ID is required")
			return
		}
	}
	services, err := h.repository.ListAvailableServices(c.Request.Context(), branchID)
	if err != nil {
		writeQueueError(c, http.StatusInternalServerError, "internal_error", "The request could not be completed")
		return
	}
	response := ServicesResponse{Items: make([]ServiceResponse, 0, len(services))}
	for _, service := range services {
		item := ServiceResponse{
			ID: service.ID, BranchID: service.BranchID, BranchName: service.BranchName, Name: service.Name,
			Queues: make([]ServiceQueueResponse, 0, len(service.Queues)), RequestFields: service.RequestFields,
			DocumentGuidance: service.DocumentGuidance,
		}
		for _, queue := range service.Queues {
			item.Queues = append(item.Queues, ServiceQueueResponse(queue))
		}
		response.Items = append(response.Items, item)
	}
	c.JSON(http.StatusOK, response)
}

// JoinQueue creates a waiting ticket for the authenticated customer.
//
// JoinQueueRequest optionally selects a specific queue under the service.
type JoinQueueRequest struct {
	QueueID        string            `json:"queueId" example:"10000000-0000-4000-8000-000000000002"`
	RequestAnswers map[string]string `json:"requestAnswers,omitempty"`
}

// JoinQueue godoc
// @Summary Join a service queue
// @Description Creates a WAITING ticket and allocates its number using the branch-local business date. A customer may have only one active ticket across Quevo. An optional queueId selects a specific active queue under the service; the default is the compatible main queue.
// @Tags tickets
// @ID postCustomerTicket
// @Accept json
// @Produce json
// @Param branchId path string true "Branch ID" format(uuid)
// @Param serviceId path string true "Service ID" format(uuid)
// @Param request body JoinQueueRequest false "Queue selection"
// @Security BearerAuth
// @Success 201 {object} TicketResponse
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} auth.ErrorResponse
// @Failure 404 {object} QueueErrorResponse
// @Failure 409 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Failure 503 {object} auth.ErrorResponse
// @Router /branches/{branchId}/services/{serviceId}/tickets [post]
func (h Handler) joinQueue(c *gin.Context) {
	var req JoinQueueRequest
	// A missing or empty body selects the compatible main queue.
	if c.Request.Body != nil {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			writeQueueError(c, http.StatusBadRequest, "invalid_request", "Provide valid queue and request form details")
			return
		}
	}
	h.createWaitingTicket(c, req, nil)
}

func (h Handler) createWaitingTicket(c *gin.Context, req JoinQueueRequest, documents []ticketDocumentUpload) {
	if h.repository == nil {
		writeQueueError(c, http.StatusServiceUnavailable, "service_unavailable", "Queue joining is temporarily unavailable")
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
	actor, ok := auth.ActorFromContext(c)
	if !ok {
		writeQueueError(c, http.StatusUnauthorized, "unauthorized", "Authentication is required")
		return
	}
	queueID := strings.TrimSpace(req.QueueID)
	if queueID != "" {
		if _, err := uuid.Parse(queueID); err != nil {
			writeQueueError(c, http.StatusBadRequest, "invalid_request", "A valid queue ID is required")
			return
		}
	}
	ticket, err := h.repository.JoinQueue(c.Request.Context(), JoinQueueInput{
		CustomerID:     actor.ID,
		BranchID:       branchID,
		ServiceID:      serviceID,
		QueueID:        queueID,
		RequestAnswers: req.RequestAnswers,
		documents:      documents,
	})
	if errors.Is(err, errDocumentsRequired) {
		writeQueueError(c, http.StatusBadRequest, "invalid_ticket_documents", "Attach at least one supporting document to join this service.")
		return
	}
	if errors.Is(err, errDocumentsDisabled) {
		writeQueueError(c, http.StatusBadRequest, "invalid_ticket_documents", "This service does not accept supporting documents.")
		return
	}
	if errors.Is(err, ErrDocumentStorageUnavailable) {
		writeQueueError(c, http.StatusServiceUnavailable, "service_unavailable", "Ticket documents are temporarily unavailable")
		return
	}
	if errors.Is(err, ErrInvalidServiceAnswers) {
		writeQueueError(c, http.StatusBadRequest, "invalid_request_answers", "Review the latest request form and check your answers.")
		return
	}
	if errors.Is(err, ErrServiceUnavailable) {
		writeQueueError(c, http.StatusNotFound, "service_not_found", "The selected service is not available")
		return
	}
	if errors.Is(err, ErrQueuePaused) {
		writeQueueError(c, http.StatusConflict, "queue_paused", "This queue is temporarily paused for new tickets.")
		return
	}
	if errors.Is(err, ErrActiveTicket) {
		writeQueueError(c, http.StatusConflict, "active_ticket_exists", "You already have an active ticket. Wait until it is completed, skipped, cancelled, or marked as a no-show before joining another service.")
		return
	}
	if errors.Is(err, ErrQueueUnauthorized) {
		writeQueueError(c, http.StatusForbidden, "forbidden", "You do not have permission to join this queue")
		return
	}
	if err != nil {
		writeQueueError(c, http.StatusInternalServerError, "internal_error", "The request could not be completed")
		return
	}
	c.JSON(http.StatusCreated, ticketResponse(ticket))
}

// GetTicket returns a ticket only when it belongs to the authenticated customer.
//
// GetTicket godoc
// @Summary Get my ticket
// @Description Returns the current state of the specified ticket when it belongs to the authenticated customer.
// @Tags tickets
// @ID getCustomerTicket
// @Produce json
// @Param ticketId path string true "Ticket ID" format(uuid)
// @Security BearerAuth
// @Success 200 {object} TicketResponse
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} auth.ErrorResponse
// @Failure 404 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Failure 503 {object} auth.ErrorResponse
// @Router /tickets/{ticketId} [get]
func (h Handler) getTicket(c *gin.Context) {
	if h.repository == nil {
		writeQueueError(c, http.StatusServiceUnavailable, "service_unavailable", "Ticket lookup is temporarily unavailable")
		return
	}
	ticketID, ok := parsePathUUID(c, "ticketID")
	if !ok {
		return
	}
	actor, ok := auth.ActorFromContext(c)
	if !ok {
		writeQueueError(c, http.StatusUnauthorized, "unauthorized", "Authentication is required")
		return
	}
	ticket, err := h.repository.FindCustomerTicket(c.Request.Context(), actor.ID, ticketID)
	if errors.Is(err, ErrTicketNotFound) {
		writeQueueError(c, http.StatusNotFound, "ticket_not_found", "The ticket could not be found")
		return
	}
	if err != nil {
		writeQueueError(c, http.StatusInternalServerError, "internal_error", "The request could not be completed")
		return
	}
	c.JSON(http.StatusOK, ticketResponse(ticket))
}

// CancelTicket cancels the authenticated customer's waiting ticket.
//
// CancelTicket godoc
// @Summary Cancel a waiting ticket
// @Description Moves the authenticated customer's WAITING ticket to CANCELLED. Called and terminal tickets cannot be cancelled.
// @Tags tickets
// @ID postCustomerCancelTicket
// @Produce json
// @Param ticketId path string true "Ticket ID" format(uuid)
// @Security BearerAuth
// @Success 200 {object} TicketResponse
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} auth.ErrorResponse
// @Failure 404 {object} QueueErrorResponse
// @Failure 409 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Failure 503 {object} auth.ErrorResponse
// @Router /tickets/{ticketId}/cancel [post]
func (h Handler) cancelTicket(c *gin.Context) {
	if h.repository == nil {
		writeQueueError(c, http.StatusServiceUnavailable, "service_unavailable", "Ticket cancellation is temporarily unavailable")
		return
	}
	ticketID, ok := parsePathUUID(c, "ticketID")
	if !ok {
		return
	}
	actor, ok := auth.ActorFromContext(c)
	if !ok {
		writeQueueError(c, http.StatusUnauthorized, "unauthorized", "Authentication is required")
		return
	}
	ticket, err := h.repository.CancelCustomerTicket(c.Request.Context(), actor.ID, ticketID)
	if errors.Is(err, ErrTicketNotFound) {
		writeQueueError(c, http.StatusNotFound, "ticket_not_found", "The ticket could not be found")
		return
	}
	if errors.Is(err, ErrInvalidTransition) {
		writeQueueError(c, http.StatusConflict, "invalid_transition", "Only a waiting ticket can be cancelled")
		return
	}
	if err != nil {
		writeQueueError(c, http.StatusInternalServerError, "internal_error", "The request could not be completed")
		return
	}
	c.JSON(http.StatusOK, ticketResponse(ticket))
}

// ListActiveTickets returns the authenticated customer's active tickets.
//
// ListActiveTickets godoc
// @Summary List my active tickets
// @Description Returns active tickets owned by the authenticated customer so they can recover a ticket without its original URL.
// @Tags tickets
// @ID getActiveCustomerTickets
// @Produce json
// @Security BearerAuth
// @Success 200 {object} CustomerTicketsResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} auth.ErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Failure 503 {object} auth.ErrorResponse
// @Router /tickets/active [get]
func (h Handler) listActiveTickets(c *gin.Context) {
	if h.repository == nil {
		writeQueueError(c, http.StatusServiceUnavailable, "service_unavailable", "Ticket lookup is temporarily unavailable")
		return
	}
	actor, ok := auth.ActorFromContext(c)
	if !ok {
		writeQueueError(c, http.StatusUnauthorized, "unauthorized", "Authentication is required")
		return
	}
	tickets, err := h.repository.ListActiveCustomerTickets(c.Request.Context(), actor.ID)
	if err != nil {
		writeQueueError(c, http.StatusInternalServerError, "internal_error", "The request could not be completed")
		return
	}
	response := CustomerTicketsResponse{Items: make([]TicketResponse, 0, len(tickets))}
	for _, ticket := range tickets {
		response.Items = append(response.Items, ticketResponse(ticket))
	}
	c.JSON(http.StatusOK, response)
}

func parsePathUUID(c *gin.Context, name string) (string, bool) {
	value, err := uuid.Parse(c.Param(name))
	if err != nil {
		writeQueueError(c, http.StatusBadRequest, "invalid_request", "A valid resource ID is required")
		return "", false
	}
	return value.String(), true
}

func ticketResponse(ticket Ticket) TicketResponse {
	var progress *QueueProgress
	if ticket.QueuePosition.Valid {
		progress = &QueueProgress{
			CurrentBusinessDate: ticket.QueueCurrentBusinessDate,
			Position:            ticket.QueuePosition.Int64,
			EstimateAvailable:   ticket.EstimatedWaitMinutes.Valid,
		}
		if ticket.EstimatedWaitMinutes.Valid {
			progress.EstimatedWaitMinutes = &ticket.EstimatedWaitMinutes.Int64
		}
	}
	return TicketResponse{
		QueueProgress: progress,
		FeedbackState: ticket.FeedbackState,
		ID:            ticket.ID, BranchID: ticket.BranchID, BranchName: ticket.BranchName,
		ServiceID: ticket.ServiceID, ServiceName: ticket.ServiceName,
		QueueID: ticket.QueueID, QueueName: ticket.QueueName,
		BusinessDate: ticket.BusinessDate.Format("2006-01-02"), TicketNumber: ticket.TicketNumber,
		Status: ticket.Status, JoinedAt: ticket.JoinedAt, RequestAnswers: ticket.RequestAnswers,
	}
}

func writeQueueError(c *gin.Context, status int, code, message string) {
	requestID := strings.TrimSpace(c.GetHeader("X-Request-ID"))
	if requestID == "" {
		requestID = uuid.NewString()
	}
	c.JSON(status, QueueErrorResponse{Code: code, Message: message, RequestID: requestID})
}
