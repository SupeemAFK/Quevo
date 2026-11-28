ALTER TABLE tickets ADD COLUMN cancelled_at TIMESTAMPTZ;

ALTER TABLE tickets DROP CONSTRAINT tickets_status_check;
ALTER TABLE tickets ADD CONSTRAINT tickets_status_check
    CHECK (status IN ('WAITING', 'PENDING', 'OPERATING', 'COMPLETED', 'SKIPPED', 'CANCELLED'));

ALTER TABLE tickets DROP CONSTRAINT tickets_check;
ALTER TABLE tickets ADD CONSTRAINT tickets_lifecycle_check CHECK (
    (status = 'WAITING' AND called_at IS NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NULL AND cancelled_at IS NULL AND assigned_operator_id IS NULL)
    OR (status = 'PENDING' AND called_at IS NOT NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NULL AND cancelled_at IS NULL AND assigned_operator_id IS NOT NULL)
    OR (status = 'OPERATING' AND called_at IS NOT NULL AND started_at IS NOT NULL AND completed_at IS NULL AND skipped_at IS NULL AND cancelled_at IS NULL AND assigned_operator_id IS NOT NULL)
    OR (status = 'COMPLETED' AND called_at IS NOT NULL AND started_at IS NOT NULL AND completed_at IS NOT NULL AND skipped_at IS NULL AND cancelled_at IS NULL AND assigned_operator_id IS NOT NULL)
    OR (status = 'SKIPPED' AND called_at IS NOT NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NOT NULL AND cancelled_at IS NULL AND assigned_operator_id IS NOT NULL)
    OR (status = 'CANCELLED' AND called_at IS NULL AND started_at IS NULL AND completed_at IS NULL AND skipped_at IS NULL AND cancelled_at IS NOT NULL AND assigned_operator_id IS NULL)
);
