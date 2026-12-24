import { useQuery } from '@tanstack/react-query'
import { Check, CircleCheck, CircleSlash, ExternalLink, ShieldCheck, Undo2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import { api } from '../lib/api'
import { fmtAgo, fmtDate, lineRange } from '../lib/format'
import { severityLabel, statusLabel } from '../lib/labels'
import { useSession } from '../lib/session'
import { Excerpt } from './config-viewer'
import { Button, CommandBlock, ConfidenceText, Dialog, Field, inputClass, Notice, QueryState, SeverityBadge, SkeletonRows, StatusBadge, useAction } from './ui'

const refresh = ['findings', 'finding', 'overview', 'devices', 'device', 'map']

function Part({ title, children }) {
  return (
    <section className="mt-6">
      <h3 className="mb-1.5 text-sm font-semibold">{title}</h3>
      {children}
    </section>
  )
}

function Evidence({ e }) {
  if (e.kind === 'log') {
    return (
      <figure className="overflow-hidden rounded-control border border-line">
        <figcaption className="border-b border-line bg-surface-2 px-3 py-2 text-sm">
          <span className="font-mono font-medium">{e.device?.name ?? 'Origem não identificada'}</span>
          <span className="text-ink-2"> · log{e.note && ` · ${e.note}`}</span>
        </figcaption>
        <div className="space-y-1 bg-code px-3 py-2 font-mono text-sm">
          {e.records.map((r, i) => (
            <p key={i} className="break-words"><span className="text-gutter">{fmtDate(r.at)}</span> {r.message}</p>
          ))}
        </div>
      </figure>
    )
  }
  return (
    <figure className="overflow-hidden rounded-control border border-line">
      <figcaption className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 border-b border-line bg-surface-2 px-3 py-2 text-sm">
        <span>
          <span className="font-mono font-medium">{e.device.name}</span>
          <span className="text-ink-2"> · {lineRange(e.line_start, e.line_end)}{e.note && ` · ${e.note}`}</span>
          {!e.is_current && <span className="text-warn"> · backup antigo (versão {e.backup_version})</span>}
        </span>
        <Link to={`/network/equipamentos/${e.device.id}?aba=configuracao&backup=${e.backup_id}&linha=${e.line_start}${e.line_end !== e.line_start ? '-' + e.line_end : ''}`} className="inline-flex items-center gap-1 font-medium text-action underline-offset-4 hover:underline">
          Ver no arquivo <ExternalLink size={14} aria-hidden />
        </Link>
      </figcaption>
      <div className="bg-code">
        <Excerpt from={e.excerpt.from} lines={e.excerpt.lines} start={e.line_start} end={e.line_end} />
      </div>
    </figure>
  )
}

const REASON = {
  falso_positivo: { title: 'Marcar como falso positivo', hint: 'Ex.: "O bloqueio é feito na borda". O Claude lê isto e não repete o achado.' },
  risco_aceito: { title: 'Aceitar o risco', hint: 'Ex.: "Troca do equipamento marcada para março".' },
}

function ReasonDialog({ status, onClose, onSave, busy }) {
  const [reason, setReason] = useState('')
  const input = useRef(null)
  useEffect(() => input.current?.focus(), [])
  const submit = (e) => {
    e.preventDefault()
    if (reason.trim()) onSave(reason.trim())
  }
  return (
    <Dialog
      title={REASON[status].title}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancelar</Button>
          <Button look="primary" type="submit" form="motivo" busy={busy} disabled={!reason.trim()}>Salvar</Button>
        </>
      }
    >
      <form id="motivo" onSubmit={submit}>
        <Field label="Motivo" hint={REASON[status].hint}>
          {(p) => <input {...p} ref={input} className={inputClass} maxLength={300} value={reason} onChange={(e) => setReason(e.target.value)} />}
        </Field>
      </form>
    </Dialog>
  )
}

export function FindingDetail({ id, closeButton }) {
  const { user } = useSession()
  const q = useQuery({ queryKey: ['finding', id], queryFn: ({ signal }) => api(`/findings/${id}`, { signal }) })
  const { run, busy } = useAction()
  const [asking, setAsking] = useState(null)
  const heading = useRef(null)
  const loaded = Boolean(q.data)
  useEffect(() => {
    if (loaded) heading.current?.focus()
  }, [loaded])

  const undo = () => run(() => api(`/findings/${id}/undo`, { method: 'POST' }), { refresh, success: 'Alteração desfeita.' })
  const change = async (status, reason) => {
    const ok = await run(() => api(`/findings/${id}/status`, { method: 'POST', body: { status, reason } }), { refresh, success: `Marcado como ${statusLabel[status].toLowerCase()}.`, undo })
    if (ok) setAsking(null)
  }

  return (
    <QueryState
      query={q}
      skeleton={
        <>
          <div className="flex justify-end p-2">{closeButton}</div>
          <SkeletonRows rows={5} className="h-20" />
        </>
      }
    >
      {(f) => (
        <>
          <div className="flex min-h-13 items-center gap-3 border-b border-line py-2 pr-2 pl-4 lg:pl-6">
            <SeverityBadge severity={f.severity} />
            <StatusBadge status={f.status} />
            <ConfidenceText value={f.confidence} />
            <span className="ml-auto">{closeButton}</span>
          </div>
          <div className="min-h-0 flex-1 overflow-y-auto px-4 pt-4 pb-8 lg:px-6">
            <h2 ref={heading} tabIndex={-1} className="text-xl font-semibold text-pretty outline-none">
              <span className="sr-only">{severityLabel[f.severity]}: </span>
              {f.title}
            </h2>
            <p className="mt-1.5 flex flex-wrap gap-x-3 gap-y-1 text-sm text-ink-2">
              {f.devices.map((d) => (
                <Link key={d.id} to={`/network/equipamentos/${d.id}`} className="font-mono text-action underline-offset-4 hover:underline">{d.name}</Link>
              ))}
              <span title={fmtDate(f.created_at)}>Encontrado {fmtAgo(f.created_at)}</span>
            </p>
            {f.status_reason && (
              <Notice className="mt-4" title={statusLabel[f.status]}>
                {f.status_reason}
                {f.status_by_name && <span className="text-ink-2"> · {f.status_by_name}, {fmtDate(f.status_at)}</span>}
              </Notice>
            )}

            <p className="mt-4 max-w-prose text-pretty whitespace-pre-line">{f.description}</p>
            {f.impact && <Part title="O que pode causar"><p className="max-w-prose text-pretty whitespace-pre-line">{f.impact}</p></Part>}
            <Part title="Onde está">
              <div className="space-y-3">{f.evidences.map((e) => <Evidence key={e.id} e={e} />)}</div>
            </Part>
            <Part title="Como corrigir">
              <div className="space-y-3">
                {f.access_risk && (
                  <Notice tone="warn" title="Pode derrubar clientes ou o seu acesso">
                    {f.access_risk_note || 'Faça em janela de manutenção e tenha um acesso alternativo.'}
                  </Notice>
                )}
                {f.fix_notes && <p className="max-w-prose text-pretty whitespace-pre-line">{f.fix_notes}</p>}
                {f.fix_commands && <CommandBlock label="Revise antes de aplicar" text={f.fix_commands} />}
                {!f.fix_notes && !f.fix_commands && <p className="text-ink-2">Este achado não traz comandos de correção.</p>}
              </div>
            </Part>
            {f.undo_commands && <Part title="Como desfazer"><CommandBlock label="Volta ao que era antes" text={f.undo_commands} /></Part>}
          </div>
          {user.can_write && <div className="flex flex-wrap items-center gap-2 border-t border-line px-4 py-3 lg:px-6">
            {f.status === 'aberto' || f.status === 'confirmado' ? (
              <>
                <Button look="primary" icon={Check} disabled={busy} onClick={() => change('resolvido')}>Resolvido</Button>
                {f.status === 'aberto' && <Button icon={CircleCheck} disabled={busy} onClick={() => change('confirmado')}>Confirmar</Button>}
                <Button icon={ShieldCheck} disabled={busy} onClick={() => setAsking('risco_aceito')}>Aceitar risco</Button>
                <Button icon={CircleSlash} disabled={busy} onClick={() => setAsking('falso_positivo')}>Falso positivo</Button>
              </>
            ) : (
              <Button icon={Undo2} disabled={busy} onClick={f.previous_status ? undo : () => change('aberto')}>
                {f.previous_status ? `Voltar para ${statusLabel[f.previous_status].toLowerCase()}` : 'Reabrir'}
              </Button>
            )}
          </div>}
          {asking && <ReasonDialog status={asking} busy={busy} onClose={() => setAsking(null)} onSave={(r) => change(asking, r)} />}
        </>
      )}
    </QueryState>
  )
}
