package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"example.com/quevo/apps/api/internal/auth"
	"example.com/quevo/apps/api/internal/platform/config"
	"example.com/quevo/apps/api/internal/platform/database"
	"example.com/quevo/apps/api/internal/platform/objectstorage"
	"example.com/quevo/apps/api/internal/queue"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

type App struct {
	server           *http.Server
	db               *gorm.DB
	documentStore    objectstorage.Store
	stopQueueUpdates context.CancelFunc
}

func New(cfg config.Config, logger *zap.Logger) (*App, error) {
	var db *gorm.DB
	if cfg.DatabaseURL != "" {
		var err error
		db, err = database.Open(cfg.DatabaseURL, database.PoolConfig{
			MaxIdleConns:    cfg.DBMaxIdleConns,
			MaxOpenConns:    cfg.DBMaxOpenConns,
			ConnMaxLifetime: cfg.DBConnMaxLifetime,
		})
		if err != nil {
			return nil, fmt.Errorf("initialize PostgreSQL connection: %w", err)
		}
	}

	var authService *auth.Service
	var queueRepository *queue.Repository
	var queueUpdateHub *queue.QueueUpdateHub
	var stopQueueUpdates context.CancelFunc
	var documentStore objectstorage.Store
	if db != nil {
		authService = auth.NewService(auth.NewGORMRepository(db), cfg.SessionTTL)
		if cfg.TicketDocumentsBucket != "" {
			var err error
			documentStore, err = objectstorage.NewGCS(context.Background(), cfg.TicketDocumentsBucket)
			if err != nil {
				if sqlDB, dbErr := db.DB(); dbErr == nil {
					_ = sqlDB.Close()
				}
				return nil, fmt.Errorf("initialize ticket document storage: %w", err)
			}
		}
		queueRepository = queue.NewRepositoryWithDocumentStore(db, documentStore, queue.Settings{WaitEstimateLookback: cfg.WaitEstimateLookback, FeedbackWindow: cfg.FeedbackWindow})
		queueUpdateHub = queue.NewQueueUpdateHub()
		listenerContext, cancelListener := context.WithCancel(context.Background())
		stopQueueUpdates = cancelListener
		go queueUpdateHub.Run(listenerContext, cfg.DatabaseURL, logger)
	}

	server := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           NewRouter(logger, authService, queueRepository, queueUpdateHub),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       60 * time.Second,
	}

	return &App{server: server, db: db, documentStore: documentStore, stopQueueUpdates: stopQueueUpdates}, nil
}

func (a *App) HTTPServer() *http.Server {
	return a.server
}

func (a *App) Close() error {
	var closeErrors []error
	if a.stopQueueUpdates != nil {
		a.stopQueueUpdates()
	}
	if a.documentStore != nil {
		if err := a.documentStore.Close(); err != nil {
			closeErrors = append(closeErrors, err)
		}
	}
	if a.db != nil {
		sqlDB, err := a.db.DB()
		if err != nil {
			closeErrors = append(closeErrors, err)
		} else if err := sqlDB.Close(); err != nil {
			closeErrors = append(closeErrors, err)
		}
	}
	return errors.Join(closeErrors...)
}
