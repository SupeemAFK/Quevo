ALTER TABLE service_queues DROP CONSTRAINT service_queues_pause_state;
ALTER TABLE service_queues DROP COLUMN pause_reason, DROP COLUMN resume_at, DROP COLUMN paused_at;
