-- Customer cancellation (issue #18, F-012/FR-020/BR-013): WAITING -> CANCELLED, terminal.
-- Owner-only atomic cancellation is enforced by the API in one transaction that
-- locks the owner-scoped ticket, cancelled_at is the cancellation timestamp.
-- The number stays consumed, a rejoin receives the next number.
--
-- Coordinates with the operator no-show migration (issue #19): both add their
-- column with IF NOT EXISTS and rebuild tickets_check with BOTH CANCELLED and
-- NO_SHOW invariants, so the two migrations can ship together in either order
-- while every existing WAITING/PENDING/OPERATING/COMPLETED/SKIPPED row stays valid.

ALTER TABLE tickets ADD COLUMN IF NOT EXISTS cancelled_at TIMESTAMPTZ;
ALTER TABLE tickets ADD COLUMN IF NOT EXISTS no_show_at TIMESTAMPTZ;

ALTER TABLE tickets DROP CONSTRAINT IF EXISTS tickets_status_check;
ALTER TABLE tickets ADD CONSTRAINT tickets_status_check
    CHECK (status IN ('WAITING', 'PENDING', 'OPERATING', 'COMPLETED', 'SKIPPED', 'CANCELLED', 'NO_SHOW'));

ALTER TABLE tickets DROP CONSTRAINT IF EXISTS tickets_check;
ALTER TABLE tickets DROP CONSTRAINT IF EXISTS tickets_lifecycle_check;
ALTER TABLE tickets ADD CONSTRAINT tickets_check CHECK (
    (status = 'WAITING' AND called_at IS NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NULL AND cancelled_at IS NULL AND no_show_at IS NULL AND assigned_operator_id IS NULL)
    OR (status = 'PENDING' AND called_at IS NOT NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NULL AND cancelled_at IS NULL AND no_show_at IS NULL AND assigned_operator_id IS NOT NULL)
    OR (status = 'OPERATING' AND called_at IS NOT NULL AND started_at IS NOT NULL AND completed_at IS NULL AND skipped_at IS NULL AND cancelled_at IS NULL AND no_show_at IS NULL AND assigned_operator_id IS NOT NULL)
    OR (status = 'COMPLETED' AND called_at IS NOT NULL AND started_at IS NOT NULL AND completed_at IS NOT NULL AND skipped_at IS NULL AND cancelled_at IS NULL AND no_show_at IS NULL AND assigned_operator_id IS NOT NULL)
    OR (status = 'SKIPPED' AND called_at IS NOT NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NOT NULL AND cancelled_at IS NULL AND no_show_at IS NULL AND assigned_operator_id IS NOT NULL)
    OR (status = 'CANCELLED' AND called_at IS NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NULL AND cancelled_at IS NOT NULL AND no_show_at IS NULL AND assigned_operator_id IS NULL)
    OR (status = 'NO_SHOW' AND called_at IS NOT NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NULL AND cancelled_at IS NULL AND no_show_at IS NOT NULL AND assigned_operator_id IS NOT NULL)
);
