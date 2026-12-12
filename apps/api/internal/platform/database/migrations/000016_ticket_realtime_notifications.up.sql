CREATE FUNCTION notify_quevo_ticket_event() RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
	ticket_record RECORD;
BEGIN
	SELECT id, customer_id, queue_id
	INTO ticket_record
	FROM tickets
	WHERE id = NEW.ticket_id;

	PERFORM pg_notify(
		'quevo_queue_updates',
		json_build_object(
			'customerId', ticket_record.customer_id::text,
			'queueId', ticket_record.queue_id::text,
			'ticketId', ticket_record.id::text
		)::text
	);
	RETURN NEW;
END;
$$;

CREATE FUNCTION notify_quevo_ticket_handoff() RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
	ticket_record RECORD;
BEGIN
	SELECT id, customer_id, queue_id
	INTO ticket_record
	FROM tickets
	WHERE id = NEW.ticket_id;

	PERFORM pg_notify(
		'quevo_queue_updates',
		json_build_object(
			'customerId', ticket_record.customer_id::text,
			'queueId', ticket_record.queue_id::text,
			'ticketId', ticket_record.id::text
		)::text
	);
	RETURN NEW;
END;
$$;

CREATE TRIGGER ticket_events_notify_queue_update
AFTER INSERT ON ticket_events
FOR EACH ROW
EXECUTE FUNCTION notify_quevo_ticket_event();

CREATE TRIGGER ticket_handoffs_notify_queue_update
AFTER INSERT ON ticket_handoffs
FOR EACH ROW
EXECUTE FUNCTION notify_quevo_ticket_handoff();
