-- Revert multi-queue expansion. Tickets on non-main queues are relocated to their main queue
-- with colliding numbers renumbered deterministically by join time.

ALTER TABLE queue_sequences DROP CONSTRAINT IF EXISTS queue_sequences_queue_branch_fk;
ALTER TABLE queue_sequences DROP CONSTRAINT queue_sequences_pkey;
-- Collapse per-queue sequences back to per-service, keeping the highest issued number.
DELETE FROM queue_sequences qs
    USING queue_sequences keep
    WHERE qs.branch_id = keep.branch_id
      AND qs.service_id = keep.service_id
      AND qs.business_date = keep.business_date
      AND keep.last_issued > qs.last_issued;
ALTER TABLE queue_sequences ADD PRIMARY KEY (branch_id, service_id, business_date);
ALTER TABLE queue_sequences DROP COLUMN IF EXISTS queue_id;

DROP INDEX IF EXISTS tickets_one_active_customer_per_queue;
ALTER TABLE tickets DROP CONSTRAINT IF EXISTS tickets_branch_queue_date_number_unique;
ALTER TABLE tickets DROP CONSTRAINT IF EXISTS tickets_queue_branch_fk;
-- Move tickets off non-main queues back to their service's main queue.
UPDATE tickets SET queue_id = service_id WHERE queue_id <> service_id;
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
