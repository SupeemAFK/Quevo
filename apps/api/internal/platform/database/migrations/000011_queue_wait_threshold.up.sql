ALTER TABLE service_queues ADD COLUMN wait_threshold_minutes INTEGER NOT NULL DEFAULT 15
    CHECK (wait_threshold_minutes BETWEEN 1 AND 1440);
