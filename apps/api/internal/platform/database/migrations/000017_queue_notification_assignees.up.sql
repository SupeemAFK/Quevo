CREATE FUNCTION notify_quevo_queue_update() RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
	PERFORM pg_notify(
		'quevo_queue_updates',
		json_build_object(
			'customerId', customer_id::text,
			'queueId', queue_id::text,
			'ticketId', id::text,
			'assignedOperatorId', assigned_operator_id::text
		)::text
	)
	FROM tickets
	WHERE id = NEW.ticket_id;
	RETURN NEW;
END;
$$;

DROP TRIGGER ticket_events_notify_queue_update ON ticket_events;
CREATE TRIGGER ticket_events_notify_queue_update
AFTER INSERT ON ticket_events
FOR EACH ROW
EXECUTE FUNCTION notify_quevo_queue_update();

DROP TRIGGER ticket_handoffs_notify_queue_update ON ticket_handoffs;
CREATE TRIGGER ticket_handoffs_notify_queue_update
AFTER INSERT ON ticket_handoffs
FOR EACH ROW
EXECUTE FUNCTION notify_quevo_queue_update();
