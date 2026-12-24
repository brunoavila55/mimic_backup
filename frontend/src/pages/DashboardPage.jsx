import { useEffect } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { api } from '../api/client'
import { ErrorState } from '../components/ErrorState'
import { Icon } from '../components/Icons'
import { LoadingState } from '../components/LoadingState'
import { useAuth } from '../hooks/useAuth'
import { formatDate, formatTime } from '../lib/format'
import { label } from '../lib/labels'

function Metric({ label, value, detail, tone = '', icon = 'activity' }) {
  return <article className={`react-metric ${tone ? `is-${tone}` : ''}`}><div className="metric-label"><span>{label}</span><Icon name={icon} size={18}/></div><strong>{value}</strong><small>{detail}</small></article>
}

export function DashboardPage() {
  const { user } = useAuth()
  const query = useQuery({ queryKey: ['dashboard'], queryFn: api.dashboard, refetchInterval: 45_000 })
  useEffect(() => { document.title = 'Mimic | Visão geral' }, [])
  if (query.isLoading) return <LoadingState label="Carregando o painel" />
  if (query.isError) return <ErrorState error={query.error} onRetry={query.refetch} />

  const data = query.data
  const stats = data.stats
  const hasNodes = stats.total_nodes > 0
  return <div className="react-dashboard">
    <section className="react-page-hero">
      <div><span className="dashboard-eyebrow"><span className="dashboard-live-dot"/>Visão geral</span><h1>Sua rede, à vista.</h1><p>Backups, mudanças de configuração e próximos passos.</p></div>
      <div className="react-hero-actions"><div className="react-updated"><span>Atualizado</span><strong>{formatTime(data.updated_at)}</strong></div><button className="btn btn-secondary" type="button" onClick={() => query.refetch()} disabled={query.isFetching}><Icon name="refresh" className={query.isFetching ? 'is-spinning' : ''}/>{query.isFetching ? 'Atualizando' : 'Atualizar'}</button><Link to="/nodes" className="btn btn-primary">Ver todos os nodes</Link></div>
    </section>

    {!hasNodes ? <section className="react-onboarding"><div><span className="dashboard-eyebrow">Primeiros passos</span><h2>Comece a proteger a sua rede</h2><p>Cadastre uma credencial, um node e uma rotina de backup. O Mimic começa a guardar o histórico sozinho.</p>{user.permissions?.includes('manage_nodes') ? <a href="/nodes/new" className="btn btn-primary">Cadastrar o primeiro node</a> : <Link to="/nodes" className="btn btn-secondary">Ver nodes</Link>}</div><ol><li><b>01</b><span><strong>Acesso seguro</strong><small>Guarde as credenciais SSH.</small></span></li><li><b>02</b><span><strong>Equipamentos</strong><small>Cadastre roteadores, switches e firewalls.</small></span></li><li><b>03</b><span><strong>Backup automático</strong><small>Escolha uma rotina e confira o backup.</small></span></li></ol></section> : <>
      <section className="react-fleet-summary">
        <article className={`react-readiness ${stats.attention_nodes ? 'is-warning' : 'is-healthy'}`}><div className="react-progress-ring" style={{ '--progress': `${stats.health_rate}%` }}><span><strong>{stats.health_rate}%</strong><small>em dia</small></span></div><div><span className="dashboard-eyebrow">Situação da rede</span><h2>{stats.attention_nodes ? `${stats.attention_nodes} nodes precisam de ação` : 'Está tudo em dia'}</h2><p>{stats.failed_nodes} com falha e {stats.silent_nodes} sem backup recente.</p><a href="#attention">Ver o que fazer</a></div></article>
        <div className="react-metrics"><Metric icon="nodes" label="Nodes ativos" value={stats.active_nodes} detail={`de ${stats.total_nodes} cadastrados`}/><Metric icon="shield" label="Backups com sucesso" value={stats.backups_24h ? `${stats.success_rate_24h}%` : '—'} detail={`${stats.successful_24h} de ${stats.backups_24h} execuções`} tone={stats.failed_24h ? 'warning' : 'success'}/><Metric icon="alert" label="Precisam de atenção" value={stats.attention_nodes} detail="nodes com falha ou desatualizados" tone={stats.attention_nodes ? 'danger' : ''}/><Metric icon="code" label="Mudanças" value={stats.changes_24h} detail="backups com mudança" tone="info"/></div>
      </section>

      <section className="react-dashboard-grid">
        <div className="react-dashboard-main">
          <article id="attention" className="react-panel"><header className="react-panel-header"><div><span className="dashboard-eyebrow">Prioridades</span><h2>Precisa de ação</h2><p>Falhas e backups atrasados, por ordem de urgência.</p></div><span className={`react-count ${stats.attention_nodes ? 'is-danger' : 'is-success'}`}>{stats.attention_nodes} em aberto</span></header>{data.attention.length ? <div className="react-list">{data.attention.map((item) => <Link className={`react-attention is-${item.severity}`} to={`/nodes/${item.node.id}`} key={item.node.id}><i/><div><div><strong>{item.node.name}</strong><span>{item.label}</span></div><b>{item.title}</b><p>{item.detail}</p><small>{item.node.ip} · {item.context}</small></div><Icon name="arrow"/></Link>)}</div> : <div className="react-empty-positive"><span><Icon name="check"/></span><div><strong>Nada pendente</strong><p>Nenhum node com falha ou atrasado.</p></div></div>}</article>
          <article className="react-panel"><header className="react-panel-header"><div><span className="dashboard-eyebrow">Confiabilidade</span><h2>Resultado dos backups · 7 dias</h2><p>Sucessos e falhas por dia.</p></div><div className="react-legend"><span>Sucesso</span><span>Falha</span></div></header><div className="react-chart" role="img" aria-label={`Backups dos últimos 7 dias. ${data.trend.map((day) => `${day.label}: ${day.successful} com sucesso, ${day.failed} com falha`).join('; ')}`}>{data.trend.map((day) => <div className="react-chart-day" key={day.date} title={`${day.successful} com sucesso, ${day.failed} com falha`}><b>{day.total}</b><div><i className="success" style={{ height: `${day.success_height}%` }}/><i className="failed" style={{ height: `${day.failure_height}%` }}/></div><strong>{day.label}</strong><small>{day.date}</small></div>)}</div><footer className="react-panel-footer"><span>{stats.backups_24h} execuções nas últimas 24 horas</span><span>Último sucesso {formatDate(data.last_successful_at)}</span></footer></article>
        </div>
        <aside className="react-dashboard-side">
          <article className="react-panel"><header className="react-panel-header"><div><span className="dashboard-eyebrow">Controles</span><h2>Cobertura e risco</h2><p>Situação dos nodes ativos.</p></div></header><div className="react-coverage"><div><span><b>Backups recentes</b><strong>{stats.healthy_nodes}/{stats.active_nodes}</strong></span><progress aria-label="Backups recentes" value={stats.health_rate} max="100"/><small>{stats.health_rate}% com backup nas últimas 48h</small></div><div><span><b>Agendamento</b><strong>{stats.scheduled_nodes}/{stats.active_nodes}</strong></span><progress aria-label="Agendamento" value={stats.schedule_coverage} max="100"/><small>{stats.schedule_coverage}% com próxima execução marcada</small></div></div><div className="react-risk"><span><Icon name="download" size={17}/></span><div><strong>{stats.pending_export_nodes} envios pendentes</strong><small>{data.sftp.detail}</small></div><b className={`is-${data.sftp.tone}`}>{data.sftp.state}</b></div></article>
          <article className="react-panel"><header className="react-panel-header"><div><span className="dashboard-eyebrow">Agenda</span><h2>Próximas execuções</h2><p>Próximos backups automáticos.</p></div></header><div className="react-list">{data.upcoming.length ? data.upcoming.map((node) => <Link className="react-upcoming" to={`/nodes/${node.id}`} key={node.id}><time><strong>{new Date(node.next_backup_at).toLocaleTimeString('pt-BR', {hour: '2-digit', minute: '2-digit'})}</strong><small>{new Date(node.next_backup_at).toLocaleDateString('pt-BR', {day: '2-digit', month: 'short'})}</small></time><div><strong>{node.name}</strong><small>{node.vendor} · {node.ip}</small></div><span>{node.group}</span></Link>) : <div className="react-empty"><strong>Nenhuma execução marcada</strong><p>Escolha uma rotina ou um horário.</p></div>}</div></article>
        </aside>
      </section>

      <section className="react-intelligence"><article className="react-panel"><header className="react-panel-header"><div><span className="dashboard-eyebrow">Backup e análise da rede</span><h2>Mudanças recentes</h2><p>Últimos backups que trouxeram mudança.</p></div></header><div className="react-list">{data.recent_changes.length ? data.recent_changes.map((backup) => <Link to={`/nodes/${backup.node_id}`} className="react-change" key={backup.id}><div><strong>{backup.node_name}</strong><small>v{backup.version} · {formatDate(backup.created_at)}</small></div><span><b>+{backup.diff_additions}</b><b>-{backup.diff_deletions}</b></span><Icon name="arrow"/></Link>) : <div className="react-empty"><strong>Nenhuma mudança recente</strong><p>As mudanças aparecem depois dos backups.</p></div>}</div></article><article className="react-panel"><header className="react-panel-header"><div><span className="dashboard-eyebrow">Registro</span><h2>Atividade recente</h2><p>Últimos eventos.</p></div></header><div className="react-list">{data.recent_activity.map((entry) => <div className="react-activity" key={entry.id}><i className={`is-${entry.level}`}/><div><strong>{entry.message}</strong><small>{label(entry.category)} · {formatDate(entry.created_at)}</small></div></div>)}</div></article></section>
    </>}
  </div>
}
