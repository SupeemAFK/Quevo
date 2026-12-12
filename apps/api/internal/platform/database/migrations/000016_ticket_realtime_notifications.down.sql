DROP TRIGGER IF EXISTS ticket_handoffs_notify_queue_update ON ticket_handoffs;
DROP TRIGGER IF EXISTS ticket_events_notify_queue_update ON ticket_events;
DROP FUNCTION IF EXISTS notify_quevo_ticket_handoff();
DROP FUNCTION IF EXISTS notify_quevo_ticket_event();
