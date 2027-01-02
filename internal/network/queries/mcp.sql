-- name: MCPDevices :many
SELECT jsonb_build_object('dispositivo_id',d.id,'nome',d.name,'funcao',d.role,
 'marca',d.vendor,'local',d.site,'situacao',d.reading,'cobertura',d.coverage,
 'backup_id',d.backup_id,'versao_backup',d.version)::jsonb AS item
FROM mcp_devices d WHERE
 (sqlc.arg(site_name)::text='' OR lower(d.site)=lower(sqlc.arg(site_name))) AND
 (sqlc.arg(vendor_name)::text='' OR lower(d.vendor)=lower(sqlc.arg(vendor_name))) AND
 (sqlc.arg(device_role)::text='' OR d.role=sqlc.arg(device_role)) AND
 (sqlc.arg(reading_status)::text='' OR d.reading=sqlc.arg(reading_status)) AND
 (sqlc.arg(path_id)::bigint=0 OR EXISTS (SELECT 1 FROM path_hops h
   WHERE h.path_id=sqlc.arg(path_id) AND h.device_id=d.id))
ORDER BY d.id LIMIT 51 OFFSET sqlc.arg(skip_rows)::int;

-- name: MCPCandidates :many
SELECT id,name::text AS name FROM mcp_devices
WHERE name<>'' AND strpos(lower(name),lower(sqlc.arg(search_name)::text))>0
ORDER BY lower(name)=lower(sqlc.arg(search_name)) DESC,id LIMIT 11;

-- name: MCPVisible :one
SELECT count(*) = cardinality(sqlc.arg(ids)::bigint[]) FROM mcp_devices WHERE id = ANY(sqlc.arg(ids)::bigint[]);

-- name: MCPDevice :one
SELECT jsonb_build_object('dispositivo_id',d.id,'nome',d.name,'funcao',d.role,'local',d.site,
 'marca',d.vendor,'modelo',d.model,'versao',d.os_version,'situacao',d.reading,
 'cobertura',d.coverage,'backup_id',d.backup_id,'versao_backup',d.version,
 'consulta_livre',(SELECT live_query FROM devices x WHERE x.id=d.id),
 'ping',(SELECT jsonb_build_object('situacao',p.state,'desde',p.since,'tempo_ms',p.latency_ms,'medido_em',p.checked_at)
  FROM device_ping p WHERE p.device_id=d.id),
 'inventario',coalesce((SELECT jsonb_object_agg(i.kind,i.total) FROM (
  SELECT kind,count(*) AS total FROM inventory_items WHERE backup_id=d.backup_id GROUP BY kind
 ) i),'{}'),
 'achados_abertos',(SELECT count(*) FROM finding_devices fd JOIN findings f ON f.id=fd.finding_id
 WHERE fd.device_id=d.id AND f.status IN ('aberto','confirmado')))::jsonb AS item
FROM mcp_devices d WHERE d.id=$1;

-- name: MCPText :one
SELECT id,device_id,masked_text,line_count FROM backups
WHERE id=$1 AND mcp_liberado AND device_id IS NOT NULL;

-- name: MCPSearchNext :one
SELECT b.id,d.id AS device_id,b.masked_text FROM mcp_devices d
JOIN backups b ON b.id=d.backup_id AND b.mcp_liberado
WHERE (sqlc.arg(device)::bigint=0 OR d.id=sqlc.arg(device))
 AND d.id>=sqlc.arg(first_id)::bigint
ORDER BY d.id LIMIT 1;

-- name: MCPInventory :many
SELECT jsonb_build_object('dispositivo_id',d.id,'backup_id',b.id,'tipo',i.kind,
 'nome',i.name,'atributos',i.attributes,'padrao_presumido',i.presumed,
 'linha_inicio',i.line_start,'linha_fim',i.line_end)::jsonb AS item
FROM mcp_devices d JOIN backups b ON d.backup_id=b.id AND b.mcp_liberado
JOIN inventory_items i ON i.backup_id=b.id
WHERE (sqlc.arg(device)::bigint=0 OR d.id=sqlc.arg(device))
 AND (sqlc.arg(item_kind)::text='' OR i.kind=sqlc.arg(item_kind))
ORDER BY d.id,i.line_start,i.id LIMIT 51 OFFSET sqlc.arg(skip_rows)::int;

-- name: MCPPaths :many
SELECT jsonb_build_object('caminho_id',p.id,'nome',p.name,'tipo',p.kind,'posicao',p.position,
 'observacao',p.note,'passos',coalesce((SELECT jsonb_agg(jsonb_build_object(
 'posicao',h.position,'dispositivo_id',h.device_id,'nome',d.name,'ligacao_id',h.link_id,
 'situacao',d.reading) ORDER BY h.position)
 FROM path_hops h JOIN mcp_devices d ON d.id=h.device_id WHERE h.path_id=p.id),'[]'))::jsonb AS item
FROM paths p WHERE (sqlc.arg(device)::bigint=0 OR EXISTS(
 SELECT 1 FROM path_hops h WHERE h.path_id=p.id AND h.device_id=sqlc.arg(device)))
ORDER BY p.kind,p.position,p.id LIMIT 51 OFFSET sqlc.arg(skip_rows)::int;

-- name: MCPLinks :many
SELECT jsonb_build_object('ligacao_id',l.id,'dispositivo_a_id',a.id,'nome_a',a.name,
 'interface_a',l.interface_a,'dispositivo_b_id',b.id,'nome_b',b.name,'interface_b',l.interface_b,
 'tipo',l.kind,'papel',l.role,'capacidade_mbps',l.capacity_mbps,
 'observacao',l.note,'origem',l.origin,'situacao',l.status,
 'vista_em',(SELECT max(x.seen_at) FROM link_sightings x WHERE x.link_id=l.id))::jsonb AS item
FROM links l JOIN mcp_devices a ON a.id=l.device_a_id JOIN mcp_devices b ON b.id=l.device_b_id
WHERE l.status IN ('confirmada','sugerida') AND (sqlc.arg(device)::bigint=0 OR
 a.id=sqlc.arg(device) OR b.id=sqlc.arg(device))
ORDER BY l.status,l.id LIMIT 51 OFFSET sqlc.arg(skip_rows)::int;

-- name: MCPLinkPair :many
SELECT * FROM links WHERE device_a_id=$1 AND device_b_id=$2 ORDER BY id;

-- name: MCPFindings :many
SELECT jsonb_build_object('achado_id',f.id,'titulo',f.title,'descricao',f.description,
 'categoria',f.category,'confianca',f.confidence,'severidade',f.severity,'situacao',f.status,
 'risco_acesso',f.access_risk,'impacto',f.impact,
 'dispositivos',(SELECT jsonb_agg(fd.device_id ORDER BY fd.device_id) FROM finding_devices fd WHERE fd.finding_id=f.id),
 'evidencias',(SELECT jsonb_agg(jsonb_build_object('backup_id',e.backup_id,
 'linha_inicio',e.line_start,'linha_fim',e.line_end)) FROM finding_evidences e
 JOIN backups b ON e.backup_id=b.id AND b.mcp_liberado WHERE e.finding_id=f.id))::jsonb AS item
FROM findings f WHERE (sqlc.arg(device)::bigint=0 OR EXISTS(
 SELECT 1 FROM finding_devices fd WHERE fd.device_id=sqlc.arg(device) AND fd.finding_id=f.id))
 AND (sqlc.arg(state)::text='' OR f.status=sqlc.arg(state))
 AND NOT EXISTS(SELECT 1 FROM finding_evidences e JOIN backups b ON e.backup_id=b.id
 WHERE e.finding_id=f.id AND NOT b.mcp_liberado)
 AND NOT EXISTS(SELECT 1 FROM finding_devices fd JOIN devices d ON d.id=fd.device_id
 WHERE fd.finding_id=f.id AND NOT d.ai_visible)
ORDER BY f.id DESC LIMIT 51 OFFSET sqlc.arg(skip_rows)::int;

-- name: MCPStart :one
INSERT INTO analyses(origin,scope,token_id) VALUES ('mcp',$1,$2) RETURNING id;

-- name: MCPFinish :one
UPDATE analyses SET finished_at=now(),summary=$3,not_verified=$4
WHERE id=$1 AND token_id=$2 AND finished_at IS NULL RETURNING id;

-- name: MCPPartialRanges :one
SELECT q.delivered,b.line_count FROM reading_queue q JOIN backups b ON b.id=q.backup_id
WHERE q.backup_id=$1 AND b.mcp_liberado AND q.status='parcial';

-- name: MCPNode :one
-- The node behind a device the AI can see, to read its state on request.
SELECT n.id,d.name,d.live_query FROM mcp_devices m JOIN devices d ON d.id=m.id
JOIN public.nodes n ON n.id=d.node_id AND n.deleted_at IS NULL
WHERE m.id=$1 AND m.backup_id IS NOT NULL;
