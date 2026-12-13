CREATE TABLE ticket_feedback (
    ticket_id UUID PRIMARY KEY REFERENCES tickets(id) ON DELETE RESTRICT,
    customer_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    rating INTEGER NOT NULL CHECK (rating BETWEEN 1 AND 5),
    comment TEXT NOT NULL DEFAULT '' CHECK (length(comment) <= 500),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
