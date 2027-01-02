import { useQuery } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useState } from 'react'
import { Link, Navigate, useNavigate, useParams } from 'react-router'
import { action, api as settingsApi } from '../../api/client'
import { label } from '../../lib/labels'
import { Button, buttonClass, checkboxClass, cx, Dialog, Input, PageHeader, QueryState, Section, Select, SkeletonRows, useAction } from '../components/ui'
import { api } from '../lib/api'
import { AccessDialog, accessesQuery, canManageAccess, snmpRefresh } from '../components/snmp'
import { ZabbixDialog, zabbixAddress, zabbixQuery } from '../components/zabbix'
import { UNMSettings } from '../components/unm'
import { TwoFactor } from '../components/two-factor'
import { fmtAgo, fmtDate, fold, plural } from '../lib/format'
import { useTitle } from '../lib/hooks'
import { useSession } from '../lib/session'

const row = 'flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-line px-4 py-2.5 text-sm last:border-0'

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

/** Chooses several devices for an access. */
function AccessDevices({ access, onClose }) {
  const q = useQuery({ queryKey: ['snmp', 'devices'], queryFn: () => api('/snmp/devices') })
  const { run, busy } = useAction()
  const [chosen, setChosen] = useState(new Set())
  const [words, setWords] = useState('')
  const list = (q.data?.items ?? []).filter((d) => d.access_id !== access.id && d.address && fold(`${d.name} ${d.site} ${d.address}`).includes(fold(words.trim())))
  const all = list.length > 0 && list.every((d) => chosen.has(d.id))
  const toggle = (ids, on) => setChosen((old) => { const s = new Set(old); ids.forEach((i) => (on ? s.add(i) : s.delete(i))); return s })
  const save = async () => {
    if (await run(() => api(`/snmp/${access.id}/devices`, { method: 'POST', body: { device_ids: [...chosen] } }), { refresh: snmpRefresh, success: (r) => `Monitoramento ligado em ${plural(r.devices, 'equipamento', 'equipamentos')}.` })) onClose()
  }
  return (
    <Dialog title={`Ligar equipamentos em ${access.name}`} onClose={onClose} footer={<><Button onClick={onClose}>Cancelar</Button><Button look="primary" disabled={!chosen.size} busy={busy} onClick={save}>{chosen.size ? `Ligar ${chosen.size}` : 'Ligar'}</Button></>}>
      <Input aria-label="Procurar equipamento" placeholder="Nome, local ou IP" value={words} onChange={(e) => setWords(e.target.value)} />
      <QueryState query={q} skeleton={<SkeletonRows rows={4} />}>
        {() => list.length ? (
          <>
            <label className="mt-2 flex min-h-11 items-center gap-3 border-b border-line text-sm font-medium"><input type="checkbox" className={checkboxClass} checked={all} onChange={(e) => toggle(list.map((d) => d.id), e.target.checked)} />Todos da lista</label>
            <ul className="max-h-80 overflow-y-auto">
              {list.map((d) => <li key={d.id}><label className="flex min-h-11 items-center gap-3 border-b border-line py-1.5 text-sm"><input type="checkbox" aria-label={d.name} className={checkboxClass} checked={chosen.has(d.id)} onChange={(e) => toggle([d.id], e.target.checked)} /><span className="min-w-0 flex-1"><span className="block truncate font-mono font-medium">{d.name}</span><span className="block truncate text-xs text-ink-2">{[d.site, d.address, d.access_id && 'usa outro acesso', d.zabbix_id && 'hoje pelo Zabbix'].filter(Boolean).join(' · ')}</span></span></label></li>)}
            </ul>
          </>
        ) : <p className="py-4 text-sm text-ink-2">Nenhum outro equipamento com IP.</p>}
      </QueryState>
    </Dialog>
  )
}

/** Turns on at once the devices that Mimic found in a Zabbix. */
function ZabbixMatches({ server, onClose }) {
  const q = useQuery({ queryKey: ['zabbix', server.id, 'matches'], queryFn: () => api(`/zabbix/${server.id}/matches`), retry: false, staleTime: 0 })
  const { run, busy } = useAction()
  const [off, setOff] = useState(new Set()) // the ones taken out
  const all = (q.data?.items ?? [])
  const free = all.filter((d) => !d.source)
  const list = free.filter((d) => !off.has(d.id))
  const save = async () => {
    const devices = list.map((d) => ({ device_id: d.id, host_id: d.host_id, host_name: d.host_name }))
    if (await run(() => api(`/zabbix/${server.id}/devices`, { method: 'POST', body: { devices } }), { refresh: snmpRefresh, success: (r) => `${plural(r.devices, 'equipamento ligado', 'equipamentos ligados')} ao Zabbix.` })) onClose()
  }
  return (
    <Dialog title={`Encontrar equipamentos em ${server.name}`} onClose={onClose} footer={<><Button onClick={onClose}>Cancelar</Button><Button look="primary" disabled={!list.length} busy={busy} onClick={save}>{list.length ? `Ligar ${list.length}` : 'Ligar'}</Button></>}>
      <QueryState query={q} skeleton={<SkeletonRows rows={4} />}>
        {(d) => (
          <>
            <p className="text-sm text-pretty text-ink-2">{free.length ? `O Mimic comparou o IP e o nome com os ${d.hosts} hosts do Zabbix. Confira antes de ligar.` : 'Nenhum equipamento novo com o mesmo IP ou nome de um host. Ligue pela ficha do equipamento, em Monitoramento.'}</p>
            <ul className="mt-3 max-h-80 overflow-y-auto">
              {free.map((x) => <li key={x.id}><label className="flex min-h-11 items-center gap-3 border-b border-line py-1.5 text-sm"><input type="checkbox" aria-label={x.name} className={checkboxClass} checked={!off.has(x.id)} onChange={() => setOff((old) => { const s = new Set(old); if (!s.delete(x.id)) s.add(x.id); return s })} /><span className="min-w-0 flex-1"><span className="block truncate font-mono font-medium">{x.name}</span><span className="block truncate text-xs text-ink-2">{x.host_name} · mesmo {x.by === 'ip' ? 'IP' : 'nome'}</span></span></label></li>)}
            </ul>
            {all.length > free.length && <p className="mt-3 text-sm text-ink-2">{plural(all.length - free.length, 'outro já é monitorado e ficou', 'outros já são monitorados e ficaram')} de fora.</p>}
          </>
        )}
      </QueryState>
    </Dialog>
  )
}

function MonitoringSettings() {
  const { user } = useSession()
  const q = useQuery(accessesQuery)
  const servers = useQuery(zabbixQuery)
  const devices = useQuery({ queryKey: ['snmp', 'devices'], queryFn: () => api('/snmp/devices'), refetchInterval: 30_000 })
  const { run, busy } = useAction()
  const [open, setOpen] = useState(null) // [what, access]
  const close = () => setOpen(null)
  const manage = canManageAccess(user)
  const remove = async () => {
    const zabbix = open[0] === 'remove-zabbix'
    if (await run(() => api(`/${zabbix ? 'zabbix' : 'snmp'}/${open[1].id}`, { method: 'DELETE' }), { refresh: snmpRefresh, success: zabbix ? 'Servidor apagado.' : 'Acesso apagado.' })) close()
  }
  const read = (devices.data?.items ?? []).filter((d) => d.access_id || d.zabbix_id)
  return (
    <div className="space-y-4">
      <Section title="Acessos SNMP" flush action={manage && <Button size="sm" look="primary" icon={Plus} onClick={() => setOpen(['edit'])}>Novo acesso</Button>}>
        <QueryState query={q} skeleton={<SkeletonRows rows={2} />}>
          {(d) => (
            <ul>
              {!d.items.length && <li className={row}>Nenhum. Crie um com a comunidade da rede e ligue os equipamentos de uma vez.</li>}
              {d.items.map((a) => (
                <li key={a.id} className={row}>
                  <span className="min-w-0 flex-1 basis-52"><span className="font-medium wrap-anywhere">{a.name}</span><span className="block text-xs text-ink-2">{a.v3 ? `SNMPv3, usuário ${a.username}` : 'SNMP 1 e 2c'} · {usedBy(a.devices)}</span></span>
                  {user.can_write && (
                    <span className="flex flex-wrap gap-1">
                      <Button size="sm" onClick={() => setOpen(['devices', a])}>Ligar equipamentos</Button>
                      {manage && <Button size="sm" look="quiet" onClick={() => setOpen(['edit', a])}>Editar</Button>}
                      {manage && a.devices === 0 && <Button size="sm" look="quiet" onClick={() => setOpen(['remove', a])}>Apagar</Button>}
                    </span>
                  )}
                </li>
              ))}
            </ul>
          )}
        </QueryState>
      </Section>
      <Section title="Servidores Zabbix" flush action={manage && <Button size="sm" look="primary" icon={Plus} onClick={() => setOpen(['zabbix'])}>Novo servidor</Button>}>
        <QueryState query={servers} skeleton={<SkeletonRows rows={1} />}>
          {(d) => (
            <ul>
              {!d.items.length && <li className={row}>Nenhum. Para o que já está em um Zabbix, conecte o servidor e o Mimic lê de lá.</li>}
              {d.items.map((z) => (
                <li key={z.id} className={row}>
                  <span className="min-w-0 flex-1 basis-52"><span className="font-medium wrap-anywhere">{z.name}</span><span className="block text-xs wrap-anywhere text-ink-2">Zabbix {z.version} · {zabbixAddress(z.url)} · {usedBy(z.devices)}</span></span>
                  {user.can_write && (
                    <span className="flex flex-wrap gap-1">
                      <Button size="sm" onClick={() => setOpen(['matches', z])}>Encontrar equipamentos</Button>
                      {manage && <Button size="sm" look="quiet" onClick={() => setOpen(['zabbix', z])}>Editar</Button>}
                      {manage && z.devices === 0 && <Button size="sm" look="quiet" onClick={() => setOpen(['remove-zabbix', z])}>Apagar</Button>}
                    </span>
                  )}
                </li>
              ))}
            </ul>
          )}
        </QueryState>
      </Section>
      {read.length > 0 && (
        <Section title={`Equipamentos monitorados (${read.length})`} flush>
          <ul>
            {read.toSorted((a, b) => Boolean(b.problem) - Boolean(a.problem)).map((d) => (
              <li key={d.id} className={row}>
                <span className="min-w-0 flex-1 basis-52"><Link to={`/network/equipamentos/${d.id}?aba=monitoramento`} className="font-mono font-medium wrap-anywhere text-action hover:underline">{d.name}</Link><span className="block text-xs text-ink-2">{d.problem || [d.zabbix_id ? `Zabbix, ${d.zabbix_name}` : d.address, d.read_at ? `lido ${fmtAgo(d.read_at)}` : 'esperando a primeira leitura'].join(' · ')}</span></span>
                <Tag on={!d.problem && d.read_at}>{d.problem ? 'Sem resposta' : d.read_at ? 'Lendo' : 'Começando'}</Tag>
              </li>
            ))}
          </ul>
        </Section>
      )}
      {open?.[0] === 'edit' && <AccessDialog access={open[1]} onClose={close} />}
      {open?.[0] === 'devices' && <AccessDevices access={open[1]} onClose={close} />}
      {open?.[0] === 'zabbix' && <ZabbixDialog server={open[1]} onClose={close} />}
      {open?.[0] === 'matches' && <ZabbixMatches server={open[1]} onClose={close} />}
      {(open?.[0] === 'remove' || open?.[0] === 'remove-zabbix') && <Dialog title={`Apagar ${open[1].name}?`} onClose={close} footer={<><Button onClick={close}>Cancelar</Button><Button look="danger" busy={busy} onClick={remove}>Apagar</Button></>}><p>{open[0] === 'remove' ? 'Nenhum equipamento usa este acesso. A senha guardada é apagada junto.' : 'Nenhum equipamento usa este servidor. O token guardado é apagado junto, e nada muda no Zabbix.'}</p></Dialog>}
    </div>
  )
}

// Actions of the removed chat stay here because old entries are still listed.
const actionText = {
  chat_pergunta: 'perguntou no chat',
  'chat.listar_dispositivos': 'listou equipamentos pelo chat', 'chat.resumo_dispositivo': 'consultou um equipamento pelo chat', 'chat.ler_configuracao': 'leu uma configuração pelo chat', 'chat.buscar_configuracao': 'buscou nas configurações pelo chat',
  'chat.comparar_backups': 'comparou versões pelo chat', 'chat.consultar_inventario': 'consultou o inventário pelo chat', 'chat.listar_caminhos': 'consultou os caminhos pelo chat', 'chat.mapear_vizinhanca': 'consultou as ligações pelo chat',
  'chat.listar_achados': 'consultou os achados pelo chat', 'chat.enderecos_livres': 'procurou IPs livres pelo chat',
  conexao_autorizada: 'autorizou a conexão', token_criado: 'criou o token', token_revogado: 'revogou o token',
  backup_enviado: 'enviou um backup', backup_importado: 'recebeu um backup coletado', backup_associado: 'escolheu o equipamento de um backup', backup_liberado: 'liberou um backup para a IA', backup_bloqueado: 'teve um backup bloqueado por trecho suspeito',
  marca_corrigida: 'corrigiu a marca de um backup', suspeita_descartada: 'descartou um trecho suspeito', regra_criada: 'mascarou um trecho', regra_excluida: 'apagou uma regra de máscara',
  equipamento_criado: 'criou um equipamento', equipamento_atualizado: 'editou um equipamento', equipamento_removido: 'apagou um equipamento',
  local_criado: 'criou um local', local_atualizado: 'editou um local', local_removido: 'apagou um local', local_definido: 'definiu o local de equipamentos',
  posicao_definida: 'moveu um equipamento no mapa', posicao_removida: 'voltou um equipamento à posição automática', mapa_reorganizado: 'organizou o mapa automaticamente',
  ligacao_criada: 'criou uma ligação', ligacao_atualizada: 'editou uma ligação', ligacao_completada: 'completou uma ligação', ligacao_confirmada: 'confirmou uma ligação', ligacao_rejeitada: 'rejeitou uma ligação', ligacao_removida: 'apagou uma ligação', sugestoes_geradas: 'procurou ligações', vizinhos_lidos: 'leu os vizinhos de',
  mapa_criado: 'criou o mapa', mapa_renomeado: 'renomeou o mapa para', mapa_apagado: 'apagou o mapa', tv_criada: 'criou um endereço de TV para', tv_cancelada: 'cancelou o endereço de TV', ping_ligado: 'ligou o ping de', ping_desligado: 'desligou o ping de',
  snmp_criado: 'criou o acesso SNMP', snmp_atualizado: 'editou o acesso SNMP', snmp_apagado: 'apagou o acesso SNMP', snmp_ligado: 'ligou o monitoramento de', snmp_desligado: 'desligou o monitoramento de', snmp_em_varios: 'ligou equipamentos no acesso SNMP', zabbix_criado: 'conectou o servidor Zabbix', zabbix_atualizado: 'editou o servidor Zabbix', zabbix_apagado: 'apagou o servidor Zabbix', zabbix_ligado: 'ligou equipamentos no Zabbix', 'mcp.consultar_medicoes': 'consultou as medidas',
  unm_ligado: 'ligou o FTP do UNM2000 para', unm_desligado: 'desligou o FTP do UNM2000', unm_atualizado: 'editou o FTP do UNM2000', unm_senha: 'gerou outra senha para o UNM2000', unm_baixado: 'baixou o arquivo do UNM2000', unm_apagado: 'apagou o arquivo do UNM2000',
  caminho_criado: 'criou um caminho', caminho_atualizado: 'editou um caminho', caminho_removido: 'apagou um caminho', caminhos_reordenados: 'mudou a ordem dos caminhos',
  achado_status_alterado: 'mudou a situação de um achado', achado_status_desfeito: 'desfez a mudança de um achado',
  consulta_livre_ligada: 'ligou a consulta livre em', consulta_livre_desligada: 'desligou a consulta livre em',
  'mcp.consultar_equipamento': 'pediu uma consulta', 'mcp.comando_executado': 'rodou em', 'mcp.comando_recusado': 'teve um comando recusado em',
  'mcp.diagnosticar_equipamento': 'pediu um diagnóstico', 'mcp.acesso_ao_equipamento': 'entrou em um equipamento',
  caso_status_alterado: 'mudou a situação de um caso',
  ipam_rede_criada: 'cadastrou a rede', ipam_rede_removida: 'tirou do cadastro a rede', ipam_reserva_criada: 'reservou', ipam_reserva_removida: 'soltou a reserva', ipam_nome_definido: 'deu nome à rede', ipam_nome_sugerido: 'sugeriu um nome para a rede', llm_configurada: 'configurou a LLM:',
  'mcp.listar_dispositivos': 'listou equipamentos', 'mcp.resumo_dispositivo': 'consultou um equipamento', 'mcp.situacao_da_fila': 'consultou a fila', 'mcp.proximo_da_fila': 'pegou o próximo da fila',
  'mcp.ler_configuracao': 'leu uma configuração', 'mcp.buscar_configuracao': 'buscou nas configurações', 'mcp.comparar_backups': 'comparou versões', 'mcp.gravar_inventario': 'gravou inventário', 'mcp.concluir_leitura': 'concluiu uma leitura',
  'mcp.consultar_inventario': 'consultou o inventário', 'mcp.listar_caminhos': 'consultou os caminhos', 'mcp.registrar_caminho': 'enviou um caminho', 'mcp.mapear_vizinhanca': 'consultou as ligações', 'mcp.registrar_ligacao': 'enviou uma ligação',
  'mcp.listar_achados': 'consultou os achados', 'mcp.registrar_achado': 'enviou um achado', 'mcp.iniciar_analise': 'começou uma análise', 'mcp.finalizar_analise': 'terminou uma análise', 'mcp.initialize': 'conectou',
  'mcp.consultar_portas': 'consultou as portas', 'mcp.enderecos_livres': 'procurou IPs livres', 'mcp.nomear_sub_rede': 'enviou o nome de uma sub-rede',
  'mcp.listar_casos': 'consultou os casos', 'mcp.ler_caso': 'leu um caso', 'mcp.abrir_caso': 'abriu um caso', 'mcp.concluir_caso': 'concluiu um caso', 'mcp.investigar_problema': 'abriu o roteiro de investigação',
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
      text: [label(a.provider), a.target_group === '*' || a.target_group === 'Global' ? 'todos os equipamentos' : `grupo ${a.target_group}`, [a.alert_on_down && 'quedas', a.alert_on_failure && 'falhas de backup', a.alert_on_diff && 'mudanças'].filter(Boolean).join(', ') || 'nenhum evento escolhido'].join(' · '),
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

const ExternalCopy = () => <div className="space-y-4"><Sftp /><Export /></div>

// Every setting of Mimic. `can` is the permission the server asks for; `unless` hides what another item already shows.
const GROUPS = [
  ['Conta', [{ id: 'profile', label: 'Meu perfil', Page: Profile }]],
  ['Coleta', [
    { id: 'credentials', label: 'Credenciais', Page: Credentials, can: 'manage_operations' },
    { id: 'routines', label: 'Rotinas', Page: Routines, can: 'manage_operations' },
    { id: 'unm', label: 'UNM2000', Page: UNMSettings, can: 'manage_system' },
    { id: 'alerts', label: 'Alertas', Page: Alerts, can: 'manage_system' },
  ]],
  ['Cópia externa', [
    { id: 'sftp', label: 'Cópia externa', Page: ExternalCopy, can: 'manage_system' },
    { id: 'export', label: 'Envio dos backups', Page: Export, can: 'export_backups', unless: 'manage_system' },
  ]],
  ['Rede', [
    { id: 'monitoramento', label: 'Monitoramento', Page: MonitoringSettings },
    { id: 'mascaras', label: 'Máscaras de senha', Page: Rules },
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
  const groups = GROUPS.map(([name, items]) => [name, items.filter((i) => (!i.can || user.permissions?.includes(i.can)) && !user.permissions?.includes(i.unless))]).filter(([, items]) => items.length)
  const current = groups.flatMap(([, items]) => items).find((i) => i.id === tab)
  useTitle(current?.label ?? 'Configurações')
  if (!current) return <Navigate to={tab === 'export' ? '/settings/sftp' : '/settings/profile'} replace />
  return (
    <>
      <PageHeader title="Configurações" />
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-4 px-4 pb-8 lg:grid-cols-[13rem_minmax(0,1fr)] lg:gap-6 lg:px-8">
        <Select aria-label="Seção das configurações" className="lg:hidden" value={tab} onChange={(e) => navigate(`/settings/${e.target.value}`)}>
          {groups.map(([name, items]) => <optgroup key={name} label={name}>{items.map((i) => <option key={i.id} value={i.id}>{i.label}</option>)}</optgroup>)}
        </Select>
        <nav aria-label="Seções das configurações" className="max-lg:hidden">
          <ul className="space-y-0.5">
            {groups.flatMap(([, items]) => items).map((i) => <li key={i.id}><Link to={`/settings/${i.id}`} aria-current={i.id === tab ? 'page' : undefined} className={cx('flex min-h-11 items-center rounded-control px-3 text-sm', i.id === tab ? 'bg-selected font-semibold' : 'text-ink-2 hover:bg-surface-3 hover:text-ink')}>{i.label}</Link></li>)}
          </ul>
        </nav>
        <div className="max-w-4xl"><current.Page /></div>
      </div>
    </>
  )
}
