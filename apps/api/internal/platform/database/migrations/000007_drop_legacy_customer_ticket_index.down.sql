-- Restore the legacy PR #86 index when rolling back the forward compatibility
-- migration. This can only succeed when no customer has multiple active tickets.
CREATE UNIQUE INDEX IF NOT EXISTS tickets_one_active_customer
    ON tickets (customer_id)
    WHERE status IN ('WAITING', 'PENDING', 'OPERATING');
