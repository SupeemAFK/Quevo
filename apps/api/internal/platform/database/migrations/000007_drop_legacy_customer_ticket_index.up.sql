-- Forward compatibility for UAT databases that already recorded
-- 000005_multi_queue_counters but still carry the abandoned PR #86
-- customer-wide active-ticket index. Multi-queue allows one active ticket per
-- customer per queue, so the legacy global index must be removed explicitly.
DROP INDEX IF EXISTS tickets_one_active_customer;
