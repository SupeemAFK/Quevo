package queue

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/quevo/apps/api/internal/platform/objectstorage"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrActiveTicket                = errors.New("customer already has an active ticket")
	ErrOperatorHasActiveTicket     = errors.New("operator already has an active ticket")
	ErrQueueUnauthorized           = errors.New("user is not authorized for this queue action")
	ErrQueuePaused                 = errors.New("queue is not accepting new tickets")
	ErrServiceUnavailable          = errors.New("service is not available")
	ErrTicketNotFound              = errors.New("customer ticket not found")
	ErrHandoffRecipientUnavailable = errors.New("handoff recipient is unavailable")
	ErrDocumentStorageUnavailable  = errors.New("ticket document storage is unavailable")
)

type Settings struct {
	WaitEstimateLookback time.Duration
	FeedbackWindow       time.Duration
}

type Repository struct {
	db            *gorm.DB
	settings      Settings
	documentStore objectstorage.Store
}

func NewRepository(db *gorm.DB, settings ...Settings) *Repository {
	return NewRepositoryWithDocumentStore(db, nil, settings...)
}

func NewRepositoryWithDocumentStore(db *gorm.DB, documentStore objectstorage.Store, settings ...Settings) *Repository {
	repository := &Repository{db: db, documentStore: documentStore}
	if len(settings) != 0 {
		repository.settings = settings[0]
	}
	if repository.settings.WaitEstimateLookback <= 0 {
		repository.settings.WaitEstimateLookback = 7 * 24 * time.Hour
	}
	if repository.settings.FeedbackWindow <= 0 {
		repository.settings.FeedbackWindow = 7 * 24 * time.Hour
	}
	return repository
}

func (r *Repository) ListAvailableServices(ctx context.Context, branchID string) ([]AvailableService, error) {
	var services []AvailableService
	query := r.db.WithContext(ctx).
		Table("services AS s").
		Select(`s.id::text AS id, s.branch_id::text AS branch_id, b.name AS branch_name, s.name, s.service_request_fields,
			CASE WHEN s.join_documents_required THEN s.document_guidance ELSE '' END AS document_guidance`).
		Joins("JOIN branches AS b ON b.id = s.branch_id").
		Where("s.active = ? AND EXISTS (SELECT 1 FROM service_queues AS q WHERE q.service_id = s.id AND q.branch_id = s.branch_id AND q.active = ?)", true, true)
	if branchID != "" {
		query = query.Where("s.branch_id = ?", branchID)
	}
	if err := query.Order("b.name, s.name, s.id").Scan(&services).Error; err != nil {
		return nil, fmt.Errorf("list available services: %w", err)
	}
	if services == nil {
		services = []AvailableService{}
	}

	// Customers can only join active queues on active services. The compatible
	// main queue is listed first so the default choice stays predictable.
	var queueRows []struct {
		ServiceID string
		ServiceQueue
	}
	queueQuery := r.db.WithContext(ctx).
		Table("service_queues AS q").
		Select(`q.service_id::text AS service_id, q.id::text AS id, q.name, `+queuePauseColumns).
		Joins("JOIN services AS s ON s.id = q.service_id AND s.branch_id = q.branch_id").
		Where("q.active = ? AND s.active = ?", true, true)
	if branchID != "" {
		queueQuery = queueQuery.Where("s.branch_id = ?", branchID)
	}
	if err := queueQuery.Order("q.service_id, (q.id = q.service_id) DESC, q.name, q.id").Scan(&queueRows).Error; err != nil {
		return nil, fmt.Errorf("list available service queues: %w", err)
	}
	queuesByService := make(map[string][]ServiceQueue, len(services))
	for _, row := range queueRows {
		queuesByService[row.ServiceID] = append(queuesByService[row.ServiceID], row.ServiceQueue)
	}
	for i := range services {
		services[i].Queues = queuesByService[services[i].ID]
		if services[i].Queues == nil {
			services[i].Queues = []ServiceQueue{}
		}
	}
	return services, nil
}

// JoinQueue creates a waiting ticket and allocates its number in one transaction.
// If BusinessDate is zero, the repository calculates it using the branch timezone.
func (r *Repository) JoinQueue(ctx context.Context, input JoinQueueInput) (Ticket, error) {
	if len(input.documents) == 0 {
		ticket, err, _ := r.joinQueue(ctx, input, uuid.NewString(), nil)
		return ticket, err
	}
	if r.documentStore == nil {
		return Ticket{}, ErrDocumentStorageUnavailable
	}

	ticketID := uuid.NewString()
	prepared := make([]preparedTicketDocument, 0, len(input.documents))
	for _, document := range input.documents {
		documentID := uuid.NewString()
		prepared = append(prepared, preparedTicketDocument{
			id: documentID, fileName: document.fileName, mediaType: document.mediaType,
			objectKey: "ticket-documents/" + ticketID + "/" + documentID,
		})
	}
	uploaded, err := r.putTicketDocuments(ctx, input.documents, prepared)
	if err != nil {
		if cleanupErr := r.deleteTicketDocuments(ctx, uploaded); cleanupErr != nil {
			return Ticket{}, errors.Join(err, fmt.Errorf("clean up unreferenced ticket documents: %w", cleanupErr))
		}
		return Ticket{}, err
	}
	ticket, err, commitOutcomeUncertain := r.joinQueue(ctx, input, ticketID, prepared)
	if err != nil {
		if commitOutcomeUncertain {
			reconcileCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			ticketExists, documentsLinked, reconcileErr := r.reconcileTicketCommit(reconcileCtx, ticketID, prepared)
			cancel()
			if reconcileErr == nil && ticketExists && documentsLinked {
				return ticket, nil
			}
			if reconcileErr != nil || ticketExists || !isDefinitivePostgresCommitFailure(err) {
				return Ticket{}, errors.Join(err, fmt.Errorf("ticket commit outcome is uncertain; uploaded documents were preserved"), reconcileErr)
			}
		}
		if cleanupErr := r.deleteTicketDocuments(ctx, uploaded); cleanupErr != nil {
			return Ticket{}, errors.Join(err, fmt.Errorf("clean up unreferenced ticket documents: %w", cleanupErr))
		}
		return Ticket{}, err
	}
	return ticket, nil
}

type preparedTicketDocument struct {
	id, fileName, mediaType, objectKey, sha256 string
	byteSize, generation                       int64
}

func (r *Repository) putTicketDocuments(ctx context.Context, uploads []ticketDocumentUpload, prepared []preparedTicketDocument) ([]preparedTicketDocument, error) {
	uploaded := make([]preparedTicketDocument, 0, len(prepared))
	for i, document := range uploads {
		reader, err := document.openContent()
		if err != nil {
			return uploaded, errors.Join(ErrDocumentStorageUnavailable, fmt.Errorf("open ticket document: %w", err))
		}
		metadata, putErr := r.documentStore.Put(ctx, prepared[i].objectKey, document.mediaType, reader)
		closeErr := reader.Close()
		if putErr != nil {
			return uploaded, errors.Join(ErrDocumentStorageUnavailable, fmt.Errorf("store ticket document: %w", putErr))
		}
		prepared[i].byteSize = metadata.Size
		prepared[i].sha256 = metadata.SHA256
		prepared[i].generation = metadata.Generation
		uploaded = append(uploaded, prepared[i])
		if closeErr != nil {
			return uploaded, errors.Join(ErrDocumentStorageUnavailable, fmt.Errorf("close ticket document: %w", closeErr))
		}
	}
	return uploaded, nil
}

func (r *Repository) deleteTicketDocuments(ctx context.Context, documents []preparedTicketDocument) error {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	var cleanupErrors []error
	for _, document := range documents {
		if err := r.documentStore.Delete(cleanupCtx, document.objectKey, document.generation); err != nil {
			cleanupErrors = append(cleanupErrors, err)
		}
	}
	return errors.Join(cleanupErrors...)
}

func isDefinitivePostgresCommitFailure(err error) bool {
	var stateError interface{ SQLState() string }
	if !errors.As(err, &stateError) {
		return false
	}
	state := stateError.SQLState()
	return state != "" && !strings.HasPrefix(state, "08") && state != "40003" && state != "08007"
}

func (r *Repository) reconcileTicketCommit(ctx context.Context, ticketID string, documents []preparedTicketDocument) (ticketExists, documentsLinked bool, err error) {
	if err := r.db.WithContext(ctx).Raw("SELECT EXISTS (SELECT 1 FROM tickets WHERE id = ?)", ticketID).Row().Scan(&ticketExists); err != nil {
		return false, false, fmt.Errorf("check ticket after ambiguous commit: %w", err)
	}
	if !ticketExists {
		return false, false, nil
	}
	for _, document := range documents {
		var linked bool
		if err := r.db.WithContext(ctx).Raw(`SELECT EXISTS (
			SELECT 1 FROM ticket_documents WHERE id = ? AND ticket_id = ? AND storage_object_key = ?
		)`, document.id, ticketID, document.objectKey).Row().Scan(&linked); err != nil {
			return true, false, fmt.Errorf("check ticket document after ambiguous commit: %w", err)
		}
		if !linked {
			return true, false, nil
		}
	}
	return true, true, nil
}

func (r *Repository) joinQueue(ctx context.Context, input JoinQueueInput, ticketID string, documents []preparedTicketDocument) (Ticket, error, bool) {
	var ticket Ticket
	tx := r.db.WithContext(ctx).Begin()
	if tx.Error != nil {
		return Ticket{}, fmt.Errorf("begin ticket transaction: %w", tx.Error), false
	}
	err := func() error {
		// Serialize joins by customer, independent of branch, service, or queue.
		// The queue-sequence lock below only serializes ticket numbers and cannot
		// protect a customer joining two different queues concurrently.
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended('quevo:active-ticket:' || ?::text, 0))`, input.CustomerID).Error; err != nil {
			return fmt.Errorf("lock customer active-ticket limit: %w", err)
		}

		// Resolve the target queue. An empty QueueID selects the service's
		// compatible main queue (whose ID equals the service ID).
		requestedQueueID := input.QueueID
		if requestedQueueID == "" {
			requestedQueueID = input.ServiceID
		}
		var role, branchName, serviceName, queueName string
		var serviceActive, queueActive, paused bool
		var branchID, serviceID string
		var branchBusinessDate time.Time
		var rawFields []byte
		var documentsRequired bool
		err := tx.Raw(`SELECT q.branch_id::text, u.role, s.active, q.active, b.name, s.name, q.service_id::text, q.name,
			(now() AT TIME ZONE b.timezone)::date, s.service_request_fields, s.join_documents_required, `+queuePausedSQL+`
			FROM service_queues q
			JOIN services s ON s.id = q.service_id AND s.branch_id = q.branch_id
			JOIN branches b ON b.id = q.branch_id CROSS JOIN users u
			WHERE q.id = ? AND q.branch_id = ? AND u.id = ? FOR SHARE OF s, q`, requestedQueueID, input.BranchID, input.CustomerID).
			Row().Scan(&branchID, &role, &serviceActive, &queueActive, &branchName, &serviceName, &serviceID, &queueName, &branchBusinessDate, &rawFields, &documentsRequired, &paused)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrServiceUnavailable
		}
		if err != nil {
			return fmt.Errorf("validate customer and service: %w", err)
		}
		if role != "CUSTOMER" {
			return ErrQueueUnauthorized
		}
		if !serviceActive || !queueActive {
			return ErrServiceUnavailable
		}
		if input.ServiceID != "" && serviceID != input.ServiceID {
			return ErrServiceUnavailable
		}
		if paused {
			return ErrQueuePaused
		}
		if documentsRequired && len(input.documents) == 0 {
			return errDocumentsRequired
		}
		if !documentsRequired && len(input.documents) > 0 {
			return errDocumentsDisabled
		}
		var fields []ServiceRequestField
		if err := json.Unmarshal(rawFields, &fields); err != nil {
			return fmt.Errorf("decode service request form: %w", err)
		}
		ticket.RequestAnswers, err = validateServiceRequestAnswers(fields, input.RequestAnswers)
		if err != nil {
			return err
		}
		rawAnswers, err := json.Marshal(ticket.RequestAnswers)
		if err != nil {
			return err
		}
		dateValue := input.BusinessDate
		if dateValue.IsZero() {
			dateValue = branchBusinessDate
		}
		date := dateValue.Format("2006-01-02")
		var exists bool
		err = tx.Raw(`SELECT EXISTS (SELECT 1 FROM tickets WHERE customer_id = ?
			AND status IN ('WAITING', 'PENDING', 'OPERATING'))`, input.CustomerID).Row().Scan(&exists)
		if err != nil {
			return fmt.Errorf("check customer active ticket: %w", err)
		}
		if exists {
			return ErrActiveTicket
		}
		last, err := lockSequence(tx, branchID, serviceID, requestedQueueID, date)
		if err != nil {
			return err
		}
		next := last + 1
		if err := tx.Exec(`UPDATE queue_sequences SET last_issued = ?
			WHERE branch_id = ? AND queue_id = ? AND business_date = ?`, next, branchID, requestedQueueID, date).Error; err != nil {
			return fmt.Errorf("advance queue sequence: %w", err)
		}
		err = tx.Raw(`INSERT INTO tickets (id, branch_id, service_id, queue_id, business_date, ticket_number, customer_id, status, service_request_answers)
			VALUES (?, ?, ?, ?, ?, ?, ?, 'WAITING', ?::jsonb)
			RETURNING id::text, branch_id::text, service_id::text, business_date, ticket_number,
			customer_id::text, assigned_operator_id::text, status, joined_at, called_at`,
			ticketID, branchID, serviceID, requestedQueueID, date, fmt.Sprint(next), input.CustomerID, string(rawAnswers)).Row().Scan(
			&ticket.ID, &ticket.BranchID, &ticket.ServiceID, &ticket.BusinessDate, &ticket.TicketNumber,
			&ticket.CustomerID, &ticket.AssignedOperatorID, &ticket.Status, &ticket.JoinedAt, &ticket.CalledAt)
		if err != nil {
			return fmt.Errorf("create waiting ticket: %w", err)
		}
		if err := writeTicketEvent(tx, ticket.ID, "", "WAITING", input.CustomerID); err != nil {
			return err
		}
		for _, document := range documents {
			if err := tx.Exec(`INSERT INTO ticket_documents
				(id, ticket_id, uploaded_by, file_name, media_type, byte_size, sha256, storage_object_key)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, document.id, ticket.ID, input.CustomerID,
				document.fileName, document.mediaType, document.byteSize, document.sha256, document.objectKey).Error; err != nil {
				return fmt.Errorf("save ticket document: %w", err)
			}
		}
		ticket.BranchName = branchName
		ticket.ServiceName = serviceName
		ticket.QueueID = requestedQueueID
		ticket.QueueName = queueName
		return nil
	}()
	if err != nil {
		if rollbackErr := tx.Rollback().Error; rollbackErr != nil {
			err = errors.Join(err, fmt.Errorf("rollback ticket transaction: %w", rollbackErr))
		}
		return Ticket{}, err, false
	}
	if err := tx.Commit().Error; err != nil {
		return ticket, fmt.Errorf("commit ticket transaction: %w", err), true
	}
	return ticket, nil, false
}

func (r *Repository) FindCustomerTicket(ctx context.Context, customerID, ticketID string) (Ticket, error) {
	ticket, err := findCustomerTicket(r.db.WithContext(ctx), customerID, ticketID, r.settings)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Ticket{}, ErrTicketNotFound
	}
	if err != nil {
		return Ticket{}, fmt.Errorf("find customer ticket: %w", err)
	}
	return ticket, nil
}

// CancelCustomerTicket moves the owner's WAITING ticket to CANCELLED atomically.
// A ticket owned by another customer is reported as not found so the API does not
// reveal that it exists.
func (r *Repository) CancelCustomerTicket(ctx context.Context, customerID, ticketID string) (Ticket, error) {
	var ticket Ticket
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var status string
		err := tx.Raw(`SELECT status FROM tickets WHERE id = ? AND customer_id = ? FOR UPDATE`,
			ticketID, customerID).Row().Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrTicketNotFound
		}
		if err != nil {
			return fmt.Errorf("lock customer ticket for cancellation: %w", err)
		}
		if status != "WAITING" {
			return ErrInvalidTransition
		}
		result := tx.Exec(`UPDATE tickets SET status = 'CANCELLED', cancelled_at = now()
			WHERE id = ? AND status = 'WAITING'`, ticketID)
		if result.Error != nil {
			return fmt.Errorf("cancel waiting ticket: %w", result.Error)
		}
		if result.RowsAffected != 1 {
			return ErrInvalidTransition
		}
		if err := writeTicketEvent(tx, ticketID, status, "CANCELLED", customerID); err != nil {
			return err
		}
		ticket, err = findCustomerTicket(tx, customerID, ticketID, Settings{})
		if err != nil {
			return fmt.Errorf("read cancelled ticket: %w", err)
		}
		return nil
	})
	if err != nil {
		return Ticket{}, err
	}
	return ticket, nil
}

func findCustomerTicket(db *gorm.DB, customerID, ticketID string, settings Settings) (Ticket, error) {
	var ticket Ticket
	columns := `t.id::text AS id, t.branch_id::text AS branch_id, b.name AS branch_name,
			t.service_id::text AS service_id, s.name AS service_name,
			t.queue_id::text AS queue_id, COALESCE(q.name, 'Main queue') AS queue_name, t.business_date,
			t.ticket_number, t.customer_id::text AS customer_id,
			t.assigned_operator_id::text AS assigned_operator_id, t.status, t.joined_at,
			t.called_at, t.cancelled_at, t.service_request_answers`
	query := db.Table("tickets AS t").Joins("JOIN branches AS b ON b.id = t.branch_id")
	if settings.WaitEstimateLookback > 0 {
		columns += ", progress.position AS queue_position, progress.estimated_minutes AS estimated_wait_minutes, progress.current_business_date AS queue_current_business_date"
		query = query.Joins(waitingProgressSQL, settings.WaitEstimateLookback.Seconds())
	}
	var columnArgs []any
	if settings.FeedbackWindow > 0 {
		columns += ", " + feedbackStateSQL + " AS feedback_state"
		columnArgs = append(columnArgs, settings.FeedbackWindow.Seconds())
	}
	err := query.Select(columns, columnArgs...).
		Joins("JOIN services AS s ON s.id = t.service_id").
		Joins("LEFT JOIN service_queues AS q ON q.id = t.queue_id").
		Where("t.id = ? AND t.customer_id = ?", ticketID, customerID).
		Take(&ticket).Error
	return ticket, err
}

func (r *Repository) ListActiveCustomerTickets(ctx context.Context, customerID string) ([]Ticket, error) {
	var tickets []Ticket
	err := r.db.WithContext(ctx).
		Table("tickets AS t").
		Select(`t.id::text AS id, t.branch_id::text AS branch_id, b.name AS branch_name,
			t.service_id::text AS service_id, s.name AS service_name,
			t.queue_id::text AS queue_id, COALESCE(q.name, 'Main queue') AS queue_name, t.business_date,
			t.ticket_number, t.customer_id::text AS customer_id,
			t.assigned_operator_id::text AS assigned_operator_id, t.status, t.joined_at, t.called_at`).
		Joins("JOIN branches AS b ON b.id = t.branch_id").
		Joins("JOIN services AS s ON s.id = t.service_id").
		Joins("LEFT JOIN service_queues AS q ON q.id = t.queue_id").
		Where("t.customer_id = ? AND t.status IN ('WAITING', 'PENDING', 'OPERATING')", customerID).
		Order("t.joined_at DESC, t.id").
		Scan(&tickets).Error
	if err != nil {
		return nil, fmt.Errorf("list active customer tickets: %w", err)
	}
	if tickets == nil {
		tickets = []Ticket{}
	}
	return tickets, nil
}

// CallNext locks the queue and claims its oldest waiting ticket atomically.
func (r *Repository) CallNext(ctx context.Context, input CallNextInput) (Ticket, bool, error) {
	var ticket Ticket
	var found bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		queueID := input.QueueID
		if queueID == "" {
			queueID = input.ServiceID
		}
		var branchID, serviceID, queueName string
		var allowed bool
		var businessDate time.Time
		err := tx.Raw(`SELECT q.branch_id::text, q.service_id::text, q.name,
			(u.role = 'OPERATOR' AND (
				EXISTS (SELECT 1 FROM queue_operators qo WHERE qo.queue_id = q.id AND qo.operator_id = u.id)
				OR EXISTS (SELECT 1 FROM counter_queues cq
					JOIN counter_operators co ON co.counter_id = cq.counter_id
					JOIN branch_counters c ON c.id = cq.counter_id AND c.active
					WHERE cq.queue_id = q.id AND co.operator_id = u.id)
				OR (q.id = q.service_id AND EXISTS (SELECT 1 FROM operator_services os WHERE os.service_id = q.service_id AND os.operator_id = u.id))
			)), (now() AT TIME ZONE b.timezone)::date
			FROM service_queues q JOIN branches b ON b.id = q.branch_id CROSS JOIN users u
			WHERE q.id = ? AND u.id = ? AND (? = '' OR q.branch_id::text = ?) FOR UPDATE OF u`,
			queueID, input.OperatorID, input.BranchID, input.BranchID).Row().Scan(&branchID, &serviceID, &queueName, &allowed, &businessDate)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && !allowed) {
			return ErrQueueUnauthorized
		}
		if err != nil {
			return fmt.Errorf("validate operator authorization: %w", err)
		}
		dateValue := input.BusinessDate
		if dateValue.IsZero() {
			dateValue = businessDate
		}
		date := dateValue.Format("2006-01-02")
		if _, err := lockSequence(tx, branchID, serviceID, queueID, date); err != nil {
			return err
		}
		var active bool
		if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM tickets WHERE assigned_operator_id = ?
			AND status IN ('PENDING', 'OPERATING'))`, input.OperatorID).Row().Scan(&active); err != nil {
			return fmt.Errorf("check operator active ticket: %w", err)
		}
		if active {
			return ErrOperatorHasActiveTicket
		}
		var ticketID string
		err = tx.Raw(`SELECT id::text FROM tickets WHERE branch_id = ? AND queue_id = ?
			AND business_date = ? AND status = 'WAITING' ORDER BY joined_at, id LIMIT 1 FOR UPDATE`,
			branchID, queueID, date).Row().Scan(&ticketID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("select oldest waiting ticket: %w", err)
		}
		var rawAnswers []byte
		err = tx.Raw(`UPDATE tickets SET status = 'PENDING', assigned_operator_id = ?, called_at = now()
			WHERE id = ? AND status = 'WAITING'
			RETURNING id::text, branch_id::text, service_id::text, business_date, ticket_number,
			customer_id::text, assigned_operator_id::text, status, joined_at, called_at, service_request_answers`, input.OperatorID, ticketID).Row().Scan(
			&ticket.ID, &ticket.BranchID, &ticket.ServiceID, &ticket.BusinessDate, &ticket.TicketNumber,
			&ticket.CustomerID, &ticket.AssignedOperatorID, &ticket.Status, &ticket.JoinedAt, &ticket.CalledAt, &rawAnswers)
		if err != nil {
			return fmt.Errorf("assign next ticket: %w", err)
		}
		if err := json.Unmarshal(rawAnswers, &ticket.RequestAnswers); err != nil {
			return fmt.Errorf("decode called ticket request answers: %w", err)
		}
		if err := writeTicketEvent(tx, ticket.ID, "WAITING", "PENDING", input.OperatorID); err != nil {
			return err
		}
		ticket.QueueID = queueID
		ticket.QueueName = queueName
		found = true
		return nil
	})
	if err != nil {
		return Ticket{}, false, err
	}
	return ticket, found, nil
}

func lockSequence(tx *gorm.DB, branchID, serviceID, queueID, date string) (int64, error) {
	if err := tx.Exec(`INSERT INTO queue_sequences (branch_id, service_id, queue_id, business_date)
		VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`, branchID, serviceID, queueID, date).Error; err != nil {
		return 0, fmt.Errorf("ensure queue sequence: %w", err)
	}
	var last int64
	if err := tx.Raw(`SELECT last_issued FROM queue_sequences WHERE branch_id = ? AND queue_id = ?
		AND business_date = ? FOR UPDATE`, branchID, queueID, date).Row().Scan(&last); err != nil {
		return 0, fmt.Errorf("lock queue sequence: %w", err)
	}
	return last, nil
}
