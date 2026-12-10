-- Operator no-show (issue #19, F-013/FR-021/BR-014): PENDING -> NO_SHOW, terminal.
-- no_show_at is the no-show timestamp, acting operator is recorded in ticket_events.actor_id.
-- NO_SHOW is distinct from Sprint-1 SKIPPED and customer cancellation, no automatic timeout, no customer notifications.
--
-- Coordinates with customer cancellation (issue #18, 000006_customer_cancellation):
-- both add their column with IF NOT EXISTS and rebuild tickets_check with BOTH
-- NO_SHOW and CANCELLED invariants, so the two migrations can ship together in
-- either order while every existing WAITING/PENDING/OPERATING/COMPLETED/SKIPPED
-- row stays valid.

ALTER TABLE tickets ADD COLUMN IF NOT EXISTS no_show_at TIMESTAMPTZ;
ALTER TABLE tickets ADD COLUMN IF NOT EXISTS cancelled_at TIMESTAMPTZ;

ALTER TABLE tickets DROP CONSTRAINT IF EXISTS tickets_status_check;
ALTER TABLE tickets ADD CONSTRAINT tickets_status_check
    CHECK (status IN ('WAITING', 'PENDING', 'OPERATING', 'COMPLETED', 'SKIPPED', 'NO_SHOW', 'CANCELLED'));

ALTER TABLE tickets DROP CONSTRAINT IF EXISTS tickets_check;
ALTER TABLE tickets DROP CONSTRAINT IF EXISTS tickets_lifecycle_check;
ALTER TABLE tickets ADD CONSTRAINT tickets_check CHECK (
    (status = 'WAITING' AND called_at IS NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NULL AND no_show_at IS NULL AND cancelled_at IS NULL AND assigned_operator_id IS NULL)
    OR (status = 'PENDING' AND called_at IS NOT NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NULL AND no_show_at IS NULL AND cancelled_at IS NULL AND assigned_operator_id IS NOT NULL)
    OR (status = 'OPERATING' AND called_at IS NOT NULL AND started_at IS NOT NULL AND completed_at IS NULL AND skipped_at IS NULL AND no_show_at IS NULL AND cancelled_at IS NULL AND assigned_operator_id IS NOT NULL)
    OR (status = 'COMPLETED' AND called_at IS NOT NULL AND started_at IS NOT NULL AND completed_at IS NOT NULL AND skipped_at IS NULL AND no_show_at IS NULL AND cancelled_at IS NULL AND assigned_operator_id IS NOT NULL)
    OR (status = 'SKIPPED' AND called_at IS NOT NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NOT NULL AND no_show_at IS NULL AND cancelled_at IS NULL AND assigned_operator_id IS NOT NULL)
    OR (status = 'NO_SHOW' AND called_at IS NOT NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NULL AND no_show_at IS NOT NULL AND cancelled_at IS NULL AND assigned_operator_id IS NOT NULL)
    OR (status = 'CANCELLED' AND called_at IS NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NULL AND no_show_at IS NULL AND cancelled_at IS NOT NULL AND assigned_operator_id IS NULL)
);

CREATE TABLE IF NOT EXISTS ticket_events (
    id UUID PRIMARY KEY,
    ticket_id UUID NOT NULL REFERENCES tickets(id) ON DELETE RESTRICT,
    from_status TEXT,
    to_status TEXT NOT NULL,
    actor_id UUID REFERENCES users(id) ON DELETE RESTRICT,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS ticket_events_ticket_time_idx ON ticket_events (ticket_id, occurred_at, id);
