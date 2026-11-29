-- Revert multi-queue expansion. Tickets on non-main queues are relocated to their main queue
-- with colliding numbers renumbered deterministically by join time.

-- Remove compatibility triggers before dropping the columns and tables they reference.
DROP TRIGGER IF EXISTS tickets_default_queue_id ON tickets;
DROP TRIGGER IF EXISTS queue_sequences_default_queue_id ON queue_sequences;
DROP TRIGGER IF EXISTS services_create_main_queue ON services;
DROP FUNCTION IF EXISTS queue_default_queue_id();
DROP FUNCTION IF EXISTS services_create_main_queue();

ALTER TABLE queue_sequences DROP CONSTRAINT IF EXISTS queue_sequences_queue_branch_fk;
ALTER TABLE queue_sequences DROP CONSTRAINT queue_sequences_pkey;
-- Collapse per-queue sequences back to per-service, keeping the highest issued
-- number and exactly one row when queues are tied on last_issued.
WITH ranked AS (
    SELECT ctid, row_number() OVER (
        PARTITION BY branch_id, service_id, business_date
        ORDER BY last_issued DESC, queue_id::text
    ) AS rn
    FROM queue_sequences
)
DELETE FROM queue_sequences qs
    USING ranked
    WHERE qs.ctid = ranked.ctid AND ranked.rn > 1;
ALTER TABLE queue_sequences ADD PRIMARY KEY (branch_id, service_id, business_date);
ALTER TABLE queue_sequences DROP COLUMN IF EXISTS queue_id;

DROP INDEX IF EXISTS tickets_one_active_customer_per_queue;
ALTER TABLE tickets DROP CONSTRAINT IF EXISTS tickets_branch_queue_date_number_unique;
ALTER TABLE tickets DROP CONSTRAINT IF EXISTS tickets_queue_branch_fk;
-- Move tickets off non-main queues back to their service's main queue.
UPDATE tickets SET queue_id = service_id WHERE queue_id <> service_id;
-- The old model allowed only one active ticket per customer/service/date. Keep
-- the most advanced ticket. Waiting duplicates were never served, so drop them;
-- called duplicates become SKIPPED while keeping the assignment/call timestamps
-- required by the restored lifecycle check.
WITH ranked AS (
    SELECT ctid, row_number() OVER (
        PARTITION BY customer_id, branch_id, service_id, business_date
        ORDER BY CASE status WHEN 'OPERATING' THEN 0 WHEN 'PENDING' THEN 1 ELSE 2 END,
                 joined_at, id
    ) AS rn
    FROM tickets
    WHERE status IN ('WAITING', 'PENDING', 'OPERATING')
)
DELETE FROM tickets AS t
    USING ranked
    WHERE t.ctid = ranked.ctid AND ranked.rn > 1 AND t.status = 'WAITING';
WITH ranked AS (
    SELECT ctid, row_number() OVER (
        PARTITION BY customer_id, branch_id, service_id, business_date
        ORDER BY CASE status WHEN 'OPERATING' THEN 0 WHEN 'PENDING' THEN 1 ELSE 2 END,
                 joined_at, id
    ) AS rn
    FROM tickets
    WHERE status IN ('PENDING', 'OPERATING')
)
UPDATE tickets AS t
SET status = 'SKIPPED',
    skipped_at = now(),
    started_at = NULL,
    completed_at = NULL
FROM ranked
WHERE t.ctid = ranked.ctid AND ranked.rn > 1;
-- Avoid ticket-number collisions introduced by per-queue numbering before restoring service numbering.
UPDATE tickets SET ticket_number = 'q' || replace(tickets.id::text, '-', '') WHERE EXISTS (
    SELECT 1 FROM tickets other
    WHERE other.id <> tickets.id
      AND other.branch_id = tickets.branch_id
      AND other.service_id = tickets.service_id
      AND other.business_date = tickets.business_date
      AND other.ticket_number = tickets.ticket_number
);
ALTER TABLE tickets DROP COLUMN IF EXISTS queue_id;
CREATE UNIQUE INDEX tickets_one_active_customer_per_queue
    ON tickets (customer_id, branch_id, service_id, business_date)
    WHERE status IN ('WAITING', 'PENDING', 'OPERATING');

DROP TABLE IF EXISTS queue_operators;
DROP TABLE IF EXISTS counter_operators;
DROP TABLE IF EXISTS counter_queues;
DROP TABLE IF EXISTS branch_counters;
DROP TABLE IF EXISTS service_queues;
