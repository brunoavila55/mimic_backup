-- name: QueueTarget :one
SELECT b.id, d.id AS device_id, b.version, b.masked_text
FROM backups b JOIN devices d ON d.id=b.device_id
WHERE b.id=$1 AND b.mcp_liberado AND NOT EXISTS (
 SELECT 1 FROM backups newer WHERE newer.device_id=d.id AND newer.version>b.version
) FOR UPDATE OF d;

-- name: QueueInsert :one
INSERT INTO reading_queue (backup_id) VALUES ($1)
ON CONFLICT DO NOTHING RETURNING id;

-- name: QueuePrevious :one
SELECT b.id, b.masked_text, q.delivered
FROM reading_queue q JOIN backups b ON b.id=q.backup_id
WHERE b.device_id=$1 AND b.version<$2 AND b.mcp_liberado
ORDER BY b.version DESC LIMIT 1 FOR UPDATE OF q;

-- name: QueueRetire :exec
DELETE FROM reading_queue q USING backups b
WHERE b.id=q.backup_id AND b.device_id=$1 AND b.version<$2;

-- name: QueueCarry :exec
UPDATE reading_queue SET base_backup_id=$2, delivered=$3 WHERE backup_id=$1;

-- name: QueueCopyItems :exec
INSERT INTO inventory_items(backup_id,kind,name,attributes,presumed,line_start,line_end)
SELECT sqlc.arg(new_id), i.kind,i.name,i.attributes,i.presumed,
       i.line_start + s.delta, i.line_end + s.delta
FROM inventory_items i
JOIN (SELECT unnest(sqlc.arg(starts)::int[]) AS first_line,
             unnest(sqlc.arg(ends)::int[]) AS last_line,
             unnest(sqlc.arg(deltas)::int[]) AS delta) s
  ON i.line_start BETWEEN s.first_line AND s.last_line AND i.line_end<=s.last_line
WHERE i.backup_id=sqlc.arg(old_id)
ON CONFLICT DO NOTHING;

-- name: QueueReprioritize :exec
-- Rank all hops, including devices that do not have a queue entry yet.
-- Concurrent uploads therefore assign comparable priorities in separate transactions.
WITH hops AS (
 SELECT h.device_id, row_number() OVER (ORDER BY p.kind,p.position,h.position,p.id) AS rank
 FROM paths p JOIN path_hops h ON p.id=h.path_id
), ranked AS (
 SELECT q.id, coalesce(path.rank, (SELECT count(*) FROM hops) +
   coalesce(array_position(ARRAY['core','borda','bng','cgnat','olt','switch','acesso'],d.role),8))::int AS priority
 FROM reading_queue q JOIN backups b ON b.id=q.backup_id JOIN devices d ON d.id=b.device_id
 LEFT JOIN (SELECT device_id, min(rank) AS rank FROM hops GROUP BY device_id) path ON path.device_id=d.id
 WHERE b.mcp_liberado
)
UPDATE reading_queue q SET priority=r.priority FROM ranked r
WHERE q.id=r.id AND q.priority<>r.priority;

-- name: QueueReserve :one
WITH candidate AS (
 SELECT r.id FROM reading_queue r JOIN backups b ON b.id=r.backup_id
 WHERE b.mcp_liberado AND (r.status IN ('pendente','parcial') OR
     (r.status='lendo' AND r.reserved_until<=now()))
 AND NOT EXISTS (SELECT 1 FROM backups n WHERE n.device_id=b.device_id AND n.version>b.version)
 ORDER BY r.boosted_at DESC NULLS LAST,r.priority,r.id
 LIMIT 1 FOR UPDATE OF r SKIP LOCKED
)
UPDATE reading_queue q SET status='lendo', reserved_by=$1,reservation_id=gen_random_uuid(),
 reserved_until=now()+interval '30 minutes',finished_at=NULL
FROM candidate c WHERE q.id=c.id RETURNING q.*;

-- name: QueueRenew :one
UPDATE reading_queue q SET reserved_until=now()+interval '30 minutes'
FROM backups b WHERE q.backup_id=b.id AND b.mcp_liberado
 AND q.reservation_id=$1 AND q.reserved_by=$2 AND q.reserved_until>now() AND q.status='lendo'
 AND NOT EXISTS (SELECT 1 FROM backups n WHERE n.device_id=b.device_id AND n.version>b.version)
RETURNING q.*;

-- name: QueueInfo :one
SELECT d.id AS device_id,d.name,d.role,d.vendor,b.line_count,b.version
FROM backups b JOIN devices d ON d.id=b.device_id WHERE b.id=$1 AND b.mcp_liberado;

-- name: QueueDeliver :execrows
UPDATE reading_queue q SET delivered=q.delivered + int4multirange(int4range(sqlc.arg(first_line)::int,sqlc.arg(last_line)::int,'[]')),
 reserved_until=now()+interval '30 minutes'
FROM backups b WHERE q.backup_id=b.id AND b.mcp_liberado AND b.id=sqlc.arg(backup_id)
 AND q.reservation_id=sqlc.arg(reservation_id) AND q.reserved_by=sqlc.arg(token_id)
 AND q.status='lendo' AND q.reserved_until>now()
 AND sqlc.arg(first_line)>=1 AND sqlc.arg(last_line) BETWEEN sqlc.arg(first_line) AND b.line_count
 AND NOT EXISTS (SELECT 1 FROM backups n WHERE n.device_id=b.device_id AND n.version>b.version);

-- name: QueueFinish :exec
UPDATE reading_queue SET status=$2,finished_at=now(),reservation_id=NULL,reserved_by=NULL,
 reserved_until=NULL,boosted_at=NULL WHERE id=$1;

-- name: QueueList :many
SELECT q.id,q.backup_id,d.id AS device_id,d.name,d.vendor,d.role,b.line_count,
 CASE WHEN q.status='lendo' AND q.reserved_until<=now()
 THEN CASE WHEN q.delivered='{}' THEN 'pendente' ELSE 'parcial' END ELSE q.status END::text AS status,
 q.delivered,q.boosted_at,q.reserved_until,
 COALESCE((SELECT p.name FROM paths p JOIN path_hops h ON p.id=h.path_id WHERE h.device_id=d.id
  ORDER BY p.kind,p.position,h.position LIMIT 1),'')::text AS path_name
FROM reading_queue q JOIN backups b ON b.id=q.backup_id JOIN devices d ON d.id=b.device_id
WHERE b.mcp_liberado AND NOT EXISTS (SELECT 1 FROM backups n WHERE n.device_id=d.id AND n.version>b.version)
ORDER BY q.status='lido', q.boosted_at DESC NULLS LAST,q.priority,q.id;

-- name: QueueBoost :execrows
UPDATE reading_queue q SET boosted_at=clock_timestamp() FROM backups b
WHERE q.id=$1 AND q.status<>'lido' AND b.id=q.backup_id AND b.mcp_liberado;

-- name: QueueExpire :exec
-- Other screens read the persisted status. Do not block active readers.
WITH expired AS (
 SELECT id FROM reading_queue WHERE status='lendo' AND reserved_until<=now()
 FOR UPDATE SKIP LOCKED
)
UPDATE reading_queue q SET reservation_id=NULL,reserved_by=NULL,reserved_until=NULL,
 status=CASE WHEN q.delivered='{}' THEN 'pendente' ELSE 'parcial' END
FROM expired e WHERE q.id=e.id;
