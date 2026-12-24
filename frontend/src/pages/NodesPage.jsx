import { useEffect, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router'
import { api } from '../api/client'
import { ErrorState } from '../components/ErrorState'
import { Icon } from '../components/Icons'
import { LoadingState } from '../components/LoadingState'
import { useAuth } from '../hooks/useAuth'
import { formatDate, statusLabel } from '../lib/format'

export function NodesPage() {
  const { user } = useAuth()
  const canManage = user.permissions?.includes('manage_nodes')
  const [searchParams, setSearchParams] = useSearchParams()
  const filters = Object.fromEntries(searchParams)
  const [search, setSearch] = useState(filters.search || '')
  useEffect(() => { document.title = 'Mimic | Nodes' }, [])
  useEffect(() => {
    const timer = window.setTimeout(() => {
      const next = new URLSearchParams(searchParams)
      if (search) next.set('search', search); else next.delete('search')
      if (next.toString() !== searchParams.toString()) setSearchParams(next, { replace: true })
    }, 350)
    return () => window.clearTimeout(timer)
  }, [search, searchParams, setSearchParams])
  const query = useQuery({ queryKey: ['nodes', filters], queryFn: () => api.nodes(filters), placeholderData: keepPreviousData })
  const updateFilter = (key, value) => {
    const next = new URLSearchParams(searchParams)
    if (value) next.set(key, value); else next.delete(key)
    setSearchParams(next)
  }
  if (query.isLoading) return <LoadingState label="Carregando os nodes" />
  if (query.isError) return <ErrorState error={query.error} onRetry={query.refetch} />
  const { nodes, stats, groups } = query.data
  return <div className="react-nodes">
    <section className="react-page-hero"><div><span className="dashboard-eyebrow"><Icon name="nodes" size={14}/>Inventário da rede</span><h1>Nodes</h1><p>Os equipamentos que o Mimic acessa por SSH para fazer backup.</p></div><div className="react-hero-actions"><a href="/nodes/export" className="btn btn-secondary"><Icon name="download"/>Exportar CSV</a>{canManage && <><a href="/nodes/import" className="btn btn-secondary">Importar CSV</a><a href="/nodes/new" className="btn btn-primary"><Icon name="plus"/>Novo node</a></>}</div></section>
    <section className="react-node-stats"><Metric label="Total de nodes" value={stats.total}/><Metric label="Ativos" value={stats.active} tone="success"/><Metric label="Precisam de atenção" value={stats.attention} tone="danger"/><Metric label="Alertas silenciados" value={stats.muted} tone="muted"/></section>
    <section className="react-node-toolbar"><label className="react-search"><Icon name="search"/><input aria-label="Buscar nodes" type="search" className="form-input" placeholder="Buscar por nome, IP, marca, grupo ou etiqueta…" value={search} onChange={(event) => setSearch(event.target.value)}/></label><div><select aria-label="Filtrar por situação" className="form-input" value={filters.status || ''} onChange={(event) => updateFilter('status', event.target.value)}><option value="">Todas as situações</option><option value="active">Só ativos</option><option value="inactive">Inativos</option><option value="success">Em dia</option><option value="error">Com erro</option><option value="pending">Pendente</option><option value="muted">Alertas silenciados</option></select><select aria-label="Filtrar por marca" className="form-input" value={filters.vendor || ''} onChange={(event) => updateFilter('vendor', event.target.value)}><option value="">Todas as marcas</option>{['cisco','mikrotik','huawei','juniper'].map((vendor) => <option value={vendor} key={vendor}>{vendor[0].toUpperCase() + vendor.slice(1)}</option>)}</select><select aria-label="Filtrar por grupo" className="form-input" value={filters.group || ''} onChange={(event) => updateFilter('group', event.target.value)}><option value="">Todos os grupos</option>{groups.map((group) => <option value={group} key={group}>{group}</option>)}</select>{searchParams.size > 0 && <button className="btn btn-ghost btn-sm" type="button" onClick={() => { setSearch(''); setSearchParams({}) }}>Limpar</button>}</div></section>
    <div aria-busy={query.isFetching} className={`react-table-wrap ${query.isFetching ? 'is-updating' : ''}`}><table className="react-table"><thead><tr><th>Node</th><th>Conexão</th><th>Agenda</th><th>Situação</th><th>Último backup</th><th>Estado</th><th aria-label="Ações"/></tr></thead><tbody>{nodes.map((node) => <tr key={node.id} className={node.last_status === 'error' ? 'is-error' : ''}><td><div className="react-node-title"><span><Icon name="nodes"/></span><div><Link to={`/nodes/${node.id}`}>{node.name}</Link><small>{node.group || 'Sem grupo'}{node.tags ? ` · ${node.tags}` : ''}</small></div></div></td><td><code>{node.ip}:{node.port}</code><small className="react-vendor">{node.vendor}</small></td><td><strong>{node.schedule_type === 'routine' ? 'Rotina' : 'Individual'}</strong><small>{node.schedule_type === 'routine' ? node.routine_name || 'Não escolhida' : `A cada ${node.frequency || 24}h${node.backup_hour ? ` at ${node.backup_hour}` : ''}`}</small></td><td><span className={`react-status is-${node.last_status || 'pending'}`}>{statusLabel(node.last_status)}</span></td><td><span>{formatDate(node.last_backup_at)}</span><small>{node.next_backup_at ? `Próximo ${formatDate(node.next_backup_at)}` : 'Sem agendamento'}</small></td><td><span className={`react-status ${node.enabled ? 'is-success' : 'is-muted'}`}>{node.enabled ? 'Ativo' : 'Pausado'}</span></td><td><Link to={`/nodes/${node.id}`} className="react-icon-button" aria-label={`Abrir ${node.name}`}><Icon name="arrow"/></Link></td></tr>)}</tbody></table><div className="inventory-footer"><span>{nodes.length} {nodes.length === 1 ? 'node' : 'nodes'} na lista</span><span>Inventário</span></div>{!nodes.length && <div className="react-empty react-table-empty"><Icon name="nodes" size={28}/><strong>Nenhum node encontrado</strong><p>Mude os filtros ou cadastre o primeiro node.</p></div>}</div>
  </div>
}

function Metric({ label, value, tone = '' }) { return <article className={tone ? `is-${tone}` : ''}><span>{label}</span><strong>{value}</strong></article> }
