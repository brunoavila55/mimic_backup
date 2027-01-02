import { useQuery } from '@tanstack/react-query'
import { Check, ExternalLink, Server, Sparkles, Undo2 } from 'lucide-react'
import { useState } from 'react'
import { Link, useParams } from 'react-router'
import { Checks } from '../components/case-checks'
import { CaseStatus, isOpen } from '../components/cases'
import { ConfigLine, Excerpt } from '../components/config-viewer'
import { Block, Button, buttonClass, CommandBlock, ConfidenceText, Dialog, Field, Input, Notice, Page, PageTitle, QueryState, textLink, useAction } from '../components/ui'
import { api } from '../lib/api'
import { fmtDate, fmtDay, lineRange, plural } from '../lib/format'
import { useTitle } from '../lib/hooks'
import { claudeUrl, providerLabel } from '../lib/providers'
import { useSession } from '../lib/session'

function Evidence({ e }) {
  const change = e.base_version != null
  const where = change ? `Versão ${e.base_version} para a ${e.version}` : `Versão ${e.version}, ${lineRange(e.line_start, e.line_end)}`
  const range = change ? '' : `&linha=${e.line_start}${e.line_end !== e.line_start ? `-${e.line_end}` : ''}`
  return (
    <figure className="min-w-0 overflow-hidden rounded-panel border border-line bg-surface">
      <figcaption className="px-4 py-3 text-sm">
        <span className="font-semibold">{change ? 'O que mudou no backup' : 'Na configuração'}</span>
        <span className="block text-ink-2"><span className="font-mono">{e.device.name}</span> · {where}</span>
        {e.note && <span className="mt-1 block text-ink-2">{e.note}</span>}
      </figcaption>
      <div className="border-y border-line bg-code">
        {change ? (
          <div className="py-1.5">
            {e.changes.map((l, i) => <ConfigLine key={i} text={l.text} sign={l.op} />)}
            {e.changes.length === 0 && <p className="px-4 text-sm text-ink-2">As duas versões são iguais sem as senhas.</p>}
            {e.more > 0 && <p className="px-4 pt-1 text-sm text-ink-2">e mais {plural(e.more, 'linha', 'linhas')}</p>}
          </div>
        ) : <Excerpt from={e.excerpt.from} lines={e.excerpt.lines} start={e.line_start} end={e.line_end} />}
      </div>
      <div className="px-4 py-1"><Link to={`/network/equipamentos/${e.device.id}?aba=configuracao&backup=${e.backup_id}${range}`} className={textLink}>Ver a configuração inteira</Link></div>
    </figure>
  )
}

function NotThis({ onClose, onSave, busy }) {
  const [note, setNote] = useState('')
  return (
    <Dialog title="Não era isso" onClose={onClose} footer={<><Button onClick={onClose}>Cancelar</Button><Button look="primary" type="submit" form="motivo" busy={busy} disabled={!note.trim()}>Salvar</Button></>}>
      <form id="motivo" onSubmit={(e) => { e.preventDefault(); onSave(note.trim()) }}>
        <Field label="O que era?" hint="A IA lê isto e não repete a mesma conclusão.">{(p) => <Input {...p} maxLength={300} placeholder="Era o cabo da porta 3" value={note} onChange={(e) => setNote(e.target.value)} />}</Field>
      </form>
    </Dialog>
  )
}

function Fix({ c }) {
  if (!c.fix_commands && !c.fix_notes) return null
  return (
    <Block title="Correção sugerida">
      <div className="space-y-3">
        {c.fix_notes && <p className="max-w-prose text-pretty whitespace-pre-line text-ink-2">{c.fix_notes}</p>}
        {c.access_risk && <Notice tone="warn" title="Pode derrubar clientes ou o seu acesso">{c.access_risk_note || 'Faça em janela de manutenção e tenha um acesso alternativo.'}</Notice>}
        {c.fix_commands && <CommandBlock label="Revise antes de aplicar. O Mimic não altera o equipamento." text={c.fix_commands} />}
        {c.undo_commands && <details><summary className="flex min-h-11 cursor-pointer items-center text-sm font-medium text-action">Como desfazer</summary><CommandBlock label="Volta ao que era antes" text={c.undo_commands} /></details>}
      </div>
    </Block>
  )
}

export default function CasePage() {
  const id = Number(useParams().id)
  const { user } = useSession()
  const q = useQuery({ queryKey: ['case', id], queryFn: () => api(`/cases/${id}`), refetchInterval: (x) => (x.state.data?.active ? 5_000 : 30_000) })
  const { run, busy } = useAction()
  const [asking, setAsking] = useState(false)
  useTitle(q.data?.problem ?? 'Caso')
  const refresh = ['case', 'cases', 'overview']
  const change = async (status, note = '') => {
    const success = { resolvido: 'Caso resolvido.', descartado: 'Motivo guardado para a IA.', aberto: 'Caso reaberto.' }[status]
    if (await run(() => api(`/cases/${id}/status`, { method: 'POST', body: { status, note } }), { refresh, success })) setAsking(false)
  }
  return (
    <Page>
      <QueryState query={q}>
        {(c) => {
          const who = providerLabel(c.provider)
          const again = c.concluded_at ? `Use o Mimic, leia o caso ${c.id} e verifique de novo se o problema continua.` : `Use o Mimic, leia o caso ${c.id} e continue a investigação.`
          return (
            <>
              <PageTitle title={c.problem} back={{ to: '/network/ia/casos', label: 'Casos' }} description={`${c.since ? `Desde ${c.since} · p` : 'P'}edido de ${c.asked_by} no ${who}, ${fmtDay(c.created_at)}`}>
                {c.devices.map((d) => <Link key={d.id} to={`/network/equipamentos/${d.id}`} className={buttonClass()}><Server size={16} aria-hidden /><span className="font-mono">{d.name}</span></Link>)}
              </PageTitle>
              <div className="flex flex-wrap items-start gap-x-10 gap-y-8">
                <div className="min-w-0 flex-[3_1_34rem] space-y-7 max-lg:basis-full">
                  <div><CaseStatus value={c} /></div>
                  {c.status_note && <Notice title={c.status === 'descartado' ? 'Não era isso' : 'Observação'}>{c.status_note}<span className="text-ink-2"> · {c.status_by_name}, {fmtDate(c.status_at)}</span></Notice>}
                  {c.cause ? (
                    <section>
                      <p className="flex flex-wrap items-center gap-x-2 font-semibold text-action"><Sparkles size={20} aria-hidden />Causa provável, segundo o {who} <span className="font-normal"><ConfidenceText value={c.confidence} /></span></p>
                      <h2 className="mt-2 max-w-[36ch] text-2xl font-semibold text-balance wrap-anywhere">{c.cause}</h2>
                      <p className="mt-2 max-w-prose text-pretty whitespace-pre-line text-ink-2">{c.explanation}</p>
                    </section>
                  ) : <p className="text-sm text-ink-2">{c.active ? 'A IA ainda está investigando. Esta tela se atualiza sozinha.' : 'A conversa parou antes de a IA registrar a causa. Você pode continuar de onde parou.'}</p>}
                  {c.evidences.length > 0 && <section aria-label="Evidências" className="grid grid-cols-[minmax(0,1fr)] gap-4">{c.evidences.map((e) => <Evidence key={e.id} e={e} />)}</section>}
                  <Fix c={c} />
                  <div className="flex flex-wrap gap-2">
                    {isOpen(c) && <a href={claudeUrl(again)} target="_blank" rel="noreferrer" className={buttonClass()}>{c.concluded_at ? 'Pedir nova verificação no Claude' : 'Continuar no Claude'}<ExternalLink size={16} aria-hidden /></a>}
                    {user.can_write && (isOpen(c) ? <><Button look="primary" icon={Check} disabled={busy} onClick={() => change('resolvido')}>Marcar como resolvido</Button><Button look="quiet" disabled={busy} onClick={() => setAsking(true)}>Não era isso</Button></> : <Button icon={Undo2} disabled={busy} onClick={() => change('aberto')}>Reabrir</Button>)}
                  </div>
                </div>
                <div className="min-w-0 flex-[1_1_18rem] space-y-6">
                  <Block title={`O que o ${who} consultou`}><Checks items={c.checks} /><p className="mt-2 text-sm text-ink-3">Tudo só leitura. A resposta do equipamento não fica guardada, só o resumo da IA.</p></Block>
                  {c.not_verified && <Block title="O que não foi conferido"><p className="text-sm text-pretty whitespace-pre-line text-ink-2">{c.not_verified}</p></Block>}
                </div>
              </div>
              {asking && <NotThis busy={busy} onClose={() => setAsking(false)} onSave={(n) => change('descartado', n)} />}
            </>
          )
        }}
      </QueryState>
    </Page>
  )
}
