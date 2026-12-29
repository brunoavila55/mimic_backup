import { useQuery, useQueryClient } from '@tanstack/react-query'
import { CircleCheck, ClipboardPaste, Clock, Equal, FileUp, KeyRound, LoaderCircle, OctagonAlert, Upload } from 'lucide-react'
import { useRef, useState } from 'react'
import { Link } from 'react-router'
import { BackupDialog, PASTED } from '../components/backup-dialog'
import { DevicePicker } from '../components/device-picker'
import { Button, buttonClass, CommandBlock, cx, EmptyState, Notice, PageHeader, Section, useAction, useToast } from '../components/ui'
import { api } from '../lib/api'
import { fmtAgo, plural } from '../lib/format'
import { useFilters, useTitle } from '../lib/hooks'
import { holdLabel, vendorLabel } from '../lib/labels'
import { MAX_FILES, useUploads } from '../lib/uploads'

/** Which device a file belongs to: suggested ones as buttons, the rest by search. */
function ChooseDevice({ backup, onDone }) {
  const { run, busy } = useAction()
  const [picked, setPicked] = useState(null)
  const send = async (body) => {
    const r = await run(() => api(`/backups/${backup.id}/device`, { method: 'POST', body }), { refresh: ['pending', 'devices', 'overview'] })
    if (r) onDone(r)
  }
  const suggested = backup.hostname || backup.filename.replace(/\.[^.]+$/, '')
  return (
    <div className="mt-2 flex flex-wrap items-center gap-2">
      {backup.candidates.map((d) => (
        <Button key={d.id} size="sm" disabled={busy} onClick={() => send({ device_id: d.id })}>É o <span className="font-mono">{d.name}</span></Button>
      ))}
      <div className="flex w-full max-w-sm gap-2">
        <DevicePicker aria-label="Equipamento deste arquivo" className="flex-1" value={picked} onChange={setPicked} onCreate={(name) => send({ create: { name, vendor: backup.vendor } })} />
        <Button disabled={!picked || busy} onClick={() => send({ device_id: picked })}>Usar</Button>
      </div>
      {(backup.hostname || backup.filename !== PASTED) && (
        <Button size="sm" look="quiet" className="text-action" disabled={busy} onClick={() => send({ create: { name: suggested, vendor: backup.vendor } })}>
          Criar “{suggested}”
        </Button>
      )}
    </div>
  )
}

const outcomeText = { novo: 'Equipamento novo', nova_versao: 'Nova versão', sem_mudanca: 'Sem mudança desde o último envio' }

function Item({ item }) {
  const { retry, setBackup } = useUploads()
  const b = item.backup
  const choosing = item.outcome === 'precisa_escolher'
  let icon = <Clock size={18} className="text-ink-3" aria-hidden />
  let text = 'Esperando a vez'
  if (item.state === 'enviando') {
    icon = <LoaderCircle size={18} className="animate-spin text-action" aria-hidden />
    text = 'Enviando'
  } else if (item.state === 'falhou') {
    icon = <OctagonAlert size={18} className="text-danger" aria-hidden />
    text = item.error
  } else if (item.state === 'pronto') {
    const hold = b.hold
    icon = hold ? <KeyRound size={18} className="text-warn" aria-hidden /> : item.outcome === 'sem_mudanca' ? <Equal size={18} className="text-ink-3" aria-hidden /> : <CircleCheck size={18} className="text-ok" aria-hidden />
    text = choosing ? holdLabel.escolher_equipamento : hold ? `${outcomeText[item.outcome]}. ${holdLabel[hold]}` : item.outcome === 'sem_mudanca' ? outcomeText.sem_mudanca : `${outcomeText[item.outcome]}, ${b.mcp_liberado ? 'na fila de leitura' : 'oculto da IA'}`
  }
  return (
    <li className="flex gap-3 border-b border-line px-4 py-3 last:border-0">
      <span className="mt-0.5 shrink-0">{icon}</span>
      <div className="min-w-0 flex-1">
        <p className="flex flex-wrap items-baseline gap-x-3">
          <span className="font-mono text-sm font-medium wrap-anywhere">{item.name}</span>
          {b && <span className="text-xs text-ink-2">{vendorLabel(b.vendor)}{b.device && <> · <Link to={`/network/equipamentos/${b.device.id}`} className="font-mono text-action hover:underline">{b.device.name}</Link></>}</span>}
        </p>
        <p className={cx('text-sm', item.state === 'falhou' ? 'text-danger' : 'text-ink-2')}>{text}</p>
        {item.code === 'backup_mikrotik' && <div className="mt-2 max-w-md"><CommandBlock label="No terminal do MikroTik" text="/export file=backup" /></div>}
        {choosing && <ChooseDevice backup={b} onDone={(r) => setBackup(r.backup, r.outcome)} />}
      </div>
      {item.state === 'falhou' && <Button size="sm" onClick={() => retry(item)}>Tentar de novo</Button>}
      {item.state === 'pronto' && b.hold && !choosing && <Link to={`/network/conferir/${b.id}`} className={buttonClass('secondary', 'sm')}>Conferir</Link>}
    </li>
  )
}

/** One review per brand releases the others, so ask for that instead of one per file. */
function ReviewByVendor() {
  const { data } = useQuery({ queryKey: ['pending'], queryFn: () => api('/backups/pending') })
  const brands = new Map()
  for (const b of data?.items ?? []) {
    if (b.hold !== 'marca_nova' || !b.vendor) continue
    const g = brands.get(b.vendor)
    if (g) g.count++
    else brands.set(b.vendor, { first: b, count: 1 })
  }
  if (![...brands.values()].some((g) => g.count > 1)) return null
  return (
    <Section title="Confira um arquivo de cada marca" flush>
      <p className="px-4 pt-3 text-sm text-ink-2">Ao liberar um, os outros da mesma marca são liberados junto. Os que tiverem trecho suspeito continuam esperando você.</p>
      <ul className="py-1.5">
        {[...brands].map(([vendor, g]) => (
          <li key={vendor} className="flex items-center gap-3 px-4 py-2">
            <KeyRound size={18} className="shrink-0 text-warn" aria-hidden />
            <p className="min-w-0 flex-1 text-sm"><span className="font-medium">{vendorLabel(vendor)}</span> <span className="text-ink-2">{plural(g.count, 'arquivo esperando', 'arquivos esperando')}</span></p>
            <Link to={`/network/conferir/${g.first.id}`} className={buttonClass('primary', 'sm')} aria-label={`Conferir um arquivo ${vendorLabel(vendor)}`}>Conferir um</Link>
          </li>
        ))}
      </ul>
    </Section>
  )
}

function Pending() {
  const { items: uploads } = useUploads()
  const client = useQueryClient()
  const q = useQuery({ queryKey: ['pending'], queryFn: () => api('/backups/pending') })
  const shown = new Set(uploads.filter((u) => u.backup).map((u) => u.backup.id))
  const items = (q.data?.items ?? []).filter((b) => !shown.has(b.id))
  if (!items.length) return null
  return (
    <Section title={`Esperando você (${items.length})`} flush>
      <ul className="max-h-[60dvh] overflow-y-auto">
        {items.map((b) => (
          <li key={b.id} className="flex items-start gap-3 border-b border-line px-4 py-3 last:border-0">
            <KeyRound size={18} className="mt-0.5 shrink-0 text-warn" aria-hidden />
            <div className="min-w-0 flex-1">
              <p className="font-mono text-sm font-medium wrap-anywhere">{b.device?.name ?? b.filename}</p>
              <p className="text-sm text-ink-2">{holdLabel[b.hold]} · {vendorLabel(b.vendor)} · {fmtAgo(b.uploaded_at)}</p>
              {b.hold === 'escolher_equipamento' && <ChooseDevice backup={b} onDone={() => client.invalidateQueries({ queryKey: ['pending'] })} />}
            </div>
            {b.hold !== 'escolher_equipamento' && <Link to={`/network/conferir/${b.id}`} className={buttonClass('secondary', 'sm')}>Conferir</Link>}
          </li>
        ))}
      </ul>
    </Section>
  )
}

export default function UploadPage() {
  useTitle('Enviar backups')
  const { items, add, clearDone } = useUploads()
  const input = useRef(null)
  const toast = useToast()
  const [filter, setFilter] = useState('')
  const [pasting, setPasting] = useState(false)
  const params = useFilters()
  const forDevice = Number(params.get('equipamento')) || null
  const count = (f) => items.filter(f).length
  const groups = [
    ['', 'Todos', () => true],
    ['falhas', 'Com erro', (i) => i.state === 'falhou'],
    ['atencao', 'Para conferir', (i) => i.state === 'pronto' && Boolean(i.backup.hold)],
    ['prontos', 'Prontos', (i) => i.state === 'pronto' && !i.backup.hold],
  ]
  const active = count((i) => i.state === 'esperando' || i.state === 'enviando')
  const visible = items.filter(groups.find((g) => g[0] === filter)[2])
  const pick = (e) => {
    const { skipped } = add(e.target.files)
    if (skipped) toast(`São até ${MAX_FILES} arquivos por vez. ${skipped} ficaram de fora.`, { tone: 'danger' })
    e.target.value = ''
  }
  return (
    <>
      <PageHeader title="Enviar backups" />
      <div className="max-w-4xl space-y-4 px-4 pb-8 lg:px-6">
        <div className="flex flex-col items-center rounded-panel border-2 border-dashed border-line-strong bg-surface px-6 py-9 text-center">
          <Upload size={28} strokeWidth={1.6} className="mb-2 text-action" aria-hidden />
          <p className="font-semibold">Arraste os arquivos para qualquer lugar da tela</p>
          <p className="mt-0.5 mb-4 text-sm text-ink-2">Um .txt por equipamento, até {MAX_FILES} de uma vez</p>
          <div className="flex flex-wrap justify-center gap-2">
            <Button look="primary" icon={FileUp} onClick={() => input.current.click()}>Escolher arquivos</Button>
            <Button icon={ClipboardPaste} onClick={() => setPasting(true)}>Colar texto</Button>
          </div>
          <input ref={input} type="file" multiple hidden accept=".txt,.rsc,.cfg,.log,.conf,.backup,text/plain" onChange={pick} />
        </div>

        {!active && <ReviewByVendor />}
        {items.length > 0 && (
          <Section
            title={active ? `Enviando, faltam ${active} de ${items.length}` : `${plural(items.length, 'arquivo enviado', 'arquivos enviados')}`}
            action={!active && <Button size="sm" look="quiet" onClick={clearDone}>Limpar lista</Button>}
            flush
          >
            <div role="status" className="sr-only">{active ? '' : 'Envio terminado'}</div>
            <div role="group" aria-label="Mostrar" className="flex gap-4 overflow-x-auto border-b border-line px-4 text-sm whitespace-nowrap">
              {groups.filter(([k, , f]) => k !== 'falhas' || filter === k || count(f) > 0).map(([k, l, f]) => (
                <button key={k} type="button" aria-pressed={filter === k} onClick={() => setFilter(k)} className={cx('-mb-px border-b-2 py-2.5 font-medium', filter === k ? 'border-action' : k === 'falhas' ? 'border-transparent text-danger' : 'border-transparent text-ink-2 hover:text-ink')}>
                  {l} <span className="tnum font-normal text-ink-2">{count(f)}</span>
                </button>
              ))}
            </div>
            {visible.length ? (
              <ul className="max-h-[65dvh] overflow-y-auto">{visible.map((i) => <Item key={i.id} item={i} />)}</ul>
            ) : (
              <EmptyState title="Nada aqui" />
            )}
          </Section>
        )}
        <Pending />
        <Notice title="As senhas são trocadas por códigos antes de a IA ler">
          O primeiro arquivo de cada marca, e qualquer um com trecho suspeito, só é liberado depois que você confere. IPs, nomes e descrições não são escondidos.
        </Notice>
      </div>
      {(pasting || forDevice) && (
        <BackupDialog
          key={forDevice}
          deviceId={forDevice}
          onClose={() => {
            setPasting(false)
            if (forDevice) params.set({ equipamento: null })
          }}
        />
      )}
    </>
  )
}
