import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Download } from 'lucide-react'
import { useState } from 'react'
import { api } from '../lib/api'
import { fmtAgo, fmtDay, plural } from '../lib/format'
import { Button, buttonClass, CopyButton, cx, Dialog, Field, Input, Notice, QueryState, Section, SkeletonRows, useAction } from './ui'

const bytes = new Intl.NumberFormat('pt-BR', { maximumFractionDigits: 1 })
export function fmtBytes(n) {
  let i = 0
  for (; n >= 1000 && i < 4; i++) n /= 1000
  return `${bytes.format(n)} ${['B', 'kB', 'MB', 'GB', 'TB'][i]}`
}

/** An address that only exists inside a network, where FTP without encryption is acceptable. */
export const isPrivate = (ip) => /^(10\.|127\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7])\.|f[cd])/i.test(ip)

const kinds = { zip: 'ZIP', gzip: 'GZIP', '7z': '7-Zip', rar: 'RAR', tar: 'TAR', xml: 'XML', text: 'texto', binary: 'formato próprio', empty: 'vazio' }
const brokenText = {
  interrompido: 'O envio parou no meio e o arquivo foi descartado.',
  limite: 'O espaço reservado acabou. Aumente o limite ou apague arquivos.',
  disco: 'O Mimic não conseguiu gravar no disco do servidor.',
}
const refresh = ['unm']
const addresses = (v) => v.split(/[\s,;]+/).filter(Boolean)

function SettingsForm({ data, onPassword, onDone }) {
  const s = data.settings
  const here = /^\d+(\.\d+){3}$/.test(window.location.hostname) && window.location.hostname !== '127.0.0.1' ? window.location.hostname : ''
  const [f, setF] = useState({ allowed: s.allowed.join(', '), public_ip: s.public_ip || here, keep_days: s.keep_days, max_gb: s.max_gb })
  const [problem, setProblem] = useState('')
  const { run, busy } = useAction()
  const set = (k) => (e) => setF({ ...f, [k]: e.target.value })
  const open = addresses(f.allowed).some((ip) => /^[\d.]+$/.test(ip) && !isPrivate(ip))
  const save = async (e) => {
    e.preventDefault()
    setProblem('')
    const body = { enabled: true, allowed: addresses(f.allowed), public_ip: f.public_ip.trim(), keep_days: Number(f.keep_days), max_gb: Number(f.max_gb) }
    const r = await run(() => api('/unm', { method: 'PUT', body }).catch((x) => { setProblem(x.message); throw x }), { refresh, success: (x) => (x.state.problem ? 'Salvo, mas o servidor não abriu.' : 'O Mimic está pronto para receber.') })
    if (!r) return
    if (r.password) onPassword(r.password)
    onDone()
  }
  return (
    <form onSubmit={save} className="max-w-xl space-y-4">
      <Field label="IP do UNM2000" hint="Só ele consegue enviar. Separe por vírgula se houver mais de um.">{(p) => <Input {...p} required className="font-mono" placeholder="192.0.2.10" value={f.allowed} onChange={set('allowed')} />}</Field>
      {open && <p className="text-sm text-pretty text-warn">Este IP parece ser da internet. O FTP não cifra nada: a senha e os arquivos passam abertos pelo caminho. Prefira a rede interna ou uma VPN.</p>}
      <Field label="IP do Mimic" hint="O endereço deste servidor que o UNM2000 alcança.">{(p) => <Input {...p} required className="font-mono" placeholder="192.0.2.5" value={f.public_ip} onChange={set('public_ip')} />}</Field>
      <div className="grid grid-cols-2 gap-3">
        <Field label="Guardar por (dias)">{(p) => <Input {...p} type="number" required min={1} max={3650} value={f.keep_days} onChange={set('keep_days')} />}</Field>
        <Field label="Espaço máximo (GB)">{(p) => <Input {...p} type="number" required min={1} max={10000} value={f.max_gb} onChange={set('max_gb')} />}</Field>
      </div>
      <p className="text-sm text-pretty text-ink-2">O prazo conta a partir do último arquivo recebido. Se o UNM2000 parar de enviar, nada é apagado.</p>
      {problem && <Notice tone="warn" title="Não deu para salvar">{problem}</Notice>}
      <div className="flex gap-2"><Button look="primary" type="submit" busy={busy}>{s.enabled ? 'Salvar' : 'Ligar'}</Button>{s.enabled && <Button onClick={onDone}>Cancelar</Button>}</div>
    </form>
  )
}

function PasswordDialog({ password, onClose }) {
  return (
    <Dialog title="Senha para o UNM2000" onClose={onClose} footer={<Button look="primary" onClick={onClose}>Já copiei</Button>}>
      <p className="text-sm text-pretty">Coloque esta senha no UNM2000. O Mimic não mostra de novo, mas você pode gerar outra quando quiser.</p>
      <div className="mt-3 flex flex-wrap items-center justify-between gap-3 rounded-control bg-surface-2 px-3.5 py-3"><span className="font-mono text-base font-semibold wrap-anywhere select-all">{password}</span><CopyButton text={password} label="Copiar senha" /></div>
    </Dialog>
  )
}

function Receiving({ data }) {
  const [editing, setEditing] = useState(false)
  const [asking, setAsking] = useState('') // off or password
  const [password, setPassword] = useState('')
  const { run, busy } = useAction()
  const { settings: s, state } = data
  const save = (body, success) => run(() => api('/unm', { method: 'PUT', body }), { refresh, success })
  const allow = (ip) => save({ ...s, allowed: [...s.allowed, ip] }, `${ip} agora pode enviar.`)
  const confirm = async () => {
    if (asking === 'off') {
      if (await save({ ...s, enabled: false }, 'O servidor FTP foi desligado.')) setAsking('')
      return
    }
    const r = await run(() => api('/unm/password', { method: 'POST' }), { refresh })
    if (r) { setAsking(''); setPassword(r.password) }
  }
  const refused = state.refused
  const stranger = refused?.why === 'endereco' && !s.allowed.includes(refused.what)
  return (
    <Section title="Receber do UNM2000 por FTP" action={s.enabled && !editing && <span className="flex gap-1"><Button size="sm" onClick={() => setEditing(true)}>Editar</Button><Button size="sm" look="quiet" onClick={() => setAsking('off')}>Desligar</Button></span>}>
      {!s.enabled || editing ? (
        <>
          {!s.enabled && <p className="mb-4 max-w-xl text-sm text-pretty text-ink-2">O UNM2000 envia os backups das OLTs FiberHome para cá, e o Mimic guarda cifrado. Ele só consegue enviar: não lista, não baixa e não apaga nada.</p>}
          <SettingsForm data={data} onPassword={setPassword} onDone={() => setEditing(false)} />
        </>
      ) : (
        <div className="space-y-4">
          {state.problem
            ? <Notice tone="danger" title="O servidor FTP não abriu">{state.problem}</Notice>
            : <p className="flex items-center gap-2 text-sm font-medium"><span aria-hidden className="size-2 rounded-full bg-ok" />Pronto para receber{data.files === 0 && '. Nada chegou ainda'}</p>}
          {!state.problem && data.files === 0 && !refused && <p className="text-sm text-pretty text-ink-2">Se o UNM2000 não conectar, confira o firewall. No Docker, a porta do FTP só abre com o arquivo docker-compose.ftp.yml, explicado no README.</p>}
          {(stranger || refused?.why === 'senha') && (
            <Notice tone="warn" title={refused.why === 'senha' ? 'Usuário ou senha errados' : 'Conexão recusada'} action={stranger && s.allowed.length < 5 && <Button size="sm" busy={busy} onClick={() => allow(refused.what)}>Permitir {refused.what}</Button>}>
              {refused.what} tentou entrar {fmtAgo(refused.at)}. {stranger && 'Permita só se reconhecer o endereço. Se for o do Docker, todos os computadores passam a chegar por ele, e só a senha protege.'}
            </Notice>
          )}
          {state.broken && <Notice tone="warn" title={`Não chegou inteiro: ${state.broken.what}`}>{brokenText[state.broken.why]} Foi {fmtAgo(state.broken.at)}.</Notice>}
          <div>
            <h3 className="mb-2 text-sm font-semibold">O que colocar no UNM2000</h3>
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-5 gap-y-2 text-sm">
              {[['Servidor', s.public_ip], ['Porta', data.port], ['Usuário', data.user]].map(([k, v]) => <div key={k} className="contents"><dt className="text-ink-2">{k}</dt><dd className="font-mono wrap-anywhere">{v}</dd></div>)}
              <dt className="text-ink-2">Senha</dt><dd><button type="button" className="text-action underline-offset-4 hover:underline" onClick={() => setAsking('password')}>Gerar outra</button></dd>
              <dt className="text-ink-2">Modo</dt><dd>Passivo, de preferência</dd>
              <dt className="text-ink-2">Aceita só</dt><dd className="font-mono wrap-anywhere">{s.allowed.join(', ')}</dd>
            </dl>
          </div>
        </div>
      )}
      {asking && (
        <Dialog title={asking === 'off' ? 'Desligar o servidor FTP?' : 'Gerar outra senha?'} onClose={() => setAsking('')} footer={<><Button onClick={() => setAsking('')}>Cancelar</Button><Button look={asking === 'off' ? 'danger' : 'primary'} busy={busy} onClick={confirm}>{asking === 'off' ? 'Desligar' : 'Gerar senha'}</Button></>}>
          <p>{asking === 'off' ? 'O UNM2000 não consegue mais enviar backups. Os arquivos já recebidos continuam guardados.' : 'A senha atual para de funcionar na hora. Os envios falham até você trocar no UNM2000.'}</p>
        </Dialog>
      )}
      {password && <PasswordDialog password={password} onClose={() => setPassword('')} />}
    </Section>
  )
}

const baseName = (p) => p.slice(p.lastIndexOf('/') + 1)

function Files({ data }) {
  const [limit, setLimit] = useState(50)
  const [removing, setRemoving] = useState(null)
  const q = useQuery({ queryKey: ['unm', 'files', limit], queryFn: () => api(`/unm/files?limit=${limit}`), placeholderData: keepPreviousData, refetchInterval: 15_000 })
  const { run, busy } = useAction()
  const remove = async () => {
    if (await run(() => api(`/unm/files/${removing.id}`, { method: 'DELETE' }), { refresh, success: 'Arquivo apagado.' })) setRemoving(null)
  }
  return (
    <Section title="Arquivos recebidos" flush action={data.files > 0 && <span className="tnum text-sm text-ink-2">{plural(data.files, 'arquivo', 'arquivos')} · {fmtBytes(data.bytes)} de {data.settings.max_gb} GB</span>}>
      <QueryState query={q} skeleton={<SkeletonRows rows={2} />}>
        {(d) => (
          <>
            <ul>
              {!d.items.length && <li className="px-4 py-2.5 text-sm">Nenhum ainda.</li>}
              {d.items.map((f) => (
                <li key={f.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-line px-4 py-2.5 text-sm last:border-0">
                  <span className="min-w-0 flex-1 basis-52">
                    <span className="font-mono font-medium wrap-anywhere">{baseName(f.path)}</span>
                    <span className="block text-xs wrap-anywhere text-ink-2">{[fmtDay(f.received_at), fmtBytes(f.size), kinds[f.kind], f.path.includes('/') && f.path.slice(0, f.path.lastIndexOf('/'))].filter(Boolean).join(' · ')}</span>
                  </span>
                  {(f.size === 0 || f.repeated) && <span className={cx('rounded-full px-2 py-0.5 text-xs font-medium whitespace-nowrap', f.size === 0 ? 'bg-warn-bg text-warn' : 'bg-surface-3 text-ink-2')}>{f.size === 0 ? 'Veio vazio' : 'Sem mudança'}</span>}
                  <span className="flex gap-1">
                    <a href={`/api/v1/network/unm/files/${f.id}/content`} download aria-label={`Baixar ${baseName(f.path)}`} className={buttonClass('secondary', 'sm')}><Download size={15} aria-hidden />Baixar</a>
                    <Button size="sm" look="quiet" onClick={() => setRemoving(f)}>Apagar</Button>
                  </span>
                </li>
              ))}
            </ul>
            {d.items.length < data.files && limit < 5000 && <div className="border-t border-line p-3"><Button size="sm" onClick={() => setLimit(Math.min(limit * 3, 5000))}>Mostrar mais</Button></div>}
          </>
        )}
      </QueryState>
      {removing && (
        <Dialog title="Apagar este arquivo?" onClose={() => setRemoving(null)} footer={<><Button onClick={() => setRemoving(null)}>Cancelar</Button><Button look="danger" busy={busy} onClick={remove}>Apagar</Button></>}>
          <p className="wrap-anywhere"><span className="font-mono">{baseName(removing.path)}</span>, recebido {fmtDay(removing.received_at)}. Não tem volta.</p>
        </Dialog>
      )}
    </Section>
  )
}

export function UNMSettings() {
  const q = useQuery({ queryKey: ['unm', 'settings'], queryFn: () => api('/unm'), refetchInterval: 15_000 })
  return (
    <QueryState query={q} skeleton={<SkeletonRows rows={4} />}>
      {(data) => (
        <div className="space-y-4">
          <Receiving data={data} />
          {(data.settings.enabled || data.files > 0) && <Files data={data} />}
          {data.files > 0 && <p className="max-w-xl text-sm text-pretty text-ink-2">A IA ainda não lê estes arquivos. Falta conhecer o formato para achar as ONUs e esconder o que for senha ou dado de cliente.</p>}
        </div>
      )}
    </QueryState>
  )
}
