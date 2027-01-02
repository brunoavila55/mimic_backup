import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '../lib/api'
import { fmtBits } from '../lib/chart'
import { fmtNumber } from '../lib/format'
import { useDebounced } from '../lib/hooks'
import { useSession } from '../lib/session'
import { Chart } from './chart'
import { canManageAccess, snmpRefresh } from './snmp'
import { Button, checkboxClass, cx, Dialog, Field, Input, Notice, Section, Select, useAction } from './ui'

export const zabbixQuery = { queryKey: ['snmp', 'zabbix'], queryFn: () => api('/zabbix') }

/** The address as a person knows it, without the file of the API. */
export const zabbixAddress = (url) => url.replace(/\/api_jsonrpc\.php$/, '')

export function ZabbixDialog({ server, onClose, onSaved }) {
  const { run, busy } = useAction()
  const [f, setF] = useState({ name: server?.name ?? '', url: server ? zabbixAddress(server.url) : '', token: '', any_certificate: server?.any_certificate ?? false })
  const [problem, setProblem] = useState('') // in the form, because it is about what was typed
  const set = (k) => (e) => setF({ ...f, [k]: e.target.value })
  const save = async (e) => {
    e.preventDefault()
    setProblem('')
    const r = await run(() => api(server ? `/zabbix/${server.id}` : '/zabbix', { method: server ? 'PUT' : 'POST', body: f }).catch((x) => { setProblem(x.message); throw x }), { refresh: snmpRefresh, success: (x) => `Conectado ao Zabbix ${x.version}.` })
    if (r) { onSaved?.(r.id); onClose() }
  }
  return (
    <Dialog title={server ? 'Editar servidor Zabbix' : 'Novo servidor Zabbix'} onClose={onClose} footer={<><Button onClick={onClose}>Cancelar</Button><Button look="primary" type="submit" form="servidor-zabbix" busy={busy}>Testar e salvar</Button></>}>
      <form id="servidor-zabbix" onSubmit={save} className="space-y-4">
        <Field label="Nome" hint="Para reconhecer na lista, como Zabbix Huawei.">{(p) => <Input {...p} required maxLength={60} value={f.name} onChange={set('name')} />}</Field>
        <Field label="Endereço" hint="O mesmo que você abre no navegador.">{(p) => <Input {...p} type="url" required className="font-mono" placeholder="https://zabbix.exemplo.com/zabbix" value={f.url} onChange={set('url')} />}</Field>
        {f.url.startsWith('http://') && <p className="text-sm text-pretty text-warn">Sem HTTPS, o token passa aberto pela rede. Use só dentro da sua rede.</p>}
        <Field label="Token da API" hint={server ? 'Vazio mantém o atual, se o endereço for o mesmo.' : 'No Zabbix, em Usuários, Tokens de API. Use um usuário que só lê, com acesso aos grupos desejados.'}>{(p) => <Input {...p} type="password" autoComplete="new-password" className="font-mono" required={!server} value={f.token} onChange={set('token')} />}</Field>
        {f.url.startsWith('https://') && <label className="flex items-start gap-3 text-sm"><input type="checkbox" aria-label="Aceitar certificado próprio" className={cx(checkboxClass, 'mt-0.5')} checked={f.any_certificate} onChange={(e) => setF({ ...f, any_certificate: e.target.checked })} /><span>Aceitar certificado próprio<span className="block text-xs text-ink-2">O Mimic deixa de conferir se é mesmo o seu servidor. Use só dentro da sua rede.</span></span></label>}
        {problem && <Notice tone="warn" title="Não deu para conectar">{problem}</Notice>}
        <p className="text-sm text-ink-2">Funciona com o Zabbix 6, 7 e 8. O Mimic só lê.</p>
      </form>
    </Dialog>
  )
}

/** Chooses which host of a Zabbix a device is. */
export function HostForm({ id, name, metrics, onDone }) {
  const { user } = useSession()
  const servers = useQuery(zabbixQuery)
  const { run, busy } = useAction()
  const [server, setServer] = useState(metrics.zabbix?.id ?? '')
  const [words, setWords] = useState(metrics.zabbix?.host_name ?? name)
  const [host, setHost] = useState(metrics.zabbix ? { id: metrics.zabbix.host_id, name: metrics.zabbix.host_name } : null)
  const [creating, setCreating] = useState(false)
  const list = servers.data?.items ?? []
  const chosen = server || (list.length === 1 ? list[0].id : '')
  const search = useDebounced(words.trim(), 300)
  const q = useQuery({ queryKey: ['zabbix', chosen, 'hosts', search], queryFn: ({ signal }) => api(`/zabbix/${chosen}/hosts?search=${encodeURIComponent(search)}`, { signal }), enabled: Boolean(chosen), placeholderData: keepPreviousData, retry: false })
  const found = q.data?.items ?? []
  const save = async (e) => {
    e.preventDefault()
    const body = { devices: [{ device_id: Number(id), host_id: host.id, host_name: host.name }] }
    if (await run(() => api(`/zabbix/${chosen}/devices`, { method: 'POST', body }), { refresh: snmpRefresh, success: 'Ligado ao Zabbix. A primeira leitura leva alguns segundos.' })) onDone?.()
  }
  return (
    <>
      <form onSubmit={save} className="max-w-xl space-y-4">
        {servers.data && !list.length && <Notice title="Falta um servidor Zabbix">{canManageAccess(user) ? 'Conecte o servidor uma vez e use em todos os equipamentos dele.' : 'Peça a quem administra o Mimic para conectar um em Configurações, Monitoramento.'}</Notice>}
        <div className="flex flex-wrap items-end gap-2">
          {list.length > 0 && <Field label="Servidor" className="min-w-48 flex-1">{(p) => <Select {...p} required value={chosen} onChange={(e) => { setServer(Number(e.target.value)); setHost(null) }}><option value="" disabled>Escolha</option>{list.map((z) => <option key={z.id} value={z.id}>{z.name}</option>)}</Select>}</Field>}
          {canManageAccess(user) && <Button onClick={() => setCreating(true)}>Novo servidor</Button>}
        </div>
        {chosen && (
          <div>
            <Field label="Host no Zabbix">{(p) => <Input {...p} type="search" placeholder="Nome do host" value={words} onChange={(e) => setWords(e.target.value)} />}</Field>
            {q.isError ? <p role="alert" className="mt-2 text-sm text-danger">{q.error.message}</p> : (
              <ul className="mt-2 max-h-64 overflow-y-auto rounded-panel border border-line">
                {found.map((h) => (
                  <li key={h.id} className="border-b border-line last:border-0">
                    <label className="flex min-h-11 items-center gap-3 px-4 py-1.5 text-sm">
                      <input type="radio" name="host" aria-label={h.name} className="size-4 accent-(--action)" checked={host?.id === h.id} onChange={() => setHost(h)} />
                      <span className="min-w-0 flex-1"><span className="block truncate font-medium">{h.name}</span><span className="block truncate font-mono text-xs text-ink-2">{[h.host !== h.name && h.host, ...h.ips].filter(Boolean).join(' · ')}</span></span>
                    </label>
                  </li>
                ))}
                {!found.length && <li className="px-4 py-3 text-sm text-ink-2">{q.isFetching ? 'Procurando' : 'Nenhum host com esse nome. Tente só uma parte dele.'}</li>}
              </ul>
            )}
          </div>
        )}
        <div className="flex gap-2"><Button look="primary" type="submit" busy={busy} disabled={!chosen || !host}>{metrics.source === 'zabbix' ? 'Salvar' : 'Ligar'}</Button>{metrics.source && <Button onClick={onDone}>Cancelar</Button>}</div>
      </form>
      {creating && <ZabbixDialog onClose={() => setCreating(false)} onSaved={(z) => { setServer(z); setHost(null) }} />}
    </>
  )
}

const compact = new Intl.NumberFormat('pt-BR', { notation: 'compact', maximumSignificantDigits: 4 })
const withUnit = (units) => (v) => (v === null || v === undefined ? 'Sem valor' : units === 'bps' ? fmtBits(v) : `${fmtNumber(Math.round(v * 100) / 100)}${units ? ` ${units}` : ''}`)

/** Anything else that Zabbix measures in the device. */
export function OtherItems({ id, hours }) {
  const [words, setWords] = useState('')
  const [item, setItem] = useState(null)
  const search = useDebounced(words.trim(), 300)
  const q = useQuery({ queryKey: ['metrics', id, 'items', search], queryFn: ({ signal }) => api(`/devices/${id}/items?search=${encodeURIComponent(search)}`, { signal }), enabled: search.length > 1, placeholderData: keepPreviousData, retry: false })
  const h = useQuery({ queryKey: ['metrics', id, 'item', item?.id, hours], queryFn: ({ signal }) => api(`/devices/${id}/items/${item.id}/history?hours=${hours}`, { signal }), enabled: Boolean(item), refetchInterval: 60_000, placeholderData: (old, before) => (before?.queryKey[3] === item?.id ? old : undefined), retry: false })
  const points = h.data?.series[item?.id] ?? []
  const fmt = withUnit(item?.units)
  return (
    <Section title="Outros itens do Zabbix">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.6fr)]">
        <div>
          <Input type="search" aria-label="Procurar item" placeholder="BGP, ONU, sessões" value={words} onChange={(e) => setWords(e.target.value)} />
          {q.isError && <p role="alert" className="mt-2 text-sm text-danger">{q.error.message}</p>}
          {search.length > 1 && q.data && (
            <ul className="mt-2 max-h-64 overflow-y-auto">
              {q.data.items.map((i) => (
                <li key={i.id}><button type="button" aria-pressed={item?.id === i.id} onClick={() => setItem(i)} className={cx('flex min-h-11 w-full items-center justify-between gap-3 border-b border-line px-2 py-1.5 text-left text-sm hover:bg-surface-2', item?.id === i.id && 'bg-selected')}><span className="min-w-0 wrap-anywhere">{i.name}</span><span className="tnum shrink-0 text-ink-2">{withUnit(i.units)(i.value)}</span></button></li>
              ))}
              {!q.data.items.length && <li className="py-3 text-sm text-ink-2">Nenhum item com esse nome.</li>}
            </ul>
          )}
        </div>
        <div className="min-w-0">
          {!item ? <p className="grid h-40 place-items-center text-center text-sm text-ink-2">Procure e escolha um item para ver o gráfico.</p> : (
            <>
              <h3 className="text-sm text-ink-2 wrap-anywhere">{item.name}</h3>
              <p className="tnum mt-1 mb-3 text-2xl font-bold tracking-tight">{fmt(h.data?.item.value ?? item.value)}</p>
              {points.length > 0
                ? <Chart label={`${item.name}. Use as setas para ler os valores.`} series={[{ name: item.name, color: 'var(--chart-1)', points }]} from={h.data.from} to={h.data.to} step={h.data.step} scale={{ room: Math.max(1, Math.abs(points.at(-1)[2]) / 10) }} fmt={fmt} axis={(v) => (item.units === 'bps' ? fmtBits(v) : compact.format(v))} height={200} changes={h.data.changes.map((c) => Date.parse(c.uploaded_at) / 1000)} />
                : <p className="grid h-40 place-items-center text-center text-sm text-ink-2">{h.isError ? h.error.message : h.isPending ? 'Lendo o histórico' : 'O Zabbix não guarda histórico deste item no período.'}</p>}
            </>
          )}
        </div>
      </div>
    </Section>
  )
}
