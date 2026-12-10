-- Reverse of 000006_customer_cancellation.
--
-- Preconditions:
--   1. No ticket has status = 'CANCELLED' or, when the operator no-show
--      migration is applied, status = 'NO_SHOW' (delete or migrate those rows
--      first), restoring the narrower status/lifecycle checks would otherwise
--      fail.
--   2. When both 000005_operator_no_show and 000006_customer_cancellation are
--      applied, roll back in reverse migration order: run this 000006 down
--      first, then 000005 down. Reversing 000005 first would leave CANCELLED
--      rows and cancelled_at behind, so its narrower checks could not be
--      restored.
--   3. no_show_at and any other ticket columns are left untouched by this down;
--      000005 down removes no_show_at and ticket_events afterward.

ALTER TABLE tickets DROP CONSTRAINT tickets_check;
ALTER TABLE tickets ADD CONSTRAINT tickets_check CHECK (
    (status = 'WAITING' AND called_at IS NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NULL AND assigned_operator_id IS NULL)
    OR (status = 'PENDING' AND called_at IS NOT NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NULL AND assigned_operator_id IS NOT NULL)
    OR (status = 'OPERATING' AND called_at IS NOT NULL AND started_at IS NOT NULL AND completed_at IS NULL AND skipped_at IS NULL AND assigned_operator_id IS NOT NULL)
    OR (status = 'COMPLETED' AND called_at IS NOT NULL AND started_at IS NOT NULL AND completed_at IS NOT NULL AND skipped_at IS NULL AND assigned_operator_id IS NOT NULL)
    OR (status = 'SKIPPED' AND called_at IS NOT NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NOT NULL AND assigned_operator_id IS NOT NULL)
);

ALTER TABLE tickets DROP CONSTRAINT tickets_status_check;
ALTER TABLE tickets ADD CONSTRAINT tickets_status_check
    CHECK (status IN ('WAITING', 'PENDING', 'OPERATING', 'COMPLETED', 'SKIPPED'));

ALTER TABLE tickets DROP COLUMN cancelled_at;
