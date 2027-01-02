import { useQuery } from '@tanstack/react-query'
import { FileText, Network, Server } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link } from 'react-router'
import { devicesQuery } from '../components/device-picker'
import { Block, CollectionBadge, EmptyState, Input, Notice, Page, Skeleton, SeverityIcon, Tabs } from '../components/ui'
import { api, query } from '../lib/api'
import { plural } from '../lib/format'
import { useDebounced, useFilters, useTitle } from '../lib/hooks'
import { itemKindLabel, statusLabel, vendorLabel } from '../lib/labels'

/** Highlights what was searched. Text only, never HTML. */
export function Mark({ text, q }) {
  const at = q ? text.toLowerCase().indexOf(q.toLowerCase()) : -1
  if (at < 0) return text
  return <>{text.slice(0, at)}<mark className="rounded-[2px] bg-mark text-ink">{text.slice(at, at + q.length)}</mark><Mark text={text.slice(at + q.length)} q={q} /></>
}

function Hit({ to, icon: Icon, title, detail, children }) {
  return (
    <li className="border-b border-line">
      <Link to={to} className="flex min-h-14 flex-wrap items-center gap-x-3.5 gap-y-2 px-3 py-2 text-sm -outline-offset-2 hover:bg-surface">
        <Icon size={18} className="shrink-0 text-ink-3" aria-hidden />
        <span className="min-w-0 flex-[1_1_14rem]"><span className="block font-mono wrap-anywhere">{title}</span><span className="block text-ink-2">{detail}</span></span>
        {children}
      </Link>
    </li>
  )
}

const List = ({ children }) => <ul className="border-t border-line">{children}</ul>

export default function SearchPage() {
  useTitle('Busca')
  const f = useFilters()
  const [text, setText] = useState(f.get('q'))
  const q = useDebounced(text.trim(), 300)
  const { set } = f
  useEffect(() => set({ q }), [q, set])
  const only = f.get('em')
  const long = q.length > 2
  const names = useQuery({ queryKey: ['search', q], queryFn: ({ signal }) => api('/search' + query({ q }), { signal }), enabled: q.length > 1, placeholderData: (p) => p })
  const configs = useQuery({ queryKey: ['search-config', q], queryFn: ({ signal }) => api('/search/config' + query({ q }), { signal }), enabled: long, placeholderData: (p) => p })
  const list = useQuery(devicesQuery).data?.items ?? []
  const found = q.length > 1 ? names.data : null
  const direct = (found?.devices ?? []).map((d) => ({ ...list.find((x) => x.id === d.id), ...d }))
  // "faxinal 1" also finds POP-FAXINAL-01.
  const similar = useQuery({ queryKey: ['ask', q], queryFn: () => api('/ask', { method: 'POST', body: { text: q } }), enabled: long && Boolean(names.data) && !names.isFetching && names.data.devices.length === 0, retry: false })
  const devices = direct.length ? direct : q.length > 2 && found ? (similar.data?.devices ?? []).map((d) => ({ ...list.find((x) => x.id === d.id), ...d })) : []
  const items = found?.items ?? []
  const findings = found?.findings ?? []
  const lines = long ? (configs.data?.items ?? []) : []
  const parts = [['equipamentos', 'Equipamentos', devices.length], ['enderecos', 'IPs e interfaces', items.length], ['configuracoes', 'Nas configurações', lines.length], ['achados', 'Achados', findings.length]]
  const show = (k, n) => n > 0 && (!only || only === k)
  const waiting = (q.length > 1 && names.isPending) || (long && configs.isPending)
  const error = names.error ?? (long ? configs.error : null)
  const nothing = q.length > 1 && !waiting && !error && parts.every(([k, , n]) => !show(k, n))
  return (
    <Page>
      <div>
        <h1 className="text-xl font-semibold">Busca</h1>
        <label htmlFor="busca" className="mt-2 mb-2 block text-sm text-ink-2">Nome, IP ou qualquer texto das configurações</label>
        {/* The person came here to type. */}
        {/* eslint-disable-next-line jsx-a11y/no-autofocus */}
        <Input id="busca" type="search" autoFocus className="h-12 max-w-[40rem] font-mono text-[1rem]" value={text} maxLength={200} onChange={(e) => setText(e.target.value)} />
        <Tabs label="Onde procurar" className="mt-3" items={[['', 'Tudo', parts.reduce((n, p) => n + p[2], 0)], ...parts].map(([k, label, count]) => ({ label, count, on: only === k, onClick: () => set({ em: k }) }))} />
      </div>
      {error && <Notice tone="danger" title="A busca não terminou">{error.message}</Notice>}
      {q.length < 2 && <p className="text-sm text-ink-2">Digite pelo menos duas letras. Para procurar dentro das configurações, três.</p>}
      {waiting && <div role="status" aria-label="Procurando" className="space-y-2"><Skeleton className="h-14" /><Skeleton className="h-14" /></div>}
      {nothing && <EmptyState title={`Nada encontrado para “${q}”`}>As senhas ficam ocultas, então não dá para procurar por elas.</EmptyState>}
      {show('equipamentos', devices.length) && (
        <Block title={direct.length ? 'Equipamentos' : 'Equipamentos com nome parecido'}>
          <List>{devices.map((d) => <Hit key={d.id} to={`/network/equipamentos/${d.id}`} icon={Server} title={<Mark text={d.name} q={q} />} detail={<>{d.match && d.match !== d.name && <><span className="font-mono"><Mark text={d.match} q={q} /></span> · </>}{[d.site_name, d.vendor && vendorLabel(d.vendor), d.model].filter(Boolean).join(' · ')}</>}>{d.collection && <CollectionBadge status={d.collection.status} />}</Hit>)}</List>
        </Block>
      )}
      {show('enderecos', items.length) && (
        <Block title="IPs e interfaces">
          <List>{items.map((i, n) => <Hit key={n} to={`/network/equipamentos/${i.device.id}?aba=configuracao&linha=${i.line_start}`} icon={Network} title={<Mark text={i.name} q={q} />} detail={<><span className="font-mono">{i.device.name}</span>, {itemKindLabel[i.kind].toLowerCase()}</>} />)}</List>
        </Block>
      )}
      {show('configuracoes', lines.length) && (
        <Block title="Nas configurações atuais">
          <List>{lines.flatMap((h) => h.lines.map((l, n) => <Hit key={`${h.device.id}-${l.number}`} to={`/network/equipamentos/${h.device.id}?aba=configuracao&backup=${h.backup_id}&linha=${l.number}`} icon={FileText} title={<Mark text={l.text.trim()} q={q} />} detail={<><span className="font-mono">{h.device.name}</span>, linha {l.number}{n === h.lines.length - 1 && h.total > h.lines.length && `, e mais ${plural(h.total - h.lines.length, 'linha', 'linhas')} neste equipamento`}</>} />))}</List>
          {configs.data.devices > lines.length && <p className="mt-2 text-sm text-ink-3">Mostrando {lines.length} de {configs.data.devices} equipamentos. Escreva mais para achar menos.</p>}
        </Block>
      )}
      {show('achados', findings.length) && (
        <Block title="Achados da IA">
          <List>{findings.map((x) => <li key={x.id} className="border-b border-line"><Link to={`/network/ia/achados?status=todos&achado=${x.id}`} className="flex min-h-14 items-center gap-3.5 px-3 py-2 text-sm -outline-offset-2 hover:bg-surface"><SeverityIcon severity={x.severity} /><span className="flex-1">{x.title}</span><span className="text-ink-2">{statusLabel[x.status]}</span></Link></li>)}</List>
        </Block>
      )}
    </Page>
  )
}
