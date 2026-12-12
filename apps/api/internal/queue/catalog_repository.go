package queue

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

// ListManagedBranches returns only the branches explicitly assigned to a manager.
func (r *Repository) ListManagedBranches(ctx context.Context, managerID string) ([]ManagedBranch, error) {
	var branches []ManagedBranch
	err := r.db.WithContext(ctx).Raw(`SELECT b.id::text AS id, b.name, b.timezone
		FROM branch_managers bm
		JOIN branches b ON b.id = bm.branch_id
		JOIN users u ON u.id = bm.manager_id
		WHERE bm.manager_id = ? AND u.role = 'BRANCH_MANAGER'
		ORDER BY b.name, b.id`, managerID).Scan(&branches).Error
	if err != nil {
		return nil, fmt.Errorf("list managed branches: %w", err)
	}
	if branches == nil {
		branches = []ManagedBranch{}
	}
	return branches, nil
}

// ListManagedServices returns every service in the branch, including disabled services.
func (r *Repository) ListManagedServices(ctx context.Context, managerID, branchID string) ([]ManagedService, error) {
	if err := r.requireManagerBranch(ctx, managerID, branchID); err != nil {
		return nil, err
	}
	var services []ManagedService
	err := r.db.WithContext(ctx).Raw(`SELECT id::text AS id, name, active
		FROM services WHERE branch_id = ? ORDER BY lower(name), name, id`, branchID).Scan(&services).Error
	if err != nil {
		return nil, fmt.Errorf("list managed services: %w", err)
	}
	if services == nil {
		services = []ManagedService{}
	}
	return services, nil
}

// CreateManagedService adds an active service to a branch assigned to the manager.
func (r *Repository) CreateManagedService(ctx context.Context, managerID, branchID, name string) (ManagedService, error) {
	name, ok := normalizeServiceName(name)
	if !ok {
		return ManagedService{}, ErrInvalidServiceName
	}
	if err := r.requireManagerBranch(ctx, managerID, branchID); err != nil {
		return ManagedService{}, err
	}
	service := ManagedService{ID: uuid.NewString(), Name: name, Active: true}
	if err := r.db.WithContext(ctx).Exec(`INSERT INTO services (id, branch_id, name, active)
		VALUES (?, ?, ?, true)`, service.ID, branchID, service.Name).Error; err != nil {
		if isDuplicateServiceError(err) {
			return ManagedService{}, ErrDuplicateService
		}
		return ManagedService{}, fmt.Errorf("create managed service: %w", err)
	}
	return service, nil
}

// UpdateManagedService renames or toggles a service scoped to the manager's branch.
// A nil name keeps the current name.
func (r *Repository) UpdateManagedService(ctx context.Context, managerID, branchID, serviceID string, name *string, active bool) (ManagedService, error) {
	var nameValue *string
	if name != nil {
		normalized, ok := normalizeServiceName(*name)
		if !ok {
			return ManagedService{}, ErrInvalidServiceName
		}
		nameValue = &normalized
	}
	if err := r.requireManagerBranch(ctx, managerID, branchID); err != nil {
		return ManagedService{}, err
	}
	var service ManagedService
	err := r.db.WithContext(ctx).Raw(`UPDATE services SET name = COALESCE(?, name), active = ?
		WHERE id = ? AND branch_id = ?
		RETURNING id::text AS id, name, active`, nameValue, active, serviceID, branchID).
		Row().Scan(&service.ID, &service.Name, &service.Active)
	if errors.Is(err, sql.ErrNoRows) {
		return ManagedService{}, ErrServiceNotFound
	}
	if err != nil {
		if isDuplicateServiceError(err) {
			return ManagedService{}, ErrDuplicateService
		}
		return ManagedService{}, fmt.Errorf("update managed service: %w", err)
	}
	return service, nil
}

func (r *Repository) requireManagerBranch(ctx context.Context, managerID, branchID string) error {
	var allowed bool
	err := r.db.WithContext(ctx).Raw(`SELECT EXISTS (
		SELECT 1 FROM branch_managers bm
		JOIN users u ON u.id = bm.manager_id
		WHERE bm.branch_id = ? AND bm.manager_id = ? AND u.role = 'BRANCH_MANAGER')`,
		branchID, managerID).Row().Scan(&allowed)
	if err != nil {
		return fmt.Errorf("check branch manager assignment: %w", err)
	}
	if !allowed {
		return ErrManagerForbidden
	}
	return nil
}

func isDuplicateServiceError(err error) bool {
	var postgresError *pgconn.PgError
	return errors.As(err, &postgresError) &&
		postgresError.Code == "23505" &&
		postgresError.ConstraintName == "services_branch_name_unique"
}
