package queue

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"example.com/quevo/apps/api/internal/auth"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	maxServiceFields     = 5
	maxShortAnswerLength = 200
	maxLongAnswerLength  = 1000
)

var (
	ErrInvalidServiceForm    = errors.New("invalid service request form")
	ErrInvalidServiceAnswers = errors.New("invalid service request answers")
)

type ServiceRequestFieldInput struct {
	Type     string   `json:"type" binding:"required" enums:"single_select,short_text,long_text"`
	Label    string   `json:"label" binding:"required" maxLength:"80"`
	Required bool     `json:"required"`
	Options  []string `json:"options,omitempty"`
}

type ServiceRequestField struct {
	ID string `json:"id" binding:"required" format:"uuid"`
	ServiceRequestFieldInput
}

type ServiceRequestAnswer struct {
	Label string `json:"label" binding:"required"`
	Value string `json:"value" binding:"required"`
}

type SaveServiceRequestForm struct {
	Fields []ServiceRequestFieldInput `json:"fields" binding:"required" maxItems:"5"`
}

type ServiceRequestForm struct {
	Fields []ServiceRequestField `json:"fields" binding:"required"`
}

func prepareServiceRequestFields(inputs []ServiceRequestFieldInput) ([]ServiceRequestField, error) {
	if len(inputs) > maxServiceFields {
		return nil, ErrInvalidServiceForm
	}
	fields := make([]ServiceRequestField, 0, len(inputs))
	labels := make(map[string]bool, len(inputs))
	for _, field := range inputs {
		field.Label = strings.TrimSpace(field.Label)
		labelKey := strings.ToLower(field.Label)
		if !validRequestText(field.Label, 80) || labels[labelKey] {
			return nil, ErrInvalidServiceForm
		}
		labels[labelKey] = true
		switch field.Type {
		case "single_select":
			if len(field.Options) < 2 || len(field.Options) > 20 {
				return nil, ErrInvalidServiceForm
			}
			options := make([]string, 0, len(field.Options))
			seen := make(map[string]bool, len(field.Options))
			for _, value := range field.Options {
				option := strings.TrimSpace(value)
				if !validRequestText(option, 80) || seen[option] {
					return nil, ErrInvalidServiceForm
				}
				seen[option] = true
				options = append(options, option)
			}
			field.Options = options
		case "short_text", "long_text":
			if len(field.Options) != 0 {
				return nil, ErrInvalidServiceForm
			}
		default:
			return nil, ErrInvalidServiceForm
		}
		fields = append(fields, ServiceRequestField{ID: uuid.NewString(), ServiceRequestFieldInput: field})
	}
	return fields, nil
}

func validRequestText(value string, maxLength int) bool {
	return value != "" && !strings.ContainsRune(value, 0) && utf8.RuneCountInString(value) <= maxLength
}

func validateServiceRequestAnswers(fields []ServiceRequestField, answers map[string]string) ([]ServiceRequestAnswer, error) {
	var known int
	snapshot := make([]ServiceRequestAnswer, 0, len(fields))
	for _, field := range fields {
		value, exists := answers[field.ID]
		if exists {
			known++
		}
		value = strings.TrimSpace(value)
		if value == "" && !field.Required {
			continue
		}
		maxLength := maxShortAnswerLength
		if field.Type == "long_text" {
			maxLength = maxLongAnswerLength
		}
		if !validRequestText(value, maxLength) {
			return nil, ErrInvalidServiceAnswers
		}
		if field.Type == "single_select" {
			valid := false
			for _, option := range field.Options {
				if value == option {
					valid = true
					break
				}
			}
			if !valid {
				return nil, ErrInvalidServiceAnswers
			}
		}
		snapshot = append(snapshot, ServiceRequestAnswer{Label: field.Label, Value: value})
	}
	if known != len(answers) {
		return nil, ErrInvalidServiceAnswers
	}
	return snapshot, nil
}

func (r *Repository) GetServiceRequestForm(ctx context.Context, managerID, branchID, serviceID string) (ServiceRequestForm, error) {
	var result ServiceRequestForm
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := NewRepository(tx).requireManagerBranch(ctx, managerID, branchID); err != nil {
			return err
		}
		var raw []byte
		err := tx.Raw("SELECT service_request_fields FROM services WHERE id = ? AND branch_id = ?", serviceID, branchID).Row().Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrServiceNotFound
		}
		if err != nil {
			return fmt.Errorf("read service request form: %w", err)
		}
		return json.Unmarshal(raw, &result.Fields)
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	return result, err
}

func (r *Repository) SaveServiceRequestForm(ctx context.Context, managerID, branchID, serviceID string, inputs []ServiceRequestFieldInput) (ServiceRequestForm, error) {
	fields, err := prepareServiceRequestFields(inputs)
	if err != nil {
		return ServiceRequestForm{}, err
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return ServiceRequestForm{}, err
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE services SET service_request_fields = ?::jsonb
		WHERE id = ? AND branch_id = ? AND EXISTS (
			SELECT 1 FROM branch_managers bm JOIN users u ON u.id = bm.manager_id
			WHERE bm.branch_id = services.branch_id AND bm.manager_id = ? AND u.role = 'BRANCH_MANAGER'
		)`, string(raw), serviceID, branchID, managerID)
	if result.Error != nil {
		return ServiceRequestForm{}, fmt.Errorf("save service request form: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		if err := r.requireManagerBranch(ctx, managerID, branchID); err != nil {
			return ServiceRequestForm{}, err
		}
		return ServiceRequestForm{}, ErrServiceNotFound
	}
	return ServiceRequestForm{Fields: fields}, nil
}

// @Summary Read a managed service's request form
// @Tags manager
// @ID getManagerServiceRequestForm
// @Produce json
// @Param branchId path string true "Branch ID" format(uuid)
// @Param serviceId path string true "Service ID" format(uuid)
// @Security BearerAuth
// @Success 200 {object} ServiceRequestForm
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 404 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Failure 503 {object} auth.ErrorResponse
// @Router /manager/branches/{branchId}/services/{serviceId}/request-form [get]
func (h Handler) getServiceRequestForm(c *gin.Context) {
	branchID, serviceID, ok := h.serviceRequestFormPath(c)
	if !ok {
		return
	}
	actor, _ := auth.ActorFromContext(c)
	form, err := h.repository.GetServiceRequestForm(c.Request.Context(), actor.ID, branchID, serviceID)
	if err != nil {
		catalogError(c, err)
		return
	}
	c.JSON(http.StatusOK, form)
}

// @Summary Replace a managed service's ordered request fields
// @Tags manager
// @ID putManagerServiceRequestForm
// @Accept json
// @Produce json
// @Param branchId path string true "Branch ID" format(uuid)
// @Param serviceId path string true "Service ID" format(uuid)
// @Param body body SaveServiceRequestForm true "Ordered field definitions"
// @Security BearerAuth
// @Success 200 {object} ServiceRequestForm
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} QueueErrorResponse
// @Failure 404 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Failure 503 {object} auth.ErrorResponse
// @Router /manager/branches/{branchId}/services/{serviceId}/request-form [put]
func (h Handler) saveServiceRequestForm(c *gin.Context) {
	branchID, serviceID, ok := h.serviceRequestFormPath(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	var body SaveServiceRequestForm
	if err := c.ShouldBindJSON(&body); err != nil {
		invalidServiceForm(c)
		return
	}
	actor, _ := auth.ActorFromContext(c)
	form, err := h.repository.SaveServiceRequestForm(c.Request.Context(), actor.ID, branchID, serviceID, body.Fields)
	if errors.Is(err, ErrInvalidServiceForm) {
		invalidServiceForm(c)
		return
	}
	if err != nil {
		catalogError(c, err)
		return
	}
	c.JSON(http.StatusOK, form)
}

func (h Handler) serviceRequestFormPath(c *gin.Context) (string, string, bool) {
	if h.repository == nil {
		writeQueueError(c, http.StatusServiceUnavailable, "service_unavailable", "Service forms are temporarily unavailable")
		return "", "", false
	}
	branchID, ok := parsePathUUID(c, "branchID")
	if !ok {
		return "", "", false
	}
	serviceID, ok := parsePathUUID(c, "serviceID")
	return branchID, serviceID, ok
}

func invalidServiceForm(c *gin.Context) {
	writeQueueError(c, http.StatusBadRequest, "invalid_service_form", "Use up to five questions with unique labels and 2 to 20 distinct choices per choice question.")
}
