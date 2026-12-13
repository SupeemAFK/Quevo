DROP TRIGGER ticket_handoffs_notify_queue_update ON ticket_handoffs;
CREATE TRIGGER ticket_handoffs_notify_queue_update
AFTER INSERT ON ticket_handoffs
FOR EACH ROW
EXECUTE FUNCTION notify_quevo_ticket_handoff();

DROP TRIGGER ticket_events_notify_queue_update ON ticket_events;
CREATE TRIGGER ticket_events_notify_queue_update
AFTER INSERT ON ticket_events
FOR EACH ROW
EXECUTE FUNCTION notify_quevo_ticket_event();

DROP FUNCTION notify_quevo_queue_update();
