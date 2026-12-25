-- Turns the demo's last 24 hours of check results into the metrics the
-- master would have shown Prometheus over that time, so the Grafana
-- screenshot has a full day to draw. Used by the Screenshots workflow:
--
--   psql -At -f openmetrics.sql > history.om
--   promtool tsdb create-blocks-from openmetrics history.om data/
\set QUIET on
SET TIME ZONE 'UTC';
CREATE TEMP TABLE grid AS
SELECT t, extract(epoch FROM t)::bigint AS ts
FROM generate_series(date_trunc('minute', now()) - interval '24 hours', now(), interval '2 minutes') t;
CREATE TEMP TABLE svc AS
SELECT s.id, s.status, a.status AS agent_status,
       format('service_id="%s",service_name="%s",service_group="%s",agent="%s",agent_group="%s"',
              s.id, s.name, s.group_name, a.name, g.name) AS labels
FROM services s JOIN agents a ON a.id = s.agent_id JOIN agent_groups g ON g.id = a.agent_group_id;
CREATE TEMP TABLE history AS
SELECT svc.labels, grid.ts, c.response_time, extract(epoch FROM c.checked_at) AS checked
FROM svc CROSS JOIN grid
JOIN LATERAL (
    SELECT response_time, checked_at FROM check_results
    WHERE service_id = svc.id AND checked_at <= grid.t AND checked_at > grid.t - interval '10 minutes'
    ORDER BY checked_at DESC LIMIT 1
) c ON true;

SELECT '# TYPE uptimehub_service_up gauge';
SELECT format('uptimehub_service_up{%s} 1 %s', labels, ts) FROM history ORDER BY labels, ts;
SELECT '# TYPE uptimehub_service_place_up gauge';
SELECT format('uptimehub_service_place_up{service_id="%s",service_name="%s",service_group="%s",agent="%s",agent_group="%s"} %s %s',
              s.id, s.name, s.group_name, a.name, g.name, (p.is_up OR grid.t < p.failing_since)::int, grid.ts)
FROM service_places p JOIN services s ON s.id = p.service_id JOIN agents a ON a.id = p.agent_id JOIN agent_groups g ON g.id = a.agent_group_id
CROSS JOIN grid ORDER BY s.name, a.name, grid.ts;
SELECT '# TYPE uptimehub_service_response_time_seconds gauge';
SELECT format('uptimehub_service_response_time_seconds{%s} %s %s', labels, response_time / 1000.0, ts) FROM history ORDER BY labels, ts;
SELECT '# TYPE uptimehub_service_last_check_timestamp_seconds gauge';
SELECT format('uptimehub_service_last_check_timestamp_seconds{%s} %s %s', labels, checked, ts) FROM history ORDER BY labels, ts;
SELECT '# TYPE uptimehub_service_status gauge';
SELECT format('uptimehub_service_status{%s,status="%s"} %s %s', labels, st, (st = status)::int, ts)
FROM svc CROSS JOIN unnest(ARRAY['up', 'degraded', 'down', 'unknown']) st CROSS JOIN grid ORDER BY labels, st, ts;
SELECT '# TYPE uptimehub_service_uptime_ratio gauge';
SELECT format('uptimehub_service_uptime_ratio{%s,window="30d"} %s %s', svc.labels, u.pct / 100, grid.ts)
FROM svc JOIN LATERAL (
    SELECT avg(uptime_pct) AS pct FROM uptime_aggregations
    WHERE service_id = svc.id AND period_type = 'daily' AND period_start > now() - interval '30 days'
) u ON true CROSS JOIN grid ORDER BY svc.labels, grid.ts;
SELECT '# TYPE uptimehub_agent_up gauge';
SELECT format('uptimehub_agent_up{agent="%s",agent_group="%s"} %s %s', a.name, g.name,
              (a.status = 'active' OR a.last_heartbeat > grid.t)::int, grid.ts)
FROM agents a JOIN agent_groups g ON g.id = a.agent_group_id CROSS JOIN grid ORDER BY a.name, grid.ts;
SELECT '# TYPE uptimehub_open_incidents gauge';
SELECT format('uptimehub_open_incidents %s %s', (SELECT count(*) FROM incidents WHERE resolved_at IS NULL), ts) FROM grid ORDER BY ts;
SELECT '# EOF';
