package queue

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

var ErrInvalidTransition = errors.New("invalid ticket transition")

type OperatorQueue struct {
	BranchID         string
	BranchName       string
	ServiceID        string
	ServiceName      string
	QueueID          string
	QueueName        string
	BusinessDate     string
	WaitingCount     int64
	AssignedOnly     bool
	HasCurrentTicket bool
}

type OperatorQueueDetail struct {
	Queue   OperatorQueue
	Waiting []Ticket
	Current *Ticket
}

type HandoffCandidate struct {
	ID          string
	DisplayName string
}

type TicketHandoff struct {
	ID                  string
	TicketNumber        string
	Status              string
	RecipientOperatorID string
	TransferredAt       time.Time
}

// OperatorQueueAuthSQL is the shared predicate deciding whether an operator may
// read and process a queue: direct queue grant, active-counter grant, or the
// legacy operator-service assignment on the compatible main queue.
const OperatorQueueAuthSQL = `(u.role = 'OPERATOR' AND (
	EXISTS (SELECT 1 FROM queue_operators qo WHERE qo.queue_id = q.id AND qo.operator_id = u.id)
	OR EXISTS (SELECT 1 FROM counter_queues cq
		JOIN counter_operators co ON co.counter_id = cq.counter_id
		JOIN branch_counters c ON c.id = cq.counter_id AND c.active
		WHERE cq.queue_id = q.id AND co.operator_id = u.id)
	OR (q.id = q.service_id AND EXISTS (SELECT 1 FROM operator_services os WHERE os.service_id = q.service_id AND os.operator_id = u.id))
))`

// An assigned ticket remains discoverable after its queue/counter grant is
// revoked or paused. This only exposes the queue holding that operator's own
// in-flight ticket; call-next still requires OperatorQueueAuthSQL.
const operatorAssignedTicketSQL = `EXISTS (SELECT 1 FROM tickets t
	WHERE t.assigned_operator_id = u.id AND t.queue_id = q.id
	AND t.status IN ('PENDING', 'OPERATING'))`

// ListOperatorQueues returns individual queues assigned to the operator that are
// active or still have unfinished tickets, so disabling a queue or service never
// hides work in progress.
func (r *Repository) ListOperatorQueues(ctx context.Context, operatorID string) ([]OperatorQueue, error) {
	var queues []OperatorQueue
	err := r.db.WithContext(ctx).Raw(`SELECT b.id::text AS branch_id, b.name AS branch_name,
		s.id::text AS service_id, s.name AS service_name,
		q.id::text AS queue_id, q.name AS queue_name,
		to_char((now() AT TIME ZONE b.timezone)::date, 'YYYY-MM-DD') AS business_date,
		(SELECT count(*) FROM tickets t WHERE t.branch_id = b.id AND t.queue_id = q.id
		 AND t.business_date = (now() AT TIME ZONE b.timezone)::date AND t.status = 'WAITING') AS waiting_count,
		(NOT (`+OperatorQueueAuthSQL+`)) AS assigned_only,
		`+operatorAssignedTicketSQL+` AS has_current_ticket
		FROM service_queues q
		JOIN services s ON s.id = q.service_id AND s.branch_id = q.branch_id
		JOIN branches b ON b.id = q.branch_id
		JOIN users u ON u.id = ?
		WHERE u.role = 'OPERATOR'
		AND (`+OperatorQueueAuthSQL+` OR `+operatorAssignedTicketSQL+`)
		AND (q.active AND s.active OR EXISTS (SELECT 1 FROM tickets t WHERE t.queue_id = q.id
			AND t.status IN ('WAITING', 'PENDING', 'OPERATING')))
		ORDER BY assigned_only, b.name, s.name, q.name, q.id`, operatorID).Scan(&queues).Error
	if err != nil {
		return nil, fmt.Errorf("list operator queues: %w", err)
	}
	if queues == nil {
		queues = []OperatorQueue{}
	}
	return queues, nil
}

func (r *Repository) listOperatorCurrentTicketIDs(ctx context.Context, operatorID string) ([]string, error) {
	var ticketIDs []string
	err := r.db.WithContext(ctx).Raw(`SELECT id::text FROM tickets
		WHERE assigned_operator_id = ? AND status IN ('PENDING', 'OPERATING')
		ORDER BY id`, operatorID).Scan(&ticketIDs).Error
	if err != nil {
		return nil, fmt.Errorf("list operator's current ticket IDs: %w", err)
	}
	if ticketIDs == nil {
		ticketIDs = []string{}
	}
	return ticketIDs, nil
}

// operatorQueueUpdateScopes returns the operator's current queue-wide grants
// and assigned active tickets. Assigned ticket IDs are kept even when the
// operator also has queue-wide access so ticket updates cannot be displaced by
// unrelated queue hints while a stream is catching up.
func (r *Repository) operatorQueueUpdateScopes(ctx context.Context, operatorID string) ([]string, []string, error) {
	queues, err := r.ListOperatorQueues(ctx, operatorID)
	if err != nil {
		return nil, nil, err
	}
	queueIDs, _ := operatorQueueUpdateScope(queues)
	ticketIDs, err := r.listOperatorCurrentTicketIDs(ctx, operatorID)
	if err != nil {
		return nil, nil, err
	}
	return queueIDs, ticketIDs, nil
}

// operatorCanReceiveQueueUpdate rechecks an operator's current authorization
// immediately before an SSE hint is written. Queue grants can change while a
// stream remains open, so the subscription's initial scope is not sufficient.
func (r *Repository) operatorCanReceiveQueueUpdate(ctx context.Context, operatorID string, notice queueUpdateNotice, queueIDs, ticketIDs []string) (bool, error) {
	for _, queueID := range queueIDs {
		if queueID == notice.QueueID {
			return true, nil
		}
	}
	for _, ticketID := range ticketIDs {
		if ticketID == notice.TicketID {
			return true, nil
		}
	}

	// A completed, skipped, or no-show ticket is no longer in the active-ticket
	// scope. Preserve its final refresh only for the operator still recorded as
	// its assignee; unrelated queue notices remain denied after grant revocation.
	var assignedTerminalTicket bool
	err := r.db.WithContext(ctx).Raw(`SELECT EXISTS (
		SELECT 1 FROM tickets
		WHERE id = ? AND queue_id = ? AND assigned_operator_id = ?
		AND status IN ('COMPLETED', 'SKIPPED', 'NO_SHOW')
	)`, notice.TicketID, notice.QueueID, operatorID).Scan(&assignedTerminalTicket).Error
	if err != nil {
		return false, fmt.Errorf("check terminal ticket update scope: %w", err)
	}
	return assignedTerminalTicket, nil
}

func (r *Repository) GetOperatorQueue(ctx context.Context, operatorID, branchID, serviceID string) (OperatorQueueDetail, error) {
	// Service-level access targets the compatible main queue; use
	// GetOperatorQueueByQueue for individual queues.
	return r.GetOperatorQueueByQueue(ctx, operatorID, branchID, serviceID)
}

// GetOperatorQueueByQueue returns one assigned queue with its FIFO waiting list
// and the operator's current ticket on that queue.
func (r *Repository) GetOperatorQueueByQueue(ctx context.Context, operatorID, branchID, queueID string) (OperatorQueueDetail, error) {
	queues, err := r.ListOperatorQueues(ctx, operatorID)
	if err != nil {
		return OperatorQueueDetail{}, err
	}
	var selected *OperatorQueue
	for i := range queues {
		if queues[i].BranchID == branchID && queues[i].QueueID == queueID {
			selected = &queues[i]
			break
		}
	}
	if selected == nil {
		return OperatorQueueDetail{}, ErrQueueUnauthorized
	}
	waiting := []Ticket{}
	// With only an in-flight ticket to fall back on, do not expose the rest of
	// the queue's work; the operator still needs to finish the assigned ticket.
	if !selected.AssignedOnly {
		err = r.db.WithContext(ctx).Table("tickets AS t").
			Select("t.id::text AS id, t.ticket_number, t.status, t.business_date, t.joined_at, t.queue_id::text AS queue_id, q.name AS queue_name").
			Joins("JOIN service_queues AS q ON q.id = t.queue_id").
			Where("t.branch_id = ? AND t.queue_id = ? AND t.business_date = ? AND t.status = 'WAITING'", branchID, queueID, selected.BusinessDate).
			Order("t.joined_at, t.id").Scan(&waiting).Error
		if err != nil {
			return OperatorQueueDetail{}, fmt.Errorf("list waiting tickets: %w", err)
		}
	}
	var current Ticket
	err = r.db.WithContext(ctx).Table("tickets AS t").
		Select("t.id::text AS id, t.ticket_number, t.status, t.business_date, t.joined_at, t.queue_id::text AS queue_id, q.name AS queue_name, t.service_request_answers").
		Joins("JOIN service_queues AS q ON q.id = t.queue_id").
		Where("t.branch_id = ? AND t.queue_id = ? AND t.assigned_operator_id = ? AND t.status IN ('PENDING', 'OPERATING')", branchID, queueID, operatorID).
		Take(&current).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return OperatorQueueDetail{}, fmt.Errorf("find current ticket: %w", err)
	}
	result := OperatorQueueDetail{Queue: *selected, Waiting: waiting}
	if err == nil {
		result.Current = &current
	}
	return result, nil
}

// TransitionTicket locks the assigned ticket and persists the next state and timestamp together.
func (r *Repository) TransitionTicket(ctx context.Context, operatorID, ticketID, action string) (Ticket, error) {
	var expected, next, update string
	switch action {
	case "start":
		expected, next, update = "PENDING", "OPERATING", "UPDATE tickets SET status = 'OPERATING', started_at = now() WHERE id = ?"
	case "complete":
		expected, next, update = "OPERATING", "COMPLETED", "UPDATE tickets SET status = 'COMPLETED', completed_at = now() WHERE id = ?"
	case "skip":
		expected, next, update = "PENDING", "SKIPPED", "UPDATE tickets SET status = 'SKIPPED', skipped_at = now() WHERE id = ?"
	case "no-show":
		expected, next, update = "PENDING", "NO_SHOW", "UPDATE tickets SET status = 'NO_SHOW', no_show_at = now() WHERE id = ?"
	default:
		return Ticket{}, ErrInvalidTransition
	}
	var ticket Ticket
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var status string
		// The assignment is the authorization boundary for finishing claimed
		// work. Revoking a queue/counter grant must not strand the ticket.
		err := tx.Raw(`SELECT t.status FROM tickets t WHERE t.id = ? AND t.assigned_operator_id = ? FOR UPDATE OF t`, ticketID, operatorID).Row().Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrTicketNotFound
		}
		if err != nil {
			return fmt.Errorf("lock assigned ticket: %w", err)
		}
		if status != expected {
			return ErrInvalidTransition
		}
		var rawAnswers []byte
		err = tx.Raw(update+` RETURNING id::text, ticket_number, status, business_date, joined_at,
			queue_id::text, (SELECT q.name FROM service_queues q WHERE q.id = tickets.queue_id), service_request_answers`, ticketID).
			Row().Scan(&ticket.ID, &ticket.TicketNumber, &ticket.Status, &ticket.BusinessDate, &ticket.JoinedAt, &ticket.QueueID, &ticket.QueueName, &rawAnswers)
		if err != nil {
			return fmt.Errorf("transition ticket to %s: %w", next, err)
		}
		if err := json.Unmarshal(rawAnswers, &ticket.RequestAnswers); err != nil {
			return fmt.Errorf("decode assigned ticket request answers: %w", err)
		}
		if err := writeTicketEvent(tx, ticket.ID, status, next, operatorID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return Ticket{}, err
	}
	return ticket, nil
}

// MarkNoShow records that a called customer did not arrive. Only the assigned
// operator on an authorized queue can move a PENDING ticket to terminal NO_SHOW.
func (r *Repository) MarkNoShow(ctx context.Context, operatorID, ticketID string) (Ticket, error) {
	return r.TransitionTicket(ctx, operatorID, ticketID, "no-show")
}

func writeTicketEvent(tx *gorm.DB, ticketID, fromStatus, toStatus, actorID string) error {
	var actor any
	if actorID != "" {
		actor = actorID
	}
	if err := tx.Exec(`INSERT INTO ticket_events (id, ticket_id, from_status, to_status, actor_id, occurred_at)
		VALUES (?, ?, ?, ?, ?, clock_timestamp())`, uuid.NewString(), ticketID, nullableStatus(fromStatus), toStatus, actor).Error; err != nil {
		return fmt.Errorf("record ticket status event: %w", err)
	}
	return nil
}

func nullableStatus(value string) any {
	if value == "" {
		return nil
	}
	return value
}

// ListHandoffCandidates returns authorized idle operators for the assigned ticket's service.
func (r *Repository) ListHandoffCandidates(ctx context.Context, operatorID, ticketID string) ([]HandoffCandidate, error) {
	var candidates []HandoffCandidate
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var queueID, status string
		err := tx.Raw(`SELECT t.queue_id::text, t.status FROM tickets t
			JOIN users u ON u.id = ? AND u.role = 'OPERATOR'
			JOIN service_queues q ON q.id = t.queue_id
			WHERE t.id = ? AND t.assigned_operator_id = ? AND `+OperatorQueueAuthSQL+` FOR UPDATE OF t`, operatorID, ticketID, operatorID).
			Row().Scan(&queueID, &status)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrTicketNotFound
		}
		if err != nil {
			return fmt.Errorf("lock ticket for handoff options: %w", err)
		}
		if status != "PENDING" && status != "OPERATING" {
			return ErrInvalidTransition
		}
		if err := tx.Raw(`SELECT u.id::text AS id, u.display_name FROM users u
			JOIN service_queues q ON q.id = ?
			WHERE u.role = 'OPERATOR' AND u.id <> ?
			AND `+OperatorQueueAuthSQL+`
			AND NOT EXISTS (SELECT 1 FROM tickets active WHERE active.assigned_operator_id = u.id
				AND active.status IN ('PENDING', 'OPERATING'))
			ORDER BY u.display_name, u.id`, queueID, operatorID).Scan(&candidates).Error; err != nil {
			return fmt.Errorf("list handoff candidates: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if candidates == nil {
		candidates = []HandoffCandidate{}
	}
	return candidates, nil
}

// HandoffTicket transfers an active ticket and writes its audit record atomically.
func (r *Repository) HandoffTicket(ctx context.Context, operatorID, ticketID, recipientOperatorID string) (TicketHandoff, error) {
	var handoff TicketHandoff
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var queueID, status string
		err := tx.Raw(`SELECT t.queue_id::text, t.status FROM tickets t
			JOIN users u ON u.id = ? AND u.role = 'OPERATOR'
			JOIN service_queues q ON q.id = t.queue_id
			WHERE t.id = ? AND t.assigned_operator_id = ? AND `+OperatorQueueAuthSQL+` FOR UPDATE OF t`, operatorID, ticketID, operatorID).
			Row().Scan(&queueID, &status)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrTicketNotFound
		}
		if err != nil {
			return fmt.Errorf("lock assigned ticket for handoff: %w", err)
		}
		if status != "PENDING" && status != "OPERATING" {
			return ErrInvalidTransition
		}
		if recipientOperatorID == operatorID {
			return ErrHandoffRecipientUnavailable
		}

		var authorized bool
		if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM users u JOIN service_queues q ON q.id = ?
			WHERE u.id = ? AND `+OperatorQueueAuthSQL+`)`,
			queueID, recipientOperatorID).Row().Scan(&authorized); err != nil {
			return fmt.Errorf("check handoff recipient authorization: %w", err)
		}
		if !authorized {
			return ErrHandoffRecipientUnavailable
		}

		var lockedRecipient string
		err = tx.Raw(`SELECT id::text FROM users WHERE id = ? AND role = 'OPERATOR' FOR UPDATE`, recipientOperatorID).
			Row().Scan(&lockedRecipient)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrHandoffRecipientUnavailable
		}
		if err != nil {
			return fmt.Errorf("lock handoff recipient: %w", err)
		}
		var hasActiveTicket bool
		if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM tickets WHERE assigned_operator_id = ?
			AND status IN ('PENDING', 'OPERATING'))`, recipientOperatorID).Row().Scan(&hasActiveTicket); err != nil {
			return fmt.Errorf("check handoff recipient workload: %w", err)
		}
		if hasActiveTicket {
			return ErrHandoffRecipientUnavailable
		}

		if err := tx.Raw(`UPDATE tickets SET assigned_operator_id = ? WHERE id = ?
			RETURNING id::text, ticket_number, status, assigned_operator_id::text`, recipientOperatorID, ticketID).
			Row().Scan(&handoff.ID, &handoff.TicketNumber, &handoff.Status, &handoff.RecipientOperatorID); err != nil {
			return fmt.Errorf("assign ticket to handoff recipient: %w", err)
		}
		if err := tx.Raw(`INSERT INTO ticket_handoffs (id, ticket_id, previous_operator_id, new_operator_id)
			VALUES (?, ?, ?, ?) RETURNING transferred_at`, uuid.NewString(), ticketID, operatorID, recipientOperatorID).
			Row().Scan(&handoff.TransferredAt); err != nil {
			return fmt.Errorf("record ticket handoff: %w", err)
		}
		return nil
	})
	if err != nil {
		var postgresError *pgconn.PgError
		if errors.As(err, &postgresError) && postgresError.Code == "23505" && postgresError.ConstraintName == "tickets_one_active_ticket_per_operator" {
			return TicketHandoff{}, ErrHandoffRecipientUnavailable
		}
		return TicketHandoff{}, err
	}
	return handoff, nil
}
