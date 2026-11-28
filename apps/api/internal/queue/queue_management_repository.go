package queue

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

// ErrInvalidInput indicates an invalid name, ID list, or linkage.
var ErrInvalidInput = errors.New("invalid input")

// ManagerQueue is a queue under a managed service.
type ManagerQueue struct {
	ID        string `json:"id" binding:"required"`
	ServiceID string `json:"serviceId" binding:"required"`
	Name      string `json:"name" binding:"required"`
	Active    bool   `json:"active" binding:"required"`
}

// ManagerCounter is a branch counter with its queue and operator grants.
type ManagerCounter struct {
	ID          string   `json:"id" binding:"required"`
	Name        string   `json:"name" binding:"required"`
	Active      bool     `json:"active" binding:"required"`
	QueueIDs    []string `json:"queueIds" binding:"required"`
	OperatorIDs []string `json:"operatorIds" binding:"required"`
}

func normalizeQueueName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return "", false
	}
	return name, true
}

// CreateQueue adds an active queue under a service in a manager's branch.
func (r *Repository) CreateQueue(ctx context.Context, managerID, branchID, serviceID, name string) error {
	name, ok := normalizeQueueName(name)
	if !ok {
		return ErrInvalidInput
	}
	if err := r.requireManagerBranch(ctx, managerID, branchID); err != nil {
		return err
	}
	var serviceOK bool
	if err := r.db.WithContext(ctx).Raw(`SELECT EXISTS (SELECT 1 FROM services WHERE id = ? AND branch_id = ?)`, serviceID, branchID).Row().Scan(&serviceOK); err != nil {
		return err
	}
	if !serviceOK {
		return gorm.ErrRecordNotFound
	}
	err := r.db.WithContext(ctx).Exec(`INSERT INTO service_queues (id, branch_id, service_id, name, active)
		VALUES (?, ?, ?, ?, true)`, uuid.NewString(), branchID, serviceID, name).Error
	if isDuplicateName(err, "service_queues_name_unique") {
		return ErrInvalidInput
	}
	return err
}

// UpdateQueue renames and toggles a queue scoped to a manager's branch.
func (r *Repository) UpdateQueue(ctx context.Context, managerID, branchID, queueID, name string, active bool) error {
	name, ok := normalizeQueueName(name)
	if !ok {
		return ErrInvalidInput
	}
	if err := r.requireManagerBranch(ctx, managerID, branchID); err != nil {
		return err
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE service_queues SET name = ?, active = ? WHERE id = ? AND branch_id = ?`, name, active, queueID, branchID)
	if result.Error != nil {
		if isDuplicateName(result.Error, "service_queues_name_unique") {
			return ErrInvalidInput
		}
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// CreateCounter adds an active branch counter.
func (r *Repository) CreateCounter(ctx context.Context, managerID, branchID, name string) error {
	name, ok := normalizeQueueName(name)
	if !ok {
		return ErrInvalidInput
	}
	if err := r.requireManagerBranch(ctx, managerID, branchID); err != nil {
		return err
	}
	err := r.db.WithContext(ctx).Exec(`INSERT INTO branch_counters (id, branch_id, name, active) VALUES (?, ?, ?, true)`, uuid.NewString(), branchID, name).Error
	if isDuplicateName(err, "branch_counters_name_unique") {
		return ErrInvalidInput
	}
	return err
}

// UpdateCounter renames and toggles a counter scoped to a manager's branch.
func (r *Repository) UpdateCounter(ctx context.Context, managerID, branchID, counterID, name string, active bool) error {
	name, ok := normalizeQueueName(name)
	if !ok {
		return ErrInvalidInput
	}
	if err := r.requireManagerBranch(ctx, managerID, branchID); err != nil {
		return err
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE branch_counters SET name = ?, active = ? WHERE id = ? AND branch_id = ?`, name, active, counterID, branchID)
	if result.Error != nil {
		if isDuplicateName(result.Error, "branch_counters_name_unique") {
			return ErrInvalidInput
		}
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// SetCounterAssignments atomically replaces a counter's queues and operators.
func (r *Repository) SetCounterAssignments(ctx context.Context, managerID, branchID, counterID string, queueIDs, operatorIDs []string) error {
	if err := r.requireManagerBranch(ctx, managerID, branchID); err != nil {
		return err
	}
	if hasDuplicates(queueIDs) || hasDuplicates(operatorIDs) {
		return ErrInvalidInput
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var allowed bool
		if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM branch_counters WHERE id = ? AND branch_id = ?)`, counterID, branchID).Row().Scan(&allowed); err != nil {
			return err
		}
		if !allowed {
			return gorm.ErrRecordNotFound
		}
		for _, operatorID := range operatorIDs {
			if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM users u WHERE u.id = ? AND u.role = 'OPERATOR' AND (
				EXISTS (SELECT 1 FROM operator_services os JOIN services s ON s.id = os.service_id WHERE os.operator_id = u.id AND s.branch_id = ?)
				OR EXISTS (SELECT 1 FROM queue_operators qo JOIN service_queues q ON q.id = qo.queue_id WHERE qo.operator_id = u.id AND q.branch_id = ?)
				OR EXISTS (SELECT 1 FROM counter_operators co JOIN branch_counters c ON c.id = co.counter_id WHERE co.operator_id = u.id AND c.branch_id = ?)))`,
				operatorID, branchID, branchID, branchID).Row().Scan(&allowed); err != nil {
				return err
			}
			if !allowed {
				return ErrInvalidInput
			}
		}
		if err := tx.Exec(`DELETE FROM counter_queues WHERE counter_id = ?`, counterID).Error; err != nil {
			return err
		}
		for _, queueID := range queueIDs {
			result := tx.Exec(`INSERT INTO counter_queues (counter_id, queue_id)
				SELECT ?, id FROM service_queues WHERE id = ? AND branch_id = ?`, counterID, queueID, branchID)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrInvalidInput
			}
		}
		if err := tx.Exec(`DELETE FROM counter_operators WHERE counter_id = ?`, counterID).Error; err != nil {
			return err
		}
		for _, operatorID := range operatorIDs {
			result := tx.Exec(`INSERT INTO counter_operators (counter_id, operator_id)
				SELECT ?, id FROM users WHERE id = ? AND role = 'OPERATOR'`, counterID, operatorID)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrInvalidInput
			}
		}
		return nil
	})
}

// ListCounters returns branch counters with grants for a manager.
func (r *Repository) ListCounters(ctx context.Context, managerID, branchID string) ([]ManagerCounter, error) {
	if err := r.requireManagerBranch(ctx, managerID, branchID); err != nil {
		return nil, err
	}
	var counters []ManagerCounter
	if err := r.db.WithContext(ctx).Raw(`SELECT id::text AS id, name, active FROM branch_counters WHERE branch_id = ? ORDER BY lower(name), name, id`, branchID).Scan(&counters).Error; err != nil {
		return nil, err
	}
	for i := range counters {
		if err := r.db.WithContext(ctx).Raw(`SELECT queue_id::text FROM counter_queues WHERE counter_id = ? ORDER BY queue_id`, counters[i].ID).Scan(&counters[i].QueueIDs).Error; err != nil {
			return nil, err
		}
		if err := r.db.WithContext(ctx).Raw(`SELECT operator_id::text FROM counter_operators WHERE counter_id = ? ORDER BY operator_id`, counters[i].ID).Scan(&counters[i].OperatorIDs).Error; err != nil {
			return nil, err
		}
		if counters[i].QueueIDs == nil {
			counters[i].QueueIDs = []string{}
		}
		if counters[i].OperatorIDs == nil {
			counters[i].OperatorIDs = []string{}
		}
	}
	if counters == nil {
		counters = []ManagerCounter{}
	}
	return counters, nil
}

func hasDuplicates(values []string) bool {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			return true
		}
		seen[value] = struct{}{}
	}
	return false
}

func isDuplicateName(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == constraint
}
