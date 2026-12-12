package database

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"

	"gorm.io/gorm"
)

//go:embed bank_catalog.json
var bankCatalogJSON []byte

// SeedDemoBankCatalog adds missing banking examples to an existing demo branch.
func SeedDemoBankCatalog(ctx context.Context, db *gorm.DB) error {
	var services []struct {
		ID               string
		Name             string
		DocumentGuidance string
		Fields           json.RawMessage
	}
	if err := json.Unmarshal(bankCatalogJSON, &services); err != nil {
		return fmt.Errorf("read demo bank catalog: %w", err)
	}

	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ready bool
		if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM branches WHERE id = ?)
			AND EXISTS (SELECT 1 FROM users WHERE id = ? AND role = 'OPERATOR')`, DemoBranchID, DemoOperatorID).
			Row().Scan(&ready); err != nil {
			return fmt.Errorf("check demo branch and operator: %w", err)
		}
		if !ready {
			return fmt.Errorf("seed the demo branch and operator before adding the banking catalog")
		}

		for _, service := range services {
			result := tx.Exec(`INSERT INTO services (id, branch_id, name, service_request_fields, document_guidance, join_documents_required)
				VALUES (?, ?, ?, ?::jsonb, ?, ?) ON CONFLICT DO NOTHING`, service.ID, DemoBranchID, service.Name,
				string(service.Fields), service.DocumentGuidance, service.DocumentGuidance != "")
			if result.Error != nil {
				return fmt.Errorf("seed demo service %s: %w", service.Name, result.Error)
			}
			if result.RowsAffected == 0 {
				continue
			}
			if err := tx.Exec(`INSERT INTO operator_services (operator_id, service_id) VALUES (?, ?)`,
				DemoOperatorID, service.ID).Error; err != nil {
				return fmt.Errorf("assign demo operator to %s: %w", service.Name, err)
			}
		}
		return nil
	})
}
