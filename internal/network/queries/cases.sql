-- name: CaseOpen :one
INSERT INTO cases(problem,since,token_id) VALUES ($1,$2,$3) RETURNING id;

-- name: CaseAddDevice :exec
INSERT INTO case_devices(case_id,device_id) VALUES ($1,$2) ON CONFLICT DO NOTHING;

-- name: CaseLock :one
SELECT status FROM cases WHERE id=$1 FOR UPDATE;

-- name: CaseTouch :exec
UPDATE cases SET updated_at=now(),token_id=$2 WHERE id=$1;

-- name: CaseAddCheck :one
INSERT INTO case_checks(case_id,device_id,kind,target,failed) VALUES ($1,$2,$3,$4,$5) RETURNING id;

-- name: CaseCheckResult :execrows
UPDATE case_checks SET result=$3,alert=$4 WHERE id=$1 AND case_id=$2 AND NOT failed;

-- name: CaseClearEvidences :exec
DELETE FROM case_evidences WHERE case_id=$1;

-- name: CaseAddEvidence :exec
INSERT INTO case_evidences(case_id,backup_id,base_backup_id,line_start,line_end,note) VALUES ($1,$2,$3,$4,$5,$6);

-- name: CaseSource :one
SELECT d.id AS device_id,b.version,b.line_count FROM backups b JOIN devices d ON b.device_id=d.id
WHERE b.id=$1 AND b.mcp_liberado AND d.ai_visible FOR SHARE OF b;

-- name: CaseConclude :exec
UPDATE cases SET status='aguardando',token_id=$2,cause=$3,explanation=$4,confidence=$5,fix_commands=$6,
 undo_commands=$7,fix_notes=$8,access_risk=$9,access_risk_note=$10,not_verified=$11,
 concluded_at=now(),updated_at=now() WHERE id=$1;

-- name: CaseVisible :one
-- A case does not exist for the AI when it involves a hidden device or a text that is held.
SELECT EXISTS(SELECT 1 FROM cases c WHERE c.id=$1
 AND NOT EXISTS(SELECT 1 FROM case_devices cd JOIN devices d ON d.id=cd.device_id WHERE cd.case_id=c.id AND NOT d.ai_visible)
 AND NOT EXISTS(SELECT 1 FROM case_evidences e JOIN backups b ON b.id IN (e.backup_id,e.base_backup_id)
  WHERE e.case_id=c.id AND NOT b.mcp_liberado))::boolean;

-- name: MCPCases :many
SELECT jsonb_build_object('caso_id',c.id,'problema',c.problem,'desde',c.since,'situacao',c.status,'causa',c.cause,
 'confianca',c.confidence,'observacao_da_pessoa',c.status_note,'aberto_em',c.created_at,'atualizado_em',c.updated_at,
 'dispositivos',(SELECT jsonb_agg(jsonb_build_object('dispositivo_id',d.id,'nome',d.name) ORDER BY d.id)
  FROM case_devices cd JOIN mcp_devices d ON d.id=cd.device_id WHERE cd.case_id=c.id))::jsonb AS item
FROM cases c WHERE (sqlc.arg(state)::text='' OR c.status=sqlc.arg(state))
 AND (sqlc.arg(device)::bigint=0 OR EXISTS(SELECT 1 FROM case_devices cd WHERE cd.case_id=c.id AND cd.device_id=sqlc.arg(device)))
 AND (sqlc.arg(words)::text='' OR strpos(lower(concat_ws(' ',c.problem,c.cause,c.explanation)),lower(sqlc.arg(words)))>0)
 AND NOT EXISTS(SELECT 1 FROM case_devices cd JOIN devices d ON d.id=cd.device_id WHERE cd.case_id=c.id AND NOT d.ai_visible)
 AND NOT EXISTS(SELECT 1 FROM case_evidences e JOIN backups b ON b.id IN (e.backup_id,e.base_backup_id)
  WHERE e.case_id=c.id AND NOT b.mcp_liberado)
ORDER BY c.updated_at DESC,c.id DESC LIMIT 51 OFFSET sqlc.arg(skip_rows)::int;

-- name: MCPCase :one
SELECT jsonb_build_object('caso_id',c.id,'problema',c.problem,'desde',c.since,'situacao',c.status,'causa',c.cause,
 'explicacao',c.explanation,'confianca',c.confidence,'comandos_correcao',c.fix_commands,'comandos_desfazer',c.undo_commands,
 'notas_correcao',c.fix_notes,'risco_acesso',c.access_risk,'observacao_risco',c.access_risk_note,'nao_verificado',c.not_verified,
 'observacao_da_pessoa',c.status_note,'aberto_em',c.created_at,'concluido_em',c.concluded_at,
 'dispositivos',(SELECT jsonb_agg(jsonb_build_object('dispositivo_id',d.id,'nome',d.name) ORDER BY d.id)
  FROM case_devices cd JOIN mcp_devices d ON d.id=cd.device_id WHERE cd.case_id=c.id),
 'consultas',coalesce((SELECT jsonb_agg(jsonb_build_object('consulta_id',k.id,'dispositivo_id',k.device_id,'consulta',k.kind,
  'alvo',k.target,'falhou',k.failed,'resultado',k.result,'alerta',k.alert,'em',k.at) ORDER BY k.id)
  FROM (SELECT * FROM case_checks WHERE case_id=c.id ORDER BY id DESC LIMIT 40) k),'[]'),
 'evidencias',coalesce((SELECT jsonb_agg(jsonb_build_object('backup_id',e.backup_id,'base_backup_id',e.base_backup_id,
  'linha_inicio',e.line_start,'linha_fim',e.line_end,'observacao',e.note) ORDER BY e.id)
  FROM case_evidences e WHERE e.case_id=c.id),'[]'))::jsonb AS item
FROM cases c WHERE c.id=$1;

-- name: ListCases :many
SELECT c.id,c.problem,c.since,c.status,c.cause,(c.fix_commands<>'')::boolean AS has_fix,c.created_at,c.updated_at,c.concluded_at,
 u.name AS asked_by,coalesce(o.provider,'code')::text AS provider,
 (c.status='investigando' AND c.updated_at>now()-interval '30 minutes')::boolean AS active
FROM cases c JOIN mcp_tokens t ON t.id=c.token_id JOIN users u ON u.id=t.created_by LEFT JOIN oauth_clients o ON o.id=t.client_id
WHERE (sqlc.narg(device_id)::bigint IS NULL OR EXISTS(SELECT 1 FROM case_devices cd WHERE cd.case_id=c.id AND cd.device_id=sqlc.narg(device_id)))
ORDER BY c.status IN ('investigando','aguardando') DESC,c.updated_at DESC,c.id DESC LIMIT 200;

-- name: GetCase :one
SELECT c.*,u.name AS asked_by,coalesce(o.provider,'code')::text AS provider,p.name AS status_by_name,
 (c.status='investigando' AND c.updated_at>now()-interval '30 minutes')::boolean AS active
FROM cases c JOIN mcp_tokens t ON t.id=c.token_id JOIN users u ON u.id=t.created_by
LEFT JOIN oauth_clients o ON o.id=t.client_id LEFT JOIN users p ON p.id=c.status_by WHERE c.id=$1;

-- name: ListCaseDevices :many
SELECT cd.case_id,d.id,d.name,d.role,d.vendor FROM case_devices cd JOIN devices d ON d.id=cd.device_id
WHERE cd.case_id=ANY($1::bigint[]) ORDER BY lower(d.name),d.id;

-- name: ListCaseChecks :many
SELECT k.*,d.name AS device_name FROM case_checks k JOIN devices d ON d.id=k.device_id WHERE k.case_id=$1 ORDER BY k.id;

-- name: ListCaseEvidences :many
SELECT e.*,b.version,b.masked_text,b.line_count,d.id AS device_id,d.name AS device_name,d.role AS device_role,d.vendor AS device_vendor,
 o.version AS base_version,o.masked_text AS base_text
FROM case_evidences e JOIN backups b ON b.id=e.backup_id JOIN devices d ON d.id=b.device_id
LEFT JOIN backups o ON o.id=e.base_backup_id WHERE e.case_id=$1 ORDER BY e.id;

-- name: SetCaseStatus :exec
UPDATE cases SET status=$2,status_note=$3,status_by=$4,status_at=now(),updated_at=now() WHERE id=$1;

-- name: CountOpenCases :one
SELECT count(*)::int FROM cases WHERE status IN ('investigando','aguardando');

-- name: ScrubCases :exec
WITH k AS (
  UPDATE case_checks SET result=replace(result,sqlc.arg(literal)::text,sqlc.arg(mask)::text),target=replace(target,sqlc.arg(literal),sqlc.arg(mask))
  WHERE strpos(result||E'\n'||target,sqlc.arg(literal))>0
), h AS ( -- commands written by the AI
  UPDATE audit_log SET target=replace(target,sqlc.arg(literal),sqlc.arg(mask))
  WHERE action IN ('mcp.comando_executado','mcp.comando_recusado') AND strpos(target,sqlc.arg(literal))>0
), e AS (
  UPDATE case_evidences SET note=replace(note,sqlc.arg(literal),sqlc.arg(mask)) WHERE strpos(note,sqlc.arg(literal))>0
)
UPDATE cases SET
  problem=replace(problem,sqlc.arg(literal),sqlc.arg(mask)),
  since=replace(since,sqlc.arg(literal),sqlc.arg(mask)),
  cause=replace(cause,sqlc.arg(literal),sqlc.arg(mask)),
  explanation=replace(explanation,sqlc.arg(literal),sqlc.arg(mask)),
  fix_commands=replace(fix_commands,sqlc.arg(literal),sqlc.arg(mask)),
  undo_commands=replace(undo_commands,sqlc.arg(literal),sqlc.arg(mask)),
  fix_notes=replace(fix_notes,sqlc.arg(literal),sqlc.arg(mask)),
  access_risk_note=replace(access_risk_note,sqlc.arg(literal),sqlc.arg(mask)),
  not_verified=replace(not_verified,sqlc.arg(literal),sqlc.arg(mask)),
  status_note=replace(status_note,sqlc.arg(literal),sqlc.arg(mask))
WHERE strpos(concat_ws(E'\n',problem,since,cause,explanation,fix_commands,undo_commands,fix_notes,access_risk_note,not_verified,status_note),sqlc.arg(literal))>0;
