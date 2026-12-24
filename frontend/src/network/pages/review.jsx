import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, EyeOff, LockOpen, ShieldCheck } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { ConfigViewer } from '../components/config-viewer'
import { Button, buttonClass, Dialog, ErrorState, IconButton, Notice, QueryState, Select, useAction } from '../components/ui'
import { api } from '../lib/api'
import { fmtNumber, plural } from '../lib/format'
import { useTitle } from '../lib/hooks'
import { VENDORS, vendorLabel } from '../lib/labels'
import { useUploads } from '../lib/uploads'
import { useConfigText } from '../lib/use-config-text'

const codePoints = (s) => Array.from(s).length

/** Position of the text selection, when it stays inside one line of the configuration. */
function selectionSpan() {
  const sel = window.getSelection()
  if (!sel || sel.isCollapsed || !sel.rangeCount) return null
  const range = sel.getRangeAt(0)
  const point = (node, offset) => {
    const el = node.nodeType === Node.TEXT_NODE ? node.parentElement : node
    const piece = el?.closest('[data-start]')
    const line = el?.closest('[data-line]')
    if (!line) return null
    if (!piece) return { line: Number(line.dataset.line), at: 0 }
    const inside = node.nodeType === Node.TEXT_NODE ? codePoints(node.data.slice(0, offset)) : offset ? codePoints(piece.textContent) : 0
    return { line: Number(line.dataset.line), at: Number(piece.dataset.start) + inside }
  }
  const a = point(range.startContainer, range.startOffset)
  const b = point(range.endContainer, range.endOffset)
  if (!a || !b) return null
  if (a.line !== b.line) return { multiline: true }
  return b.at > a.at ? { line: a.line, start: a.at, end: b.at, text: sel.toString() } : null
}

function Review({ backup }) {
  const client = useQueryClient()
  const navigate = useNavigate()
  const { run, busy } = useAction()
  const { setBackup, markReleased } = useUploads()
  useEffect(() => { setBackup(backup) }, [backup, setBackup])
  const text = useConfigText(backup.id, backup.line_count)
  // Suspicions of the whole file, to walk through them.
  const all = useQuery({
    queryKey: ['text', backup.id, 'suspicions'],
    queryFn: async () => {
      const found = []
      for (let from = 1; from <= backup.line_count; from += 5000) found.push(...(await api(`/backups/${backup.id}/text?from=${from}&limit=5000`)).suspicions)
      return found
    },
  })
  const suspicions = all.data ?? []
  const [index, setIndex] = useState(0)
  const [goTo, setGoTo] = useState(null)
  const [selection, setSelection] = useState(null)
  const [asking, setAsking] = useState(false)
  const current = suspicions[Math.min(index, suspicions.length - 1)]

  const show = useCallback((i, list) => {
    setIndex(i)
    if (list[i]) setGoTo({ line: list[i].line })
  }, [])
  const [walked, setWalked] = useState(null)
  if (all.data && walked !== all.data) {
    // First load or reprocessed file: go to the first suspicious part.
    setWalked(all.data)
    setIndex(0)
    if (all.data[0]) setGoTo({ line: all.data[0].line })
  }
  useEffect(() => {
    const onChange = () => setSelection(selectionSpan())
    document.addEventListener('selectionchange', onChange)
    return () => document.removeEventListener('selectionchange', onChange)
  }, [])

  const target = selection?.line ? selection : selection ? null : current
  const changed = async () => {
    window.getSelection()?.removeAllRanges()
    await Promise.all(['text', 'network-backup', 'pending'].map((k) => client.invalidateQueries({ queryKey: [k] })))
  }
  const mask = async (span) => {
    const r = await run(() => api(`/backups/${backup.id}/mask`, { method: 'POST', body: { line: span.line, start: span.start, end: span.end } }), {
      success: 'Trecho mascarado aqui, nos arquivos já enviados e nos próximos.',
    })
    if (r) await changed()
  }
  const dismiss = async (span) => {
    const r = await run(() => api(`/backups/${backup.id}/dismiss`, { method: 'POST', body: { line: span.line, start: span.start, end: span.end } }))
    if (r) await changed()
  }
  const release = async () => {
    const r = await run(() => api(`/backups/${backup.id}/release`, { method: 'POST' }), { refresh: ['pending', 'overview', 'devices', 'network-backup', 'queue'] })
    if (r) {
      markReleased([backup.id, ...(r.released_ids ?? [])])
      navigate('/network/enviar', { replace: true })
    }
  }

  return (
    <div className="flex h-full flex-col">
      <header className="flex flex-wrap items-center justify-between gap-3 border-b border-line bg-surface px-4 py-3 lg:px-6">
        <div className="min-w-0">
          <h1 className="text-lg font-semibold">Conferir senhas de <span className="font-mono">{backup.device?.name ?? backup.filename}</span></h1>
          <p className="text-sm text-ink-2">
            {fmtNumber(backup.line_count)} linhas, {plural(backup.mask_count, 'senha mascarada', 'senhas mascaradas')}
            {backup.suspicion_count > 0 && <strong className="font-semibold text-warn">, {plural(backup.suspicion_count, 'trecho suspeito', 'trechos suspeitos')}</strong>}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <div className="w-48">
          <Select
            aria-label="Marca"
            value={backup.vendor}
            disabled={busy || backup.mcp_liberado}
            onChange={(e) => run(() => api(`/backups/${backup.id}`, { method: 'PATCH', body: { vendor: e.target.value } }), { refresh: ['network-backup', 'pending', 'devices'] })}
          >
            <option value="">Marca não reconhecida</option>
            {[...new Set([...VENDORS, backup.vendor].filter(Boolean))].map((v) => <option key={v} value={v}>{vendorLabel(v)}</option>)}
          </Select>
          </div>
          {backup.mcp_liberado ? (
            <span className="inline-flex items-center gap-1.5 text-sm font-medium text-ok"><ShieldCheck size={18} aria-hidden /> Liberado</span>
          ) : backup.device ? (
            <Button look={suspicions.length ? 'secondary' : 'primary'} icon={LockOpen} busy={busy} disabled={!all.data} onClick={() => (suspicions.length ? setAsking(true) : release())}>Liberar para o Claude</Button>
          ) : (
            <Link to="/network/enviar" className={buttonClass('primary')}>Escolher o equipamento</Link>
          )}
        </div>
      </header>

      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-line bg-surface-2 px-4 py-2.5 text-sm lg:px-6">
        {suspicions.length > 0 && (
          <div className="flex items-center gap-1">
            <IconButton icon={ArrowUp} label="Trecho anterior" className="size-8" onClick={() => show((index - 1 + suspicions.length) % suspicions.length, suspicions)} />
            <IconButton icon={ArrowDown} label="Próximo trecho" className="size-8" onClick={() => show((index + 1) % suspicions.length, suspicions)} />
            <span className="ml-1"><span className="tnum">{index + 1} de {suspicions.length}</span>: {current?.reason}, linha {current?.line}</span>
          </div>
        )}
        {!suspicions.length && !selection && <p className="text-ink-2">Role o arquivo. Se vir alguma senha sem máscara, selecione o trecho com o mouse.</p>}
        {selection?.multiline && <p className="text-ink-2">Selecione dentro de uma única linha.</p>}
        {selection?.text && <p className="min-w-0 truncate">Selecionado: <span className="font-mono">{selection.text}</span></p>}
        {target && (
          // Keep the text selection while pressing the buttons.
          // eslint-disable-next-line jsx-a11y/no-static-element-interactions
          <div className="flex gap-2 sm:ml-auto" onMouseDown={(e) => e.preventDefault()}>
            <Button size="sm" look="primary" icon={EyeOff} disabled={busy} onClick={() => mask(target)}>Mascarar isto também</Button>
            {!selection && <Button size="sm" disabled={busy} onClick={() => dismiss(target)}>Não é senha</Button>}
          </div>
        )}
      </div>
      {text.error ? (
        <ErrorState error={text.error} />
      ) : (
        <ConfigViewer lineCount={backup.line_count} {...text} goTo={goTo} highlight={current && !selection ? [current.line, current.line] : null} className="min-h-0 flex-1 py-2" label="Texto que o Claude vai ler" />
      )}
      <div className="border-t border-line px-4 py-2 lg:px-6">
        <Notice className="py-2">O Claude vai ler exatamente este texto. IPs, nomes e descrições aparecem como estão.</Notice>
      </div>
      {asking && (
        <Dialog
          title="Liberar com trecho suspeito?"
          onClose={() => setAsking(false)}
          footer={
            <>
              <Button look="primary" onClick={() => setAsking(false)}>Voltar e conferir</Button>
              <Button look="danger" busy={busy} onClick={release}>Liberar assim mesmo</Button>
            </>
          }
        >
          <p>Ainda {suspicions.length === 1 ? 'há 1 trecho que parece' : `há ${suspicions.length} trechos que parecem`} senha sem máscara. Se liberar agora, o Claude vai ler do jeito que está, e isso não tem volta.</p>
        </Dialog>
      )}
    </div>
  )
}

export default function ReviewPage() {
  const { id } = useParams()
  useTitle('Conferir senhas')
  const q = useQuery({ queryKey: ['network-backup', id], queryFn: () => api(`/backups/${id}`) })
  return <QueryState query={q}>{(b) => <Review key={b.id} backup={b} />}</QueryState>
}
