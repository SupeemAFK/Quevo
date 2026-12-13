ALTER TABLE service_queues ADD COLUMN paused_at TIMESTAMPTZ;
ALTER TABLE service_queues ADD COLUMN resume_at TIMESTAMPTZ;
ALTER TABLE service_queues ADD COLUMN pause_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE service_queues ADD CONSTRAINT service_queues_pause_state CHECK (
    length(pause_reason) <= 200 AND
    (paused_at IS NOT NULL OR (resume_at IS NULL AND pause_reason = '')) AND
    (resume_at IS NULL OR resume_at > paused_at)
);
