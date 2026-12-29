-- +goose Up
-- No AI sees a device until a person says so: it may be the router of a customer. Its files are kept, but not
-- released. What was already registered stays as it was.
ALTER TABLE devices ADD COLUMN ai_visible boolean NOT NULL DEFAULT true;
ALTER TABLE devices ALTER COLUMN ai_visible SET DEFAULT false;

CREATE OR REPLACE VIEW mcp_devices AS
SELECT d.id,d.role,s.name AS site,
 CASE WHEN b.mcp_liberado IS FALSE THEN '' ELSE d.name END AS name,
 CASE WHEN b.mcp_liberado IS FALSE THEN '' ELSE d.vendor END AS vendor,
 CASE WHEN b.mcp_liberado IS FALSE THEN '' ELSE d.model END AS model,
 CASE WHEN b.mcp_liberado IS FALSE THEN '' ELSE d.os_version END AS os_version,
 CASE WHEN b.mcp_liberado THEN b.id END AS backup_id,
 CASE WHEN b.mcp_liberado THEN b.version END AS version,
 CASE WHEN b.id IS NULL THEN 'sem_backup'
      WHEN NOT b.mcp_liberado THEN 'aguardando_liberacao'
      WHEN q.status='lendo' AND q.reserved_until<=now()
       THEN CASE WHEN q.delivered='{}' THEN 'pendente' ELSE 'parcial' END
      ELSE coalesce(q.status,'pendente') END AS reading,
 coalesce((SELECT sum(upper(r)-lower(r))*100 FROM unnest(q.delivered) r)
          / nullif(b.line_count,0),0)::int AS coverage
FROM devices d LEFT JOIN sites s ON s.id=d.site_id
LEFT JOIN LATERAL (SELECT id,version,mcp_liberado,line_count FROM backups
 WHERE device_id=d.id ORDER BY version DESC LIMIT 1) b ON true
LEFT JOIN reading_queue q ON q.backup_id=b.id AND b.mcp_liberado
WHERE d.ai_visible;

-- +goose Down
-- Without the column nothing would keep these files from being released again, so they stay held.
CREATE OR REPLACE VIEW mcp_devices AS
SELECT d.id,d.role,s.name AS site,
 CASE WHEN b.mcp_liberado IS FALSE THEN '' ELSE d.name END AS name,
 CASE WHEN b.mcp_liberado IS FALSE THEN '' ELSE d.vendor END AS vendor,
 CASE WHEN b.mcp_liberado IS FALSE THEN '' ELSE d.model END AS model,
 CASE WHEN b.mcp_liberado IS FALSE THEN '' ELSE d.os_version END AS os_version,
 CASE WHEN b.mcp_liberado THEN b.id END AS backup_id,
 CASE WHEN b.mcp_liberado THEN b.version END AS version,
 CASE WHEN b.id IS NULL THEN 'sem_backup'
      WHEN NOT b.mcp_liberado THEN 'aguardando_liberacao'
      WHEN q.status='lendo' AND q.reserved_until<=now()
       THEN CASE WHEN q.delivered='{}' THEN 'pendente' ELSE 'parcial' END
      ELSE coalesce(q.status,'pendente') END AS reading,
 coalesce((SELECT sum(upper(r)-lower(r))*100 FROM unnest(q.delivered) r)
          / nullif(b.line_count,0),0)::int AS coverage
FROM devices d LEFT JOIN sites s ON s.id=d.site_id
LEFT JOIN LATERAL (SELECT id,version,mcp_liberado,line_count FROM backups
 WHERE device_id=d.id ORDER BY version DESC LIMIT 1) b ON true
LEFT JOIN reading_queue q ON q.backup_id=b.id AND b.mcp_liberado;
ALTER TABLE devices DROP COLUMN ai_visible;
