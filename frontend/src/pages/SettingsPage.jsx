import { useEffect } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Navigate, NavLink, useParams } from 'react-router'
import { api } from '../api/client'
import { ErrorState } from '../components/ErrorState'
import { Icon } from '../components/Icons'
import { LoadingState } from '../components/LoadingState'
import { useAuth } from '../hooks/useAuth'
import { formatDate } from '../lib/format'
import { label } from '../lib/labels'

const definitions = [
  { id: 'profile', label: 'Meu perfil', icon: 'settings', description: 'Seus dados e o seu acesso.', permission: null },
  { id: 'credentials', icon: 'key', description: 'Acessos SSH usados pelos equipamentos.', label: 'Credenciais', permission: 'manage_operations' },
  { id: 'routines', icon: 'clock', description: 'Horários de backup da rede.', label: 'Rotinas', permission: 'manage_operations' },
  { id: 'users', icon: 'nodes', description: 'Contas da equipe e seus acessos.', label: 'Usuários', permission: 'manage_users' },
  { id: 'logs', icon: 'activity', description: 'Tudo o que aconteceu no Mimic.', label: 'Registros', permission: 'view_audit' },
  { id: 'alerts', icon: 'alert', description: 'Avisos de falha e de mudança para a equipe.', label: 'Alertas', permission: 'manage_system' },
  { id: 'sftp', icon: 'download', description: 'Envio dos backups para outro servidor.', label: 'SFTP', permission: 'manage_system' },
  { id: 'export', icon: 'download', description: 'Situação do envio de cada backup.', label: 'Envio', permission: 'export_backups' },
]

const actions = {
  profile: { href: '/settings/profile?legacy=1', label: 'Editar perfil' },
  credentials: { href: '/settings/credentials/new', label: 'Nova credencial' },
  routines: { href: '/settings/routines/new', label: 'Nova rotina' },
  users: { href: '/settings/users/new', label: 'Novo usuário' },
  alerts: { href: '/settings/alerts/new', label: 'Nova regra' },
  sftp: { href: '/settings/sftp?legacy=1', label: 'Editar conexão' },
  export: { href: '/settings/export?legacy=1', label: 'Gerenciar envios' },
}

export function SettingsPage() {
  const { tab } = useParams()
  const { user } = useAuth()
  const available = definitions.filter((item) => !item.permission || user.permissions.includes(item.permission))
  const current = available.find((item) => item.id === tab)
  const query = useQuery({ queryKey: ['settings', tab], queryFn: () => api.settings(tab), enabled: Boolean(current) })
  useEffect(() => { document.title = `Mimic | ${current?.label || 'Configurações'}` }, [current])
  if (!current) return <Navigate to={`/settings/${available[0]?.id || 'profile'}`} replace />

  return <div className="react-settings">
    <section className="react-page-hero"><div><span className="dashboard-eyebrow"><Icon name="settings" size={14}/>Ajustes</span><h1>Configurações</h1><p>Acessos, rotinas, envios e a sua conta.</p></div>{actions[tab] && <a className="btn btn-primary" href={actions[tab].href}>{actions[tab].label}</a>}</section>
    <div className="react-settings-layout"><nav className="react-settings-tabs" aria-label="Seções das configurações"><span className="settings-nav-heading">Configurações</span>{available.map((item) => <NavLink key={item.id} to={`/settings/${item.id}`} className={({ isActive }) => isActive ? 'active' : ''}><Icon name={item.icon} size={17}/>{item.label}</NavLink>)}</nav>
    <section className="react-settings-content"><div className="settings-section-heading"><h2>{current.label}</h2><p>{current.description}</p></div>
      {query.isLoading && <LoadingState label={`Carregando ${current.label.toLowerCase()}`} />}
      {query.isError && (
        <ErrorState error={query.error} onRetry={query.refetch}/>
      )}
      {query.data && (
        <SettingsContent tab={tab} data={query.data} currentUser={user}/>
      )}
    </section></div>
  </div>
}

function SettingsContent({ tab, data, currentUser }) {
  if (tab === 'profile') return <div className="react-profile-card">{data.avatar ? <img src={data.avatar} alt=""/> : <span className="profile-initials" aria-hidden="true">{data.username.slice(0, 2).toUpperCase()}</span>}<div><span className="dashboard-eyebrow">Você entrou como</span><h2>{data.username}</h2><p>{data.email || 'Sem e-mail'}</p><span className="react-status is-success">{label(data.role)}</span><small>Conta criada em {formatDate(data.created_at)}</small></div></div>
  if (tab === 'credentials') return <CardGrid items={data.credentials} empty="Nenhuma credencial cadastrada">{(item) => <SettingCard key={item.id} eyebrow={`SSH · porta ${item.port}`} title={item.name} subtitle={item.username || 'Sem usuário'} meta={item.node_count === 1 ? '1 node usa' : `${item.node_count} nodes usam`} state={item.has_password ? 'Protegida' : 'Falta a senha'} tone={item.has_password ? 'success' : 'warning'} href={`/settings/credentials/${item.id}/edit`}/>}</CardGrid>
  if (tab === 'routines') return <CardGrid items={data.routines} empty="Nenhuma rotina cadastrada">{(item) => <SettingCard key={item.id} eyebrow={`A cada ${item.frequency}h · ${item.backup_hour || 'sem horário'}`} title={item.name} subtitle={item.description || 'Sem descrição'} meta={item.node_count === 1 ? '1 node usa' : `${item.node_count} nodes usam`} state={item.enabled ? 'Ativa' : 'Pausada'} tone={item.enabled ? 'success' : 'muted'} href={`/settings/routines/${item.id}/edit`}/>}</CardGrid>
  if (tab === 'users') return <CardGrid items={data.users} empty="Nenhum usuário">{(item) => <SettingCard key={item.id} eyebrow={item.id === data.current_user_id ? 'Sessão atual' : 'Membro da equipe'} title={item.username} subtitle={item.email || 'Sem e-mail'} meta={`Criado em ${formatDate(item.created_at)}`} state={label(item.role)} tone={item.role === 'Administrator' ? 'success' : 'muted'} href={`/settings/users/${item.id}/edit`}/>}</CardGrid>
  if (tab === 'alerts') return <CardGrid items={data.alerts} empty="Nenhuma regra cadastrada">{(item) => <SettingCard key={item.id} eyebrow={`${label(item.provider)} · ${item.target_group === '*' || item.target_group === 'Global' ? 'Todos os nodes' : item.target_group}`} title={item.name} subtitle={[item.alert_on_failure && 'Falhas', item.alert_on_diff && 'Mudanças'].filter(Boolean).join(' + ') || 'Nenhum evento escolhido'} meta={item.configured ? 'Destino configurado' : 'Falta o destino'} state={item.enabled ? 'Ativa' : 'Desativada'} tone={item.enabled && item.configured ? 'success' : 'warning'} href={`/settings/alerts/${item.id}/edit`}/>}</CardGrid>
  if (tab === 'logs' && !data.logs.length) return <div className="react-empty"><Icon name="activity" size={28}/><strong>Nenhuma atividade ainda</strong><p>Os eventos aparecem aqui conforme o sistema trabalha.</p></div>
  if (tab === 'logs') return <div className="react-log-list">{data.logs.map((entry) => <article key={entry.id}><i className={`is-${entry.level}`}/><div><span><b>{label(entry.category)}</b><time>{formatDate(entry.created_at, true)}</time></span><strong>{entry.message}</strong>{entry.details && <code>{entry.details}</code>}</div></article>)}</div>
  if (tab === 'sftp') return <div className="react-connection-card"><div className={`react-connection-icon ${data.configured ? 'is-success' : ''}`}><Icon name={data.configured ? 'check' : 'alert'} size={25}/></div><div><span className="dashboard-eyebrow">Envio remoto</span><h2>{data.configured ? `${data.host}:${data.port}` : 'O SFTP não está configurado'}</h2><p>{data.configured ? `${data.username} · ${data.path || '/'}` : 'Cadastre um servidor para receber os backups.'}</p><div><span className={`react-status ${data.enabled ? 'is-success' : 'is-muted'}`}>{data.enabled ? 'Envio automático ativo' : 'Envio automático pausado'}</span><span className="react-status">Último resultado: {label(data.last_export_status || 'never')}</span></div>{data.last_export_at && <small>Último envio {formatDate(data.last_export_at)}</small>}</div></div>
  if (tab === 'export') return <div className="react-table-wrap standalone"><table className="react-table"><thead><tr><th>Node</th><th>Conexão</th><th>Grupo</th><th>Último backup</th><th>Envio</th></tr></thead><tbody>{data.nodes.map((node) => <tr key={node.id}><td><strong>{node.name}</strong><small>{node.vendor}</small></td><td><code>{node.ip}</code></td><td>{node.group}</td><td>{formatDate(node.backup_at)}</td><td><span className={`react-status is-${node.export_state === 'exported' ? 'success' : node.export_state === 'pending' ? 'pending' : 'muted'}`}>{label(node.export_state)}</span></td></tr>)}</tbody></table></div>
  return <p>{currentUser.username}</p>
}

function CardGrid({ items, empty, children }) {
  if (!items.length) return <div className="react-empty"><strong>{empty}</strong></div>
  return <div className="react-setting-grid">{items.map(children)}</div>
}

function SettingCard({ eyebrow, title, subtitle, meta, state, tone, href }) {
  return <a className="react-setting-card" href={href}><div><span>{eyebrow}</span><h2>{title}</h2><p>{subtitle}</p></div><footer><small>{meta}</small><span className={`react-status is-${tone}`}>{state}</span></footer></a>
}
