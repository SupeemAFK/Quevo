package queue

// This runs in the owner's ticket read so status and position use the same SQL snapshot.
const waitingProgressSQL = `LEFT JOIN LATERAL (
	SELECT rank.position, t.business_date = (now() AT TIME ZONE b.timezone)::date AS current_business_date,
		CASE WHEN sample.amount >= 5
		THEN round((rank.position - 1) * sample.average_seconds / 60)::bigint END AS estimated_minutes
	FROM (
		SELECT 1 + count(*) AS position FROM tickets w
		WHERE w.branch_id = t.branch_id AND w.queue_id = t.queue_id AND w.business_date = t.business_date
			AND w.status = 'WAITING' AND (w.joined_at, w.id) < (t.joined_at, t.id)
	) rank CROSS JOIN (
		SELECT count(*) AS amount, avg(recent.seconds) AS average_seconds FROM (
			SELECT EXTRACT(EPOCH FROM (c.completed_at - c.started_at)) AS seconds
			FROM tickets c
			WHERE t.business_date = (now() AT TIME ZONE b.timezone)::date
				AND c.branch_id = t.branch_id AND c.queue_id = t.queue_id
				AND c.status = 'COMPLETED' AND c.started_at IS NOT NULL AND c.completed_at >= c.started_at
				AND c.completed_at >= now() - make_interval(secs => ?) AND c.completed_at <= now()
			ORDER BY c.completed_at DESC, c.id DESC LIMIT 30
		) recent
	) sample
	WHERE t.status = 'WAITING'
) progress ON true`
