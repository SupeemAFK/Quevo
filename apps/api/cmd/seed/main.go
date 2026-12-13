package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"example.com/quevo/apps/api/internal/platform/config"
	"example.com/quevo/apps/api/internal/platform/database"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"
)

func main() {
	allowPipedOutput := flag.Bool("allow-piped-output", false, "allow trusted automation to capture generated credentials from stdout")
	bankCatalog := flag.Bool("bank-catalog", false, "add the synthetic banking catalog to an existing demo branch")
	flag.Parse()
	if err := run(*allowPipedOutput, *bankCatalog); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(allowPipedOutput, bankCatalog bool) error {
	if !bankCatalog && !allowPipedOutput && !term.IsTerminal(int(os.Stdout.Fd())) {
		return fmt.Errorf("run seed in a private terminal or use -allow-piped-output to capture credentials securely")
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}
	if cfg.DatabaseURL == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}

	db, err := database.Open(cfg.DatabaseURL, database.PoolConfig{
		MaxIdleConns: cfg.DBMaxIdleConns, MaxOpenConns: cfg.DBMaxOpenConns, ConnMaxLifetime: cfg.DBConnMaxLifetime,
	})
	if err != nil {
		return fmt.Errorf("open PostgreSQL: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("get PostgreSQL pool: %w", err)
	}
	defer func() { _ = sqlDB.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if bankCatalog {
		if err := database.SeedDemoBankCatalog(ctx, db); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "Demo banking catalog seeded.")
		return nil
	}

	customerPassword, operatorPassword, managerPassword := rand.Text(), rand.Text(), rand.Text()
	customerHash, err := bcrypt.GenerateFromPassword([]byte(customerPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash customer password: %w", err)
	}
	operatorHash, err := bcrypt.GenerateFromPassword([]byte(operatorPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash operator password: %w", err)
	}
	managerHash, err := bcrypt.GenerateFromPassword([]byte(managerPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash manager password: %w", err)
	}
	created, err := database.SeedDemo(ctx, db, database.SeedCredentials{
		CustomerPasswordHash: string(customerHash), OperatorPasswordHash: string(operatorHash),
		ManagerPasswordHash: string(managerHash),
	}, func(created database.SeededAccounts) error {
		credentials := make(map[string]string, 3)
		if created.Customer {
			credentials[database.DemoCustomerEmail] = customerPassword
		}
		if created.Operator {
			credentials[database.DemoOperatorEmail] = operatorPassword
		}
		if created.Manager {
			credentials[database.DemoManagerEmail] = managerPassword
		}
		if err := json.NewEncoder(os.Stdout).Encode(credentials); err != nil {
			return fmt.Errorf("write generated credentials: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !created.Customer && !created.Operator && !created.Manager {
		fmt.Fprintln(os.Stderr, "Demo data seeded. Existing demo passwords are unchanged.")
	}
	return nil
}
