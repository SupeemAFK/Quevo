-- Sprint 2 expansion on top of standalone #16 (#17, F-011/FR-019).
-- Branch-scoped queues, counters, and operator assignments.

CREATE TABLE IF NOT EXISTS service_queues (
    id UUID PRIMARY KEY,
    branch_id UUID NOT NULL,
    service_id UUID NOT NULL,
    name TEXT NOT NULL CHECK (length(trim(name)) > 0 AND length(trim(name)) <= 80),
    active BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (branch_id, id),
    UNIQUE (branch_id, service_id, id),
    FOREIGN KEY (branch_id, service_id) REFERENCES services(branch_id, id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS service_queues_name_unique
    ON service_queues (service_id, lower(trim(name)));

CREATE TABLE IF NOT EXISTS branch_counters (
    id UUID PRIMARY KEY,
    branch_id UUID NOT NULL REFERENCES branches(id) ON DELETE RESTRICT,
    name TEXT NOT NULL CHECK (length(trim(name)) > 0 AND length(trim(name)) <= 80),
    active BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (branch_id, id)
);

CREATE UNIQUE INDEX IF NOT EXISTS branch_counters_name_unique
    ON branch_counters (branch_id, lower(trim(name)));

CREATE TABLE IF NOT EXISTS counter_queues (
    counter_id UUID NOT NULL REFERENCES branch_counters(id) ON DELETE RESTRICT,
    queue_id UUID NOT NULL REFERENCES service_queues(id) ON DELETE RESTRICT,
    PRIMARY KEY (counter_id, queue_id)
);

CREATE TABLE IF NOT EXISTS counter_operators (
    counter_id UUID NOT NULL REFERENCES branch_counters(id) ON DELETE RESTRICT,
    operator_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    PRIMARY KEY (counter_id, operator_id)
);

CREATE TABLE IF NOT EXISTS queue_operators (
    queue_id UUID NOT NULL REFERENCES service_queues(id) ON DELETE RESTRICT,
    operator_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    PRIMARY KEY (queue_id, operator_id)
);

-- Every service keeps a compatible default queue whose ID equals the service ID.
INSERT INTO service_queues (id, branch_id, service_id, name, active)
    SELECT id, branch_id, id, 'Main queue', active FROM services
    ON CONFLICT (id) DO NOTHING;

-- Tickets remain attached to the queue they joined. Existing rows default to the main queue.
ALTER TABLE tickets ADD COLUMN IF NOT EXISTS queue_id UUID;
UPDATE tickets SET queue_id = service_id WHERE queue_id IS NULL;
ALTER TABLE tickets ALTER COLUMN queue_id SET NOT NULL;
-- Replay-safe constraint installation: the UAT replay path may already have
-- these constraints from a previous run of this migration.
ALTER TABLE tickets DROP CONSTRAINT IF EXISTS tickets_queue_branch_fk;
ALTER TABLE tickets ADD CONSTRAINT tickets_queue_branch_fk
    FOREIGN KEY (branch_id, queue_id) REFERENCES service_queues(branch_id, id) ON DELETE RESTRICT;
ALTER TABLE tickets DROP CONSTRAINT IF EXISTS tickets_branch_queue_date_number_unique;
ALTER TABLE tickets ADD CONSTRAINT tickets_branch_queue_date_number_unique
    UNIQUE (branch_id, queue_id, business_date, ticket_number);

-- The abandoned PR #86 expansion installed a customer-wide active-ticket index.
-- It must not survive this replay: multi-queue allows one active ticket per
-- customer per queue, not one across the whole customer.
DROP INDEX IF EXISTS tickets_one_active_customer;
DROP INDEX IF EXISTS tickets_one_active_customer_per_queue;
CREATE UNIQUE INDEX IF NOT EXISTS tickets_one_active_customer_per_queue
    ON tickets (customer_id, branch_id, queue_id, business_date)
    WHERE status IN ('WAITING', 'PENDING', 'OPERATING');

-- Queue sequences are isolated per queue and business date.
ALTER TABLE queue_sequences ADD COLUMN IF NOT EXISTS queue_id UUID;
UPDATE queue_sequences SET queue_id = service_id WHERE queue_id IS NULL;
ALTER TABLE queue_sequences ALTER COLUMN queue_id SET NOT NULL;
ALTER TABLE queue_sequences DROP CONSTRAINT queue_sequences_pkey;
ALTER TABLE queue_sequences ADD PRIMARY KEY (branch_id, queue_id, business_date);
ALTER TABLE queue_sequences DROP CONSTRAINT IF EXISTS queue_sequences_queue_branch_fk;
ALTER TABLE queue_sequences ADD CONSTRAINT queue_sequences_queue_branch_fk
    FOREIGN KEY (branch_id, queue_id) REFERENCES service_queues(branch_id, id) ON DELETE RESTRICT;

-- Backward-compatible inserts that omit queue_id default to the service's main queue.
CREATE OR REPLACE FUNCTION queue_default_queue_id() RETURNS trigger AS $$
BEGIN
    IF NEW.queue_id IS NULL THEN
        NEW.queue_id := NEW.service_id;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS tickets_default_queue_id ON tickets;
CREATE TRIGGER tickets_default_queue_id
    BEFORE INSERT ON tickets
    FOR EACH ROW EXECUTE FUNCTION queue_default_queue_id();

DROP TRIGGER IF EXISTS queue_sequences_default_queue_id ON queue_sequences;
CREATE TRIGGER queue_sequences_default_queue_id
    BEFORE INSERT ON queue_sequences
    FOR EACH ROW EXECUTE FUNCTION queue_default_queue_id();

-- Every service always has a compatible main queue, including services created later.
CREATE OR REPLACE FUNCTION services_create_main_queue() RETURNS trigger AS $$
BEGIN
    INSERT INTO service_queues (id, branch_id, service_id, name, active)
    VALUES (NEW.id, NEW.branch_id, NEW.id, 'Main queue', NEW.active)
    ON CONFLICT (id) DO NOTHING;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS services_create_main_queue ON services;
CREATE TRIGGER services_create_main_queue
    AFTER INSERT ON services
    FOR EACH ROW EXECUTE FUNCTION services_create_main_queue();
