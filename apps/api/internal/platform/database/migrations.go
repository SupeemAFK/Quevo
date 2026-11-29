package database

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"gorm.io/gorm"
)

//go:embed migrations/*.up.sql
var migrationFiles embed.FS

// Quevo's advisory-lock key serializes migration commands against the same database.
const migrationLockID int64 = 0x517565766f

// Migrate applies each embedded, versioned migration once. All changes commit
// together, and concurrent migration commands wait for the same transaction lock.
// It is called by an explicit command; application startup never changes the schema.
// splitSQLStatements splits on semicolons that are not inside a single-quoted
// string or a PostgreSQL dollar-quoted body ($$...$$), e.g. trigger functions.
func splitSQLStatements(sql string) []string {
	var statements []string
	var current strings.Builder
	inSingleQuote := false
	inDollarQuote := false
	for i := 0; i < len(sql); i++ {
		c := sql[i]
		if inDollarQuote {
			if c == '$' && i+1 < len(sql) && sql[i+1] == '$' {
				inDollarQuote = false
				current.WriteByte(c)
				current.WriteByte(sql[i+1])
				i++
				continue
			}
			current.WriteByte(c)
			continue
		}
		if inSingleQuote {
			if c == '\'' {
				if i+1 < len(sql) && sql[i+1] == '\'' {
					current.WriteByte(c)
					current.WriteByte(sql[i+1])
					i++
					continue
				}
				inSingleQuote = false
			}
			current.WriteByte(c)
			continue
		}
		if c == '\'' {
			inSingleQuote = true
			current.WriteByte(c)
			continue
		}
		if c == '$' && i+1 < len(sql) && sql[i+1] == '$' {
			inDollarQuote = true
			current.WriteByte(c)
			current.WriteByte(sql[i+1])
			i++
			continue
		}
		if c == ';' {
			statements = append(statements, current.String())
			current.Reset()
			continue
		}
		current.WriteByte(c)
	}
	if tail := current.String(); strings.TrimSpace(tail) != "" {
		statements = append(statements, tail)
	}
	out := statements[:0]
	for _, statement := range statements {
		if strings.TrimSpace(statement) != "" {
			out = append(out, strings.TrimSpace(statement))
		}
	}
	return out
}

func Migrate(ctx context.Context, db *gorm.DB) error {
	db = db.WithContext(ctx)
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(?)`, migrationLockID).Error; err != nil {
			return fmt.Errorf("lock migrations: %w", err)
		}
		if err := tx.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`).Error; err != nil {
			return fmt.Errorf("create migration ledger: %w", err)
		}

		entries, err := fs.Glob(migrationFiles, "migrations/*.up.sql")
		if err != nil {
			return fmt.Errorf("list migration files: %w", err)
		}
		sort.Strings(entries)
		for _, path := range entries {
			version := strings.TrimSuffix(strings.TrimPrefix(path, "migrations/"), ".up.sql")
			var applied bool
			if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = ?)`, version).Row().Scan(&applied); err != nil {
				return fmt.Errorf("check migration %s: %w", version, err)
			}
			if applied {
				continue
			}
			sqlBytes, err := migrationFiles.ReadFile(path)
			if err != nil {
				return fmt.Errorf("read migration %s: %w", version, err)
			}
			for _, statement := range splitSQLStatements(string(sqlBytes)) {
				statement = strings.TrimSpace(statement)
				if statement == "" {
					continue
				}
				if err := tx.Exec(statement).Error; err != nil {
					return fmt.Errorf("apply migration %s: %w", version, err)
				}
			}
			if err := tx.Exec(`INSERT INTO schema_migrations (version) VALUES (?)`, version).Error; err != nil {
				return fmt.Errorf("record migration %s: %w", version, err)
			}
		}
		return nil
	})
}
