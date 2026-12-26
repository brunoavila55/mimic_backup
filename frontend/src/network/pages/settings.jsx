import { useQuery } from '@tanstack/react-query'
import { Plug, Plus } from 'lucide-react'
import { useState } from 'react'
import { Link, Navigate, useNavigate, useParams } from 'react-router'
import { action, api as settingsApi } from '../../api/client'
import { label } from '../../lib/labels'
import { Button, buttonClass, cx, Dialog, Field, Input, Notice, PageHeader, QueryState, Section, Select, SkeletonRows, useAction } from '../components/ui'
import { api } from '../lib/api'
import { TwoFactor } from '../components/two-factor'
import { LLMSettings } from '../components/llm-settings'
import { fmtAgo, fmtDate, plural } from '../lib/format'
import { useTitle } from '../lib/hooks'
import { providerLabel } from '../lib/providers'
import { useSession } from '../lib/session'

const row = 'flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-line px-4 py-2.5 text-sm last:border-0'

function Tokens() {
  const { user } = useSession()
  const q = useQuery({ queryKey: ['mcp-tokens'], queryFn: () => api('/mcp-tokens') })
  const { run, busy } = useAction()
  return (
    <Section title="Conexões de IA" flush action={<Link to="/network/conectar" className={buttonClass('secondary', 'sm')}><Plug size={15} aria-hidden />Conectar</Link>}>
      <QueryState query={q} skeleton={<SkeletonRows rows={2} />}>
        {(d) => (
          <ul>
            {d.items.length === 0 && <li className={row}>Nenhuma IA conectada.</li>}
            {d.items.map((t) => (
              <li key={t.id} className={cx(row, t.revoked_at && 'text-ink-3')}>
                <span className="min-w-0 flex-1 basis-52">
                  <span className="font-medium">{t.name}</span>
                  <span className="block text-xs text-ink-2">{providerLabel(t.provider)}, {t.scope === 'read' ? 'só consulta' : 'consulta e registra'}, criado por {t.created_by_name}</span>
                </span>
                <span className="text-ink-2">{t.revoked_at ? 'Desconectado' : t.last_used_at ? `Usado ${fmtAgo(t.last_used_at)}` : 'Nunca usado'}</span>
                {!t.revoked_at && (t.created_by === user.id || user.can_manage_users) && <Button size="sm" disabled={busy} onClick={() => run(() => api(`/mcp-tokens/${t.id}/revoke`, { method: 'POST' }), { refresh: ['mcp-tokens'], success: `“${t.name}” não acessa mais.` })}>Desconectar</Button>}
              </li>
            ))}
          </ul>
        )}
      </QueryState>
    </Section>
  )
}

const CONSOLE = 'https://platform.claude.com/settings/keys'

/** The chat inside Mimic. It uses the company's API key, not the accounts connected in "Conexões de IA". */
function ChatSettings() {
  const q = useQuery({ queryKey: ['chat-settings'], queryFn: () => api('/chat/settings') })
  return (
    <Section title="Chat com IA">
      <QueryState query={q} skeleton={<SkeletonRows rows={2} />}>{(d) => <ChatForm key={d.updated_at} settings={d} />}</QueryState>
    </Section>
  )
}

function ChatForm({ settings }) {
  const { run, busy } = useAction()
  const [key, setKey] = useState('')
  const [model, setModel] = useState(settings.model)
  const [removing, setRemoving] = useState(false)
  const refresh = ['chat-settings']
  const save = async (e) => {
    e.preventDefault()
    await run(() => api('/chat/settings', { method: 'PUT', body: { key: key.trim(), model } }), { refresh, success: 'Chat pronto para usar.' })
  }
  const remove = async () => {
    if (await run(() => api('/chat/settings', { method: 'DELETE' }), { refresh, success: 'O chat foi desligado.' })) setRemoving(false)
  }
  return (
    <form onSubmit={save} className="max-w-xl space-y-4">
      <p className="text-sm text-ink-2">
        {settings.configured ? <>Ligado por {settings.updated_by} em {fmtDate(settings.updated_at)}. <Link to="/network/chat" className="text-action underline underline-offset-4">Abrir o chat</Link></> : 'Cadastre uma chave da API do Claude para a equipe fazer perguntas dentro do Mimic.'}
      </p>
      <Field label="Chave da API" hint={settings.configured ? 'Deixe vazio para manter a chave atual.' : 'Começa com sk-ant-. Fica guardada com criptografia e não aparece de novo.'}>
        {(p) => <Input {...p} type="password" autoComplete="off" spellCheck={false} value={key} onChange={(e) => setKey(e.target.value)} required={!settings.configured} />}
      </Field>
      <Field label="Modelo">
        {(p) => <Select {...p} value={model} onChange={(e) => setModel(e.target.value)}>{settings.models.map((m) => <option key={m.id} value={m.id}>{m.label}</option>)}</Select>}
      </Field>
      <Notice>
        O uso é cobrado por pergunta na conta da API, à parte de uma assinatura do Claude. A IA recebe as perguntas e trechos dos backups com as senhas mascaradas, mas com IPs, nomes e descrições. <a href={CONSOLE} target="_blank" rel="noreferrer" className="underline underline-offset-4">Criar uma chave</a>
      </Notice>
      <div className="flex flex-wrap gap-2">
        <Button type="submit" look="primary" busy={busy}>{settings.configured ? 'Salvar' : 'Ligar o chat'}</Button>
        {settings.configured && <Button look="danger" onClick={() => setRemoving(true)}>Desligar</Button>}
      </div>
      {removing && (
        <Dialog title="Desligar o chat?" onClose={() => setRemoving(false)} footer={<><Button onClick={() => setRemoving(false)}>Cancelar</Button><Button look="danger" busy={busy} onClick={remove}>Desligar</Button></>}>
          <p>A chave é apagada do Mimic e ninguém mais consegue perguntar. As conexões do Claude e do ChatGPT continuam.</p>
        </Dialog>
      )}
    </form>
  )
}

function Sites() {
  const { user } = useSession()
  const q = useQuery({ queryKey: ['sites'], queryFn: () => api('/sites') })
  const { run, busy } = useAction()
  const [name, setName] = useState('')
  const refresh = ['sites', 'devices', 'overview', 'map']
  const add = async (e) => {
    e.preventDefault()
    if (await run(() => api('/sites', { method: 'POST', body: { name: name.trim() } }), { refresh })) setName('')
  }
  return (
    <Section title="Locais" flush>
      <QueryState query={q} skeleton={<SkeletonRows rows={2} />}>
        {(d) => (
          <ul>
            {d.items.map((s) => (
              <li key={s.id} className={row}>
                <span className="flex-1 font-medium">{s.name}</span>
                <span className="text-ink-2">{plural(s.device_count, 'equipamento', 'equipamentos')}</span>
                {user.can_write && s.device_count === 0 && <Button size="sm" look="quiet" disabled={busy} onClick={() => run(() => api(`/sites/${s.id}`, { method: 'DELETE' }), { refresh, success: `${s.name} foi apagado.` })}>Apagar</Button>}
              </li>
            ))}
          </ul>
        )}
      </QueryState>
      {user.can_write && <form onSubmit={add} className="flex gap-2 border-t border-line p-3">
        <Input aria-label="Nome do local" placeholder="Cidade ou POP" value={name} maxLength={80} onChange={(e) => setName(e.target.value)} />
        <Button type="submit" icon={Plus} disabled={!name.trim() || busy}>Adicionar</Button>
      </form>}
    </Section>
  )
}

function Rules() {
  const { user } = useSession()
  const q = useQuery({ queryKey: ['redaction-rules'], queryFn: () => api('/redaction-rules') })
  const { run, busy } = useAction()
  const [removing, setRemoving] = useState(null)
  const remove = async () => {
    if (await run(() => api(`/redaction-rules/${removing.id}`, { method: 'DELETE' }), { refresh: ['redaction-rules', 'text', 'pending'], success: 'Regra apagada.' })) setRemoving(null)
  }
  return (
    <Section title="Regras de máscara da equipe" flush>
      <QueryState query={q} skeleton={<SkeletonRows rows={2} />}>
        {(d) => (
          <ul>
            {d.items.length === 0 && <li className={row}>Nenhuma. Elas nascem do botão “Mascarar isto também”, na conferência.</li>}
            {d.items.map((r) => (
              <li key={r.id} className={row}>
                <span className="min-w-0 flex-1 basis-48"><span className="font-mono font-medium wrap-anywhere">{r.name}</span><span className="block text-xs text-ink-2">{r.created_by_name}, {fmtDate(r.created_at)}</span></span>
                {user.can_write && <Button size="sm" look="quiet" onClick={() => setRemoving(r)}>Apagar</Button>}
              </li>
            ))}
          </ul>
        )}
      </QueryState>
      {removing && (
        <Dialog title="Apagar esta regra?" onClose={() => setRemoving(null)} footer={<><Button onClick={() => setRemoving(null)}>Cancelar</Button><Button look="danger" busy={busy} onClick={remove}>Apagar regra</Button></>}>
          <p>O que ela esconde volta a aparecer, inclusive para a IA, nos arquivos já liberados.</p>
        </Dialog>
      )}
    </Section>
  )
}

const actionText = {
  chat_pergunta: 'perguntou no chat', chat_configurado: 'configurou o chat', chat_desligado: 'desligou o chat',
  'chat.listar_dispositivos': 'listou equipamentos pelo chat', 'chat.resumo_dispositivo': 'consultou um equipamento pelo chat', 'chat.ler_configuracao': 'leu uma configuração pelo chat', 'chat.buscar_configuracao': 'buscou nas configurações pelo chat',
  'chat.comparar_backups': 'comparou versões pelo chat', 'chat.consultar_inventario': 'consultou o inventário pelo chat', 'chat.listar_caminhos': 'consultou os caminhos pelo chat', 'chat.mapear_vizinhanca': 'consultou as ligações pelo chat',
  'chat.listar_achados': 'consultou os achados pelo chat', 'chat.enderecos_livres': 'procurou IPs livres pelo chat',
  conexao_autorizada: 'autorizou a conexão', token_criado: 'criou o token', token_revogado: 'revogou o token',
  backup_enviado: 'enviou um backup', backup_importado: 'recebeu um backup coletado', backup_associado: 'escolheu o equipamento de um backup', backup_liberado: 'liberou um backup para a IA', backup_bloqueado: 'teve um backup bloqueado por trecho suspeito',
  marca_corrigida: 'corrigiu a marca de um backup', suspeita_descartada: 'descartou um trecho suspeito', regra_criada: 'mascarou um trecho', regra_excluida: 'apagou uma regra de máscara',
  equipamento_criado: 'criou um equipamento', equipamento_atualizado: 'editou um equipamento', equipamento_removido: 'apagou um equipamento',
  local_criado: 'criou um local', local_atualizado: 'editou um local', local_removido: 'apagou um local', local_definido: 'definiu o local de equipamentos',
  posicao_definida: 'moveu um equipamento no mapa', posicao_removida: 'voltou um equipamento à posição automática', mapa_reorganizado: 'organizou o mapa automaticamente',
  ligacao_criada: 'criou uma ligação', ligacao_atualizada: 'editou uma ligação', ligacao_completada: 'completou uma ligação', ligacao_confirmada: 'confirmou uma ligação', ligacao_rejeitada: 'rejeitou uma ligação', ligacao_removida: 'apagou uma ligação', sugestoes_geradas: 'procurou ligações',
  caminho_criado: 'criou um caminho', caminho_atualizado: 'editou um caminho', caminho_removido: 'apagou um caminho', caminhos_reordenados: 'mudou a ordem dos caminhos',
  achado_status_alterado: 'mudou a situação de um achado', achado_status_desfeito: 'desfez a mudança de um achado',
  ipam_rede_criada: 'cadastrou a rede', ipam_rede_removida: 'tirou do cadastro a rede', ipam_reserva_criada: 'reservou', ipam_reserva_removida: 'soltou a reserva', ipam_nome_definido: 'deu nome à rede', llm_configurada: 'configurou a LLM:',
  'mcp.listar_dispositivos': 'listou equipamentos', 'mcp.resumo_dispositivo': 'consultou um equipamento', 'mcp.situacao_da_fila': 'consultou a fila', 'mcp.proximo_da_fila': 'pegou o próximo da fila',
  'mcp.ler_configuracao': 'leu uma configuração', 'mcp.buscar_configuracao': 'buscou nas configurações', 'mcp.comparar_backups': 'comparou versões', 'mcp.gravar_inventario': 'gravou inventário', 'mcp.concluir_leitura': 'concluiu uma leitura',
  'mcp.consultar_inventario': 'consultou o inventário', 'mcp.listar_caminhos': 'consultou os caminhos', 'mcp.registrar_caminho': 'enviou um caminho', 'mcp.mapear_vizinhanca': 'consultou as ligações', 'mcp.registrar_ligacao': 'enviou uma ligação',
  'mcp.listar_achados': 'consultou os achados', 'mcp.registrar_achado': 'enviou um achado', 'mcp.iniciar_analise': 'começou uma análise', 'mcp.finalizar_analise': 'terminou uma análise', 'mcp.initialize': 'conectou',
  'mcp.ler_fila': 'abriu o roteiro de leitura', 'mcp.analisar_rede': 'abriu o roteiro de análise',
}
// Handshake calls say nothing to the team.
const PROTOCOL = new Set(['mcp.protocolo', 'mcp.notifications/initialized', 'mcp.tools/list', 'mcp.prompts/list', 'mcp.ping'])

/** Joins repeated consecutive actions of the same author. */
function groupAudit(items) {
  const out = []
  for (const a of items) {
    if (PROTOCOL.has(a.action)) continue
    const who = a.user_name ?? a.token_name ?? 'App'
    const target = /^\d*$/.test(a.target ?? '') ? '' : a.target
    const last = out.at(-1)
    if (last && last.who === who && last.action === a.action && last.target === target) last.count++
    else out.push({ id: a.id, at: a.at, action: a.action, who, target, count: 1 })
  }
  return out
}

function Audit() {
  const q = useQuery({ queryKey: ['audit'], queryFn: () => api('/audit') })
  return (
    <Section title="O que a equipe e as IAs fizeram na rede" flush>
      <QueryState query={q} skeleton={<SkeletonRows rows={3} />}>
        {(d) => (
          <ul>
            {groupAudit(d.items).map((a) => (
              <li key={a.id} className={row}>
                <span className="min-w-0 flex-1 basis-48 wrap-anywhere"><span className="font-medium">{a.who}</span> {actionText[a.action] ?? a.action.replace('mcp.', '').replaceAll('_', ' ')} {a.target}{a.count > 1 && <span className="text-ink-2"> ({a.count} vezes)</span>}</span>
                <span className="text-xs text-ink-2">{fmtDate(a.at)}</span>
              </li>
            ))}
          </ul>
        )}
      </QueryState>
    </Section>
  )
}

/* ---------- accesses, routines and accounts ---------- */

const settingsQuery = (tab) => ({ queryKey: ['settings', tab], queryFn: () => settingsApi.settings(tab) })
const usedBy = (n) => (n ? plural(n, 'equipamento usa', 'equipamentos usam') : 'Nenhum equipamento usa')
const newButton = (href, text) => <a href={href} className={buttonClass('primary', 'sm')}><Plus size={15} aria-hidden />{text}</a>
const Tag = ({ on, children }) => <span className={cx('rounded-full px-2 py-0.5 text-xs font-medium whitespace-nowrap', on ? 'bg-ok-bg text-ok' : 'bg-surface-3 text-ink-2')}>{children}</span>

/** List with edit and delete. `view(item)` gives {title, text, tag, on, keep}; `keep` hides the delete button. */
function Records({ tab, title, field = tab, empty, add, warning, view, extra }) {
  const q = useQuery(settingsQuery(tab))
  const { run, busy } = useAction()
  const [removing, setRemoving] = useState(null)
  const remove = async () => {
    if (await run(() => action(`/settings/${tab}/${removing.id}`, { method: 'DELETE' }), { refresh: ['settings', 'node'], success: (m) => m })) setRemoving(null)
  }
  return (
    <Section title={title} flush action={newButton(`/settings/${tab}/new`, add)}>
      <QueryState query={q} skeleton={<SkeletonRows rows={3} />}>
        {(d) => (
          <ul>
            {d[field].length === 0 && <li className={row}>{empty}</li>}
            {d[field].map((item) => {
              const v = view(item, d)
              return (
                <li key={item.id} className={row}>
                  <span className="min-w-0 flex-1 basis-52"><span className="font-medium wrap-anywhere">{v.title}</span><span className="block text-xs wrap-anywhere text-ink-2">{v.text}</span></span>
                  <Tag on={v.on}>{v.tag}</Tag>
                  <span className="flex gap-1">
                    {extra?.(item, d)}
                    <a href={`/settings/${tab}/${item.id}/edit`} className={buttonClass('quiet', 'sm')}>Editar</a>
                    {!v.keep && <Button size="sm" look="quiet" onClick={() => setRemoving({ id: item.id, name: v.title })}>Apagar</Button>}
                  </span>
                </li>
              )
            })}
          </ul>
        )}
      </QueryState>
      {removing && (
        <Dialog title={`Apagar ${removing.name}?`} onClose={() => setRemoving(null)} footer={<><Button onClick={() => setRemoving(null)}>Cancelar</Button><Button look="danger" busy={busy} onClick={remove}>Apagar</Button></>}>
          <p>{warning} Não tem volta.</p>
        </Dialog>
      )}
    </Section>
  )
}

const Credentials = () => (
  <Records tab="credentials" title="Credenciais" add="Nova credencial" empty="Nenhuma credencial cadastrada." warning="Uma credencial em uso não pode ser apagada: troque a dos equipamentos antes."
    view={(c) => ({ title: c.name, text: `${c.username || 'Sem usuário'} · ${usedBy(c.node_count)}`, tag: c.has_password ? 'Com senha' : 'Falta a senha', on: c.has_password })} />
)
const Routines = () => (
  <Records tab="routines" title="Rotinas de backup" add="Nova rotina" empty="Nenhuma rotina cadastrada." warning="Confira antes quais equipamentos seguem esta rotina."
    view={(r) => ({ title: r.name, text: [`A cada ${r.frequency}h${r.backup_hour ? `, às ${r.backup_hour}` : ''}`, r.description, usedBy(r.node_count)].filter(Boolean).join(' · '), tag: r.enabled ? 'Ativa' : 'Pausada', on: r.enabled })} />
)
/** For who lost the phone and the recovery codes. */
function ResetTwoFactor({ user }) {
  const { run, busy } = useAction()
  const [open, setOpen] = useState(false)
  const reset = async () => {
    if (await run(() => settingsApi.resetTwoFactor(user.id), { refresh: ['settings'], success: `${user.username} entra só com a senha até ligar de novo.` })) setOpen(false)
  }
  return (
    <>
      <Button size="sm" look="quiet" onClick={() => setOpen(true)}>Desligar 2 etapas</Button>
      {open && (
        <Dialog title={`Desligar as duas etapas de ${user.username}?`} onClose={() => setOpen(false)} footer={<><Button onClick={() => setOpen(false)}>Cancelar</Button><Button look="danger" busy={busy} onClick={reset}>Desligar</Button></>}>
          <p>Use quando a pessoa perdeu o celular e os códigos de recuperação. Ela sai de todos os aparelhos e volta a entrar só com a senha. Confirme antes que o pedido é mesmo dela.</p>
        </Dialog>
      )}
    </>
  )
}

const Users = () => (
  <Records tab="users" title="Usuários" add="Novo usuário" empty="Nenhum usuário." warning="A pessoa perde o acesso na hora."
    extra={(u, d) => u.two_factor && u.id !== d.current_user_id && <ResetTwoFactor user={u} />}
    view={(u, d) => ({ title: u.username, text: [u.email || 'Sem e-mail', u.two_factor ? 'senha e código do celular' : 'só senha', `criado em ${fmtDate(u.created_at)}`].join(' · '), tag: label(u.role), on: u.role === 'Administrator', keep: u.id === d.current_user_id })} />
)
const Alerts = () => (
  <Records tab="alerts" title="Regras de alerta" add="Nova regra" empty="Nenhuma regra cadastrada." warning="A equipe deixa de receber estes avisos."
    view={(a) => ({
      title: a.name,
      text: [label(a.provider), a.target_group === '*' || a.target_group === 'Global' ? 'todos os equipamentos' : `grupo ${a.target_group}`, [a.alert_on_failure && 'falhas', a.alert_on_diff && 'mudanças'].filter(Boolean).join(' e ') || 'nenhum evento escolhido'].join(' · '),
      tag: !a.configured ? 'Falta o destino' : a.enabled ? 'Ativa' : 'Desativada', on: a.enabled && a.configured,
    })} />
)

function Facts({ items }) {
  return (
    <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-5 gap-y-2 text-sm">
      {items.filter(([, v]) => v).map(([k, v]) => <div key={k} className="contents"><dt className="text-ink-2">{k}</dt><dd className="wrap-anywhere">{v}</dd></div>)}
    </dl>
  )
}

function Profile() {
  const q = useQuery(settingsQuery('profile'))
  return (
    <div className="grid gap-4">
      <Section title="Meu perfil" action={<a href="/settings/profile?legacy=1" className={buttonClass('secondary', 'sm')}>Editar perfil e senha</a>}>
        <QueryState query={q} skeleton={<SkeletonRows rows={2} />}>
          {(d) => <Facts items={[['Usuário', d.username], ['E-mail', d.email || 'Não informado'], ['Perfil', label(d.role)], ['Conta criada em', fmtDate(d.created_at)]]} />}
        </QueryState>
      </Section>
      {q.data && <TwoFactor enabled={q.data.two_factor} codesLeft={q.data.recovery_codes_left} />}
    </div>
  )
}

function Sftp() {
  const q = useQuery(settingsQuery('sftp'))
  return (
    <Section title="Servidor SFTP" action={<a href="/settings/sftp?legacy=1" className={buttonClass('secondary', 'sm')}>{q.data?.configured ? 'Editar conexão' : 'Configurar'}</a>}>
      <QueryState query={q} skeleton={<SkeletonRows rows={2} />}>
        {(d) =>
          d.configured ? (
            <Facts items={[
              ['Servidor', <span key="s" className="font-mono">{d.host}:{d.port}</span>], ['Usuário', d.username], ['Pasta', <span key="p" className="font-mono">{d.path || '/'}</span>],
              ['Envio automático', d.enabled ? `Ativo${d.sync_time ? `, às ${d.sync_time}` : ''}` : 'Pausado'],
              ['Último envio', d.last_export_at ? `${label(d.last_export_status || 'never')}, ${fmtDate(d.last_export_at)}` : 'Nunca'], ['Erro', d.last_export_error],
            ]} />
          ) : <p className="text-sm text-ink-2">Cadastre um servidor para guardar uma cópia dos backups fora do Mimic.</p>
        }
      </QueryState>
    </Section>
  )
}

function Export() {
  const q = useQuery(settingsQuery('export'))
  const { run, busy } = useAction()
  const sync = () => run(() => action('/settings/export/sync'), { refresh: ['settings', 'node', 'dashboard'], success: (m) => m })
  return (
    <Section title="Envio dos backups" flush action={<Button size="sm" look="primary" busy={busy} onClick={sync}>Enviar todos agora</Button>}>
      <QueryState query={q} skeleton={<SkeletonRows rows={3} />}>
        {(d) => (
          <ul>
            {d.nodes.length === 0 && <li className={row}>Nenhum equipamento com coleta ativa.</li>}
            {d.nodes.map((n) => (
              <li key={n.id} className={row}>
                <span className="min-w-0 flex-1 basis-52"><Link to={`/nodes/${n.id}?aba=historico`} className="font-mono font-medium wrap-anywhere text-action hover:underline">{n.name}</Link><span className="block text-xs text-ink-2">{n.backup_at ? `Backup de ${fmtDate(n.backup_at)}` : 'Nenhum backup ainda'}</span></span>
                <Tag on={n.export_state === 'exported'}>{label(n.export_state)}</Tag>
              </li>
            ))}
          </ul>
        )}
      </QueryState>
    </Section>
  )
}

const levelColor = { success: 'bg-ok', error: 'bg-danger', warning: 'bg-warn' }

function Logs() {
  const q = useQuery(settingsQuery('logs'))
  return (
    <Section title="Registros do sistema" flush>
      <QueryState query={q} skeleton={<SkeletonRows rows={5} />}>
        {(d) => (
          <ul>
            {d.logs.length === 0 && <li className={row}>Nenhum registro ainda.</li>}
            {d.logs.map((l) => (
              <li key={l.id} className={row}>
                <span role="img" aria-label={label(l.level)} className={cx('size-2 shrink-0 rounded-full', levelColor[l.level] ?? 'bg-ink-3')} />
                <span className="min-w-0 flex-1 basis-52"><span className="font-medium">{l.message}</span><span className="block font-mono text-xs wrap-anywhere text-ink-2">{l.details}</span></span>
                <span className="text-xs text-ink-2">{label(l.category)}, {fmtDate(l.created_at)}</span>
              </li>
            ))}
          </ul>
        )}
      </QueryState>
    </Section>
  )
}

/* ---------- page ---------- */

// Every setting of Mimic. `can` is the permission the server asks for.
const GROUPS = [
  ['Conta', [{ id: 'profile', label: 'Meu perfil', Page: Profile }]],
  ['Coleta', [
    { id: 'credentials', label: 'Credenciais', Page: Credentials, can: 'manage_operations' },
    { id: 'routines', label: 'Rotinas', Page: Routines, can: 'manage_operations' },
    { id: 'alerts', label: 'Alertas', Page: Alerts, can: 'manage_system' },
  ]],
  ['Cópia externa', [
    { id: 'sftp', label: 'Servidor SFTP', Page: Sftp, can: 'manage_system' },
    { id: 'export', label: 'Envio', Page: Export, can: 'export_backups' },
  ]],
  ['Rede e IA', [
    { id: 'chat', label: 'Chat com IA', Page: ChatSettings, can: 'manage_system' },
    { id: 'ia', label: 'Conexões de IA', Page: Tokens },
    { id: 'llm', label: 'LLM', Page: LLMSettings, can: 'manage_system' },
    { id: 'mascaras', label: 'Máscaras', Page: Rules },
    { id: 'locais', label: 'Locais', Page: Sites },
  ]],
  ['Sistema', [
    { id: 'users', label: 'Usuários', Page: Users, can: 'manage_users' },
    { id: 'logs', label: 'Registros', Page: Logs, can: 'view_audit' },
    { id: 'historico', label: 'Histórico da rede', Page: Audit, can: 'view_audit' },
  ]],
]

export default function SettingsPage() {
  const { tab } = useParams()
  const navigate = useNavigate()
  const { user } = useSession()
  const groups = GROUPS.map(([name, items]) => [name, items.filter((i) => !i.can || user.permissions?.includes(i.can))]).filter(([, items]) => items.length)
  const current = groups.flatMap(([, items]) => items).find((i) => i.id === tab)
  useTitle(current?.label ?? 'Configurações')
  if (!current) return <Navigate to="/settings/profile" replace />
  return (
    <>
      <PageHeader title="Configurações" />
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-4 px-4 pb-8 lg:grid-cols-[13rem_minmax(0,1fr)] lg:gap-6 lg:px-6">
        <Select aria-label="Seção das configurações" className="lg:hidden" value={tab} onChange={(e) => navigate(`/settings/${e.target.value}`)}>
          {groups.map(([name, items]) => <optgroup key={name} label={name}>{items.map((i) => <option key={i.id} value={i.id}>{i.label}</option>)}</optgroup>)}
        </Select>
        <nav aria-label="Seções das configurações" className="space-y-4 max-lg:hidden">
          {groups.map(([name, items]) => (
            <div key={name}>
              <h2 className="px-3 pb-1 text-xs font-medium text-ink-3">{name}</h2>
              <ul>
                {items.map((i) => <li key={i.id}><Link to={`/settings/${i.id}`} aria-current={i.id === tab ? 'page' : undefined} className={cx('block rounded-control px-3 py-1.5 text-sm', i.id === tab ? 'bg-selected font-medium' : 'text-ink-2 hover:bg-surface-3 hover:text-ink')}>{i.label}</Link></li>)}
              </ul>
            </div>
          ))}
        </nav>
        <div className="max-w-4xl"><current.Page /></div>
      </div>
    </>
  )
}
