CREATE INDEX tickets_waiting_queue_order_idx
    ON tickets (branch_id, queue_id, business_date, joined_at, id) WHERE status = 'WAITING';
CREATE INDEX tickets_completed_queue_time_idx
    ON tickets (branch_id, queue_id, completed_at DESC, id DESC) WHERE status = 'COMPLETED';
