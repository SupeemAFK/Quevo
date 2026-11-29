-- Reverse 000005_operator_no_show.
--
-- Preconditions:
--   1. No ticket has status = 'NO_SHOW' (resolve those rows first), restoring the
--      narrower checks would otherwise fail.
--   2. When customer cancellation (000006_customer_cancellation) is applied,
--      roll back in reverse migration order: run 000006 down first, then this
--      000005 down. Reversing 000005 first would leave CANCELLED rows and
--      cancelled_at behind, so the narrower checks could not be restored.
--   3. ticket_events is dropped, no other table references it.

DROP TABLE IF EXISTS ticket_events;

ALTER TABLE tickets DROP CONSTRAINT tickets_status_check;
ALTER TABLE tickets ADD CONSTRAINT tickets_status_check
    CHECK (status IN ('WAITING', 'PENDING', 'OPERATING', 'COMPLETED', 'SKIPPED'));

ALTER TABLE tickets DROP CONSTRAINT tickets_check;
ALTER TABLE tickets ADD CONSTRAINT tickets_check CHECK (
    (status = 'WAITING' AND called_at IS NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NULL AND assigned_operator_id IS NULL)
    OR (status = 'PENDING' AND called_at IS NOT NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NULL AND assigned_operator_id IS NOT NULL)
    OR (status = 'OPERATING' AND called_at IS NOT NULL AND started_at IS NOT NULL AND completed_at IS NULL AND skipped_at IS NULL AND assigned_operator_id IS NOT NULL)
    OR (status = 'COMPLETED' AND called_at IS NOT NULL AND started_at IS NOT NULL AND completed_at IS NOT NULL AND skipped_at IS NULL AND assigned_operator_id IS NOT NULL)
    OR (status = 'SKIPPED' AND called_at IS NOT NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NOT NULL AND assigned_operator_id IS NOT NULL)
);

ALTER TABLE tickets DROP COLUMN no_show_at;
