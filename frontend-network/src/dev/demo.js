import { setTransport } from '../lib/api'
import { SEVERITIES } from '../lib/labels'
import { ago, buildDevices, configText, findingSeed, inventory, linkSeed, pathSeed, ref, sites } from './data'

/** In-memory backend that follows docs/api.md closely enough to drive every screen. */
export function createDemo({ devices: total = 60, empty = false, loggedIn = true } = {}) {
  const devices = empty ? [] : buildDevices(total)
  const dev = (id) => devices.find((d) => d.id === Number(id))
  const links = empty
    ? []
    : linkSeed.map(([a, ia, b, ib, kind, role, cap, status, reason = ''], i) => ({
        id: i + 1, device_a: ref(dev(a)), interface_a: ia, device_b: ref(dev(b)), interface_b: ib, kind, role,
        capacity_mbps: cap, note: '', origin: status === 'sugerida' ? 'deduzida' : 'usuario', status, reason, updated_at: ago(30),
      }))
  if (!empty) {
    for (const d of devices.slice(12)) {
      const up = d.id % 2 ? dev(10) : dev(11)
      if (d.id % 9 === 0) continue
      links.push({ id: links.length + 1, device_a: ref(up), interface_a: '', device_b: ref(d), interface_b: '', kind: 'fibra', role: 'principal', capacity_mbps: null, note: '', origin: 'usuario', status: 'confirmada', reason: '', updated_at: ago(50) })
    }
  }
  const pairLink = (a, b) => links.find((l) => l.status === 'confirmada' && [l.device_a.id, l.device_b.id].sort().join() === [a, b].sort().join())
  const makePath = (id, name, kind, ids, note = '') => ({
    id, name, kind, position: id, note,
    hops: ids.map((d, i) => {
      const next = ids[i + 1]
      const link = next && pairLink(d, next)
      return { position: i, device: ref(dev(d)), link_id: link?.id ?? null, missing_link: Boolean(next && !link) }
    }),
  })
  let positions = []
  let paths = empty ? [] : pathSeed.map(([n, k, ids], i) => makePath(i + 1, n, k, ids))
  const findings = empty ? [] : findingSeed.map((f) => ({ ...f, deviceIds: f.devices }))
  const users = [{ id: 1, username: 'ana', name: 'Ana Souza', created_at: ago(900), disabled_at: null }]
  const tokens = []
  let nextId = 1000
  const text = new Map()
  const lines = (id) => {
    if (!text.has(id)) text.set(id, configText(dev(id).name))
    return text.get(id)
  }

  const open = (f) => f.status === 'aberto' || f.status === 'confirmado'
  const worst = (l) => SEVERITIES.find((s) => l.some((f) => f.severity === s)) ?? null
  const ofDevice = (id) => findings.filter((f) => open(f) && f.deviceIds.includes(id))
  const deviceView = (d) => ({
    ...d,
    open_findings: ofDevice(d.id).length,
    worst_severity: worst(ofDevice(d.id)),
    link_count: links.filter((l) => l.status === 'confirmada' && (l.device_a.id === d.id || l.device_b.id === d.id)).length,
    path_kind: ['principal', 'reserva'].find((k) => paths.some((p) => p.kind === k && p.hops.some((h) => h.device.id === d.id))) ?? null,
  })
  const summary = (f) => ({
    id: f.id, title: f.title, severity: f.severity, category: f.category, confidence: f.confidence, status: f.status, access_risk: f.access_risk,
    devices: f.deviceIds.map((i) => ref(dev(i))), site_names: [...new Set(f.deviceIds.map((i) => dev(i).site_name).filter(Boolean))],
    created_at: f.created_at, updated_at: f.updated_at,
  })
  const detail = (f) => ({
    ...summary(f), description: f.description, impact: f.impact, fix_commands: f.fix_commands, undo_commands: f.undo_commands, fix_notes: f.fix_notes,
    access_risk_note: f.access_risk_note, status_reason: f.status_reason, status_by_name: f.previous ? 'Ana Souza' : null, status_at: f.previous ? ago(0) : null,
    previous_status: f.previous ?? null, check_id: '',
    evidences: f.evidences.map(([d, a, b, note], i) => {
      const from = Math.max(1, a - 3)
      return { id: f.id * 10 + i, kind: 'config', device: ref(dev(d)), backup_id: 100 + d, backup_version: 3, is_current: true, line_start: a, line_end: b, note, excerpt: { from, lines: lines(d).slice(from - 1, b + 3) } }
    }),
  })
  const backup = (d, extra) => ({
    id: 100 + d.id, device: ref(d), version: 3, filename: `${d.name}.txt`, vendor: d.vendor, hostname: d.hostname, uploaded_by_name: 'Ana Souza', uploaded_at: d.last_backup_at,
    line_count: 1200, mcp_liberado: d.reading !== 'aguardando_liberacao', released_at: null, mask_count: 3, suspicion_count: d.reading === 'aguardando_liberacao' ? 1 : 0,
    hold: d.reading === 'aguardando_liberacao' ? 'trecho_suspeito' : null, candidates: [], ...extra,
  })
  const count = (list) => Object.fromEntries(SEVERITIES.map((s) => [s, list.filter((f) => f.severity === s).length]))
  const suspicion = { line: 33, start: 0, end: 21, reason: 'Texto longo que parece uma chave' }

  const routes = [
    ['GET', '/session', () => (loggedIn ? { user: { ...users[0], role: 'Administrator', can_write: true, can_audit: true, can_manage_users: true } } : [401, 'sem_sessao', 'Entre com seu usuário para continuar.'])],
    ['POST', '/auth/login', () => ({ user: { ...users[0], role: 'Administrator', can_write: true, can_audit: true, can_manage_users: true } })],
    ['POST', '/auth/logout', () => null],
    ['GET', '/mcp-tokens', () => ({ items: tokens, mcp_url: 'https://rede.example.com/mcp' })],
    ['GET', '/oauth/request', () => ({ provider: 'chatgpt', can_write: true })],
    ['POST', '/oauth/request', () => ({ redirect: '/conectar?ia=chatgpt' })],
    ['POST', '/mcp-tokens', ({ body }) => {
      const t = { id: ++nextId, ...body, created_at: ago(0), last_used_at: null, revoked_at: null, created_by: 1, created_by_name: 'Ana Souza', provider: null }
      tokens.unshift(t)
      setTimeout(() => (t.last_used_at = new Date().toISOString()), 8000)
      return { ...body, id: t.id, token: 'mimic_exemplo-nao-e-um-token-real' }
    }],
    ['POST', '/mcp-tokens/(\\d+)/revoke', ({ id }) => ((tokens.find((t) => t.id === id).revoked_at = ago(0)), null)],
    ['GET', '/audit', () => ({ items: [{ id: 1, at: ago(2), action: 'login', target: '', detail: {}, user_name: 'Ana Souza', token_name: null }], has_more: false })],
    ['GET', '/redaction-rules', () => ({ items: empty ? [] : [{ id: 1, name: 'auth-token=', key_prefix: 'auth-token=', has_literal: true, created_by_name: 'Ana Souza', created_at: ago(80) }] })],
    ['DELETE', '/redaction-rules/(\\d+)', () => null],
    ['GET', '/overview', () => {
      const active = findings.filter(open)
      const by = (r) => devices.filter((d) => d.reading === r).length
      const stale = devices.filter((d) => d.last_backup_at && Date.now() - new Date(d.last_backup_at) > 30 * 86400e3)
      return {
        attention: active.slice(0, 6).map(summary), counts: count(active),
        paths: paths.map((p) => {
          const inPath = active.filter((f) => f.deviceIds.some((i) => p.hops.some((h) => h.device.id === i)))
          return {
            id: p.id, name: p.name, kind: p.kind, worst_severity: worst(inPath), open_findings: inPath.length,
            unread: p.hops.filter((h) => !['lido', 'sem_backup'].includes(dev(h.device.id).reading)).length,
            hops: p.hops.map((h) => ({ device: h.device, reading: dev(h.device.id).reading, worst_severity: worst(ofDevice(h.device.id)) })),
          }
        }),
        reading: { total: devices.length, lido: by('lido'), parcial: by('parcial'), lendo: by('lendo'), pendente: by('pendente'), aguardando_liberacao: by('aguardando_liberacao'), sem_backup: by('sem_backup') },
        sites: [...sites, { id: null, name: 'Sem local' }].map((s) => {
          const l = devices.filter((d) => d.site_id === s.id)
          const bad = l.filter((d) => ofDevice(d.id).length)
          return { ...s, device_count: l.length, affected_count: bad.length, worst_severity: worst(bad.flatMap((d) => ofDevice(d.id))) }
        }).filter((s) => s.device_count),
        stale_backups: stale.slice(0, 10).map((d) => ({ device: ref(d), last_backup_at: d.last_backup_at })), stale_total: stale.length,
        onboarding: { has_backups: !empty, has_primary_path: !empty, mcp_connected: !empty, has_findings: !empty },
      }
    }],
    ['GET', '/search', ({ params }) => {
      const q = params.get('q').toLowerCase()
      return {
        devices: devices.filter((d) => d.name.includes(q)).slice(0, 8).map(ref),
        items: empty ? [] : inventory.filter((i) => i.name.includes(q)).map((i) => ({ device: ref(dev(3)), kind: i.kind, name: i.name, line_start: i.line_start })),
        findings: findings.filter((f) => f.title.toLowerCase().includes(q)).slice(0, 8).map(summary),
        paths: paths.filter((p) => p.name.toLowerCase().includes(q)),
      }
    }],
    ['GET', '/findings', ({ params }) => {
      const list = (k) => params.get(k)?.split(',').filter(Boolean)
      const st = list('status')
      const sev = list('severity')
      const q = (params.get('q') ?? '').toLowerCase()
      const base = findings.filter((f) => (!st || st.includes(f.status)) && (!params.get('device_id') || f.deviceIds.includes(Number(params.get('device_id')))) &&
        (!params.get('site_id') || f.deviceIds.some((i) => dev(i).site_id === Number(params.get('site_id')))) && f.title.toLowerCase().includes(q))
      const items = base.filter((f) => !sev || sev.includes(f.severity))
      return { items: items.map(summary), next_cursor: null, total: items.length, counts: count(base) }
    }],
    ['GET', '/findings/(\\d+)', ({ id }) => detail(findings.find((f) => f.id === id))],
    ['POST', '/findings/(\\d+)/status', ({ id, body }) => {
      const f = findings.find((x) => x.id === id)
      Object.assign(f, { previous: f.status, status: body.status, status_reason: body.reason ?? '' })
      return null
    }],
    ['POST', '/findings/(\\d+)/undo', ({ id }) => {
      const f = findings.find((x) => x.id === id)
      Object.assign(f, { status: f.previous, previous: null, status_reason: '' })
      return null
    }],
    ['GET', '/sites', () => ({ items: empty ? [] : sites.map((s) => ({ ...s, device_count: devices.filter((d) => d.site_id === s.id).length })) })],
    ['POST', '/sites', ({ body }) => (sites.push({ id: ++nextId, name: body.name }), { id: nextId, name: body.name, device_count: 0 })],
    ['GET', '/devices', () => ({ items: devices.map(deviceView) })],
    ['POST', '/devices', ({ body }) => {
      const d = { id: ++nextId, vendor: '', model: '', os_version: '', serial: '', hostname: '', role: 'outro', site_id: null, site_name: null, reading: 'sem_backup', coverage: 0, last_backup_at: null, current_backup_id: null, ...body }
      devices.push(d)
      return deviceView(d)
    }],
    ['POST', '/devices/site', ({ body }) => {
      const s = sites.find((x) => x.id === body.site_id)
      for (const i of body.device_ids) Object.assign(dev(i), { site_id: s?.id ?? null, site_name: s?.name ?? null })
      return { updated: body.device_ids.length }
    }],
    ['PUT', '/map/positions/(\\d+)', ({ id, body }) => ((positions = [...positions.filter((p) => p.device_id !== id), { device_id: id, ...body }]), null)],
    ['DELETE', '/map/positions/(\\d+)', ({ id }) => ((positions = positions.filter((p) => p.device_id !== id)), null)],
    ['DELETE', '/map/positions', () => ((positions = []), null)],
    ['GET', '/devices/(\\d+)', ({ id }) => ({ ...deviceView(dev(id)), addresses: [], paths: paths.filter((p) => p.hops.some((h) => h.device.id === id)) })],
    ['PATCH', '/devices/(\\d+)', ({ id, body }) => deviceView(Object.assign(dev(id), body))],
    ['GET', '/devices/(\\d+)/backups', ({ id }) => ({ items: dev(id).current_backup_id ? [backup(dev(id)), backup(dev(id), { id: 5000 + id, version: 2, uploaded_at: ago(900) })] : [] })],
    ['GET', '/devices/(\\d+)/inventory', ({ id }) => ({ backup_id: dev(id).current_backup_id, items: dev(id).coverage ? inventory : [] })],
    ['GET', '/devices/(\\d+)/interfaces', () => ({ items: ['ether1', 'sfp-sfpplus1', 'sfp-sfpplus2', 'sfp-sfpplus4', 'vlan-transito'] })],
    ['GET', '/backups/pending', () => ({ items: devices.filter((d) => d.reading === 'aguardando_liberacao').map((d) => backup(d)) })],
    ['POST', '/backups', ({ form }) => {
      const name = form.get('file').name
      if (name.endsWith('.backup')) return [422, 'backup_mikrotik', 'Este é um .backup binário do MikroTik. No terminal dele, rode /export file=nome e envie o arquivo .rsc ou .txt gerado.']
      const d = devices[(nextId++) % Math.max(1, devices.length)]
      const r = nextId % 4
      if (r === 0) return { outcome: 'precisa_escolher', backup: backup(d, { device: null, filename: name, hold: 'escolher_equipamento', mcp_liberado: false, candidates: devices.slice(0, 3).map(ref) }) }
      return { outcome: ['', 'nova_versao', 'sem_mudanca', 'novo'][r], backup: backup(d, { filename: name }) }
    }],
    ['GET', '/backups/(\\d+)', ({ id }) => backup(dev(id - 100))],
    ['POST', '/backups/(\\d+)/device', ({ id, body }) => ({ outcome: 'nova_versao', backup: backup(dev(body.device_id ?? 1), { id }) })],
    ['GET', '/backups/(\\d+)/text', ({ id, params }) => {
      const all = lines(id > 5000 ? id - 5000 : id - 100)
      const from = Number(params.get('from') ?? 1)
      return { backup_id: id, line_count: all.length, from, lines: all.slice(from - 1, from - 1 + Number(params.get('limit') ?? 2000)), masks: [], suspicions: dev(id - 100)?.reading === 'aguardando_liberacao' ? [suspicion] : [] }
    }],
    ['POST', '/backups/(\\d+)/release', ({ id }) => ((dev(id - 100).reading = 'pendente'), { released_ids: [id] })],
    ['POST', '/backups/(\\d+)/mask', ({ id }) => ({ rule_id: 1, reprocessed: devices.length, backup: backup(dev(id - 100), { suspicion_count: 0 }) })],
    ['POST', '/backups/(\\d+)/dismiss', ({ id }) => backup(dev(id - 100), { suspicion_count: 0 })],
    ['GET', '/backups/(\\d+)/diff', () => ({ hunks: [{ lines: [{ op: ' ', old_line: 9, new_line: 9, text: 'set [ find default-name=ether1 ] comment="cgnat-01 gerencia"' }, { op: '-', old_line: 10, new_line: null, text: 'set [ find default-name=sfp-sfpplus1 ] comment="core-01" mtu=9000' }, { op: '+', old_line: null, new_line: 10, text: 'set [ find default-name=sfp-sfpplus1 ] comment="core-01" mtu=1500' }] }] })],
    ['GET', '/queue', () => {
      const q = devices.filter((d) => ['pendente', 'lendo', 'parcial', 'lido'].includes(d.reading))
      const n = (s) => q.filter((d) => d.reading === s).length
      const order = { lendo: 0, parcial: 1, pendente: 2, lido: 3 }
      return {
        counts: { pendente: n('pendente'), lendo: n('lendo'), parcial: n('parcial'), lido: n('lido') },
        items: q.sort((a, b) => order[a.reading] - order[b.reading]).map((d, i) => ({ id: d.id, backup_id: 100 + d.id, device: ref(d), status: d.reading, coverage: d.coverage, position: i + 1, path_name: paths.find((p) => p.hops.some((h) => h.device.id === d.id))?.name ?? null, reserved_until: null, boosted: false })),
      }
    }],
    ['POST', '/queue/(\\d+)/boost', () => null],
    ['GET', '/links', ({ params }) => ({ items: links.filter((l) => l.status !== 'rejeitada' && (!params.get('device_id') || [l.device_a.id, l.device_b.id].includes(Number(params.get('device_id'))))) })],
    ['POST', '/links', ({ body }) => {
      if (body.device_a_id === body.device_b_id) return [422, 'mesmo_equipamento', 'Escolha dois equipamentos diferentes.']
      if (pairLink(body.device_a_id, body.device_b_id) && !body.interface_a) return [409, 'ligacao_repetida', 'Esta ligação já existe.']
      const l = { id: ++nextId, device_a: ref(dev(body.device_a_id)), device_b: ref(dev(body.device_b_id)), interface_a: body.interface_a ?? '', interface_b: body.interface_b ?? '', kind: body.kind ?? 'outro', role: body.role ?? 'principal', capacity_mbps: body.capacity_mbps ?? null, note: body.note ?? '', origin: 'usuario', status: 'confirmada', reason: '', updated_at: ago(0) }
      links.unshift(l)
      return l
    }],
    ['PATCH', '/links/(\\d+)', ({ id, body }) => Object.assign(links.find((l) => l.id === id), body)],
    ['DELETE', '/links/(\\d+)', ({ id }) => (links.splice(links.findIndex((l) => l.id === id), 1), null)],
    ['POST', '/links/(\\d+)/(confirm|reject)', ({ id, m }) => ((links.find((l) => l.id === id).status = m[2] === 'confirm' ? 'confirmada' : 'rejeitada'), null)],
    ['POST', '/links/suggest', () => ({ created: 0 })],
    ['GET', '/paths', () => ({ items: paths })],
    ['POST', '/paths', ({ body }) => {
      const p = makePath(++nextId, body.name, body.kind, body.device_ids, body.note)
      paths.push(p)
      return p
    }],
    ['PATCH', '/paths/(\\d+)', ({ id, body }) => {
      const i = paths.findIndex((p) => p.id === id)
      const old = paths[i]
      paths[i] = makePath(id, body.name ?? old.name, body.kind ?? old.kind, body.device_ids ?? old.hops.map((h) => h.device.id))
      return paths[i]
    }],
    ['DELETE', '/paths/(\\d+)', ({ id }) => ((paths = paths.filter((p) => p.id !== id)), null)],
    ['POST', '/paths/order', ({ body }) => (paths.sort((a, b) => body.ids.indexOf(a.id) - body.ids.indexOf(b.id)), null)],
    ['GET', '/map', () => {
      const live = links.filter((l) => l.status !== 'rejeitada')
      const linked = new Set(live.filter((l) => l.status === 'confirmada').flatMap((l) => [l.device_a.id, l.device_b.id]))
      return { devices: devices.map(deviceView), links: live, paths, sites, positions, unlinked_ids: devices.filter((d) => !linked.has(d.id)).map((d) => d.id) }
    }],
    ['GET', '/logs/status', () => ({ enabled: false, listen: ':5514', retention_days: 30, max_gb: 20, used_bytes: 0, dropped: [], unknown_sources: [], main_path_devices: [] })],
  ]

  return async (path, init = {}) => {
    const url = new URL(path, 'http://demo')
    const method = init.method ?? 'GET'
    await new Promise((r) => setTimeout(r, method === 'GET' ? 60 : 150))
    const reply = (status, data) => new Response(status === 204 ? null : JSON.stringify(data), { status, headers: { 'Content-Type': 'application/json' } })
    for (const [m, pattern, handler] of routes) {
      const match = m === method && url.pathname.match(new RegExp(`^${pattern}$`))
      if (!match) continue
      const form = init.body instanceof FormData ? init.body : null
      const out = handler({ id: Number(match[1]), m: match, params: url.searchParams, body: !form && init.body ? JSON.parse(init.body) : {}, form })
      if (Array.isArray(out)) return reply(out[0], { error: { code: out[1], message: out[2] } })
      return out === null || out === undefined ? reply(204) : reply(200, out)
    }
    return reply(404, { error: { code: 'nao_encontrado', message: `Sem dados de exemplo para ${method} ${url.pathname}` } })
  }
}

export function startDemo() {
  const p = new URLSearchParams(window.location.search)
  setTransport(createDemo({ empty: p.has('vazio'), loggedIn: !p.has('sair'), devices: Number(p.get('n')) || 60 }))
}
