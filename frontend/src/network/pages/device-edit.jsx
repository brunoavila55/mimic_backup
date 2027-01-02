import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronRight, FileSpreadsheet, FileUp, Play, Trash2 } from 'lucide-react'
import { useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { action, apiFetch } from '../../api/client'
import { DeleteDialog } from '../components/delete-device'
import { SitePicker } from '../components/device-form'
import { devicesQuery } from '../components/device-picker'
import { Button, buttonClass, checkboxClass, cx, Field, Input, Notice, Page, PageTitle, QueryState, Select, useAction, useToast } from '../components/ui'
import { nodeQuery } from '../components/collection'
import { api } from '../lib/api'
import { FREQUENCIES, fmtSchedule, plural } from '../lib/format'
import { useFilters, useTitle } from '../lib/hooks'
import { ROLES, roleLabel, VENDORS, vendorLabel } from '../lib/labels'
import { useSession } from '../lib/session'
import { MAX_FILES, useUploads } from '../lib/uploads'

const LIST = '/network/equipamentos'
const SSH_VENDORS = ['mikrotik', 'huawei', 'cisco', 'juniper', 'hillstone']
const WEEKDAYS = ['Segunda-feira', 'Terça-feira', 'Quarta-feira', 'Quinta-feira', 'Sexta-feira', 'Sábado', 'Domingo']
const MODES = {
  ssh: ['Coleta por SSH', 'O Mimic busca sozinho.'],
  arquivo: ['Arquivo', 'Você envia o .txt.'],
  csv: ['Planilha CSV', 'Vários de uma vez.'],
  sem: ['Sem backup', 'Só aparece no mapa.'],
}
const lists = ['devices', 'device', 'node', 'map', 'overview', 'dashboard', 'sites', 'backups', 'pending', 'queue', 'settings', 'node-options']

function Modes({ value, onChange, options }) {
  return (
    <fieldset>
      <legend className="pb-2 text-sm font-medium">Como a configuração chega ao Mimic?</legend>
      <div className="flex flex-wrap gap-3">
        {options.map((k) => (
          <label key={k} className={cx('grid flex-[1_1_12rem] cursor-pointer grid-cols-[1rem_minmax(0,1fr)] gap-x-3 rounded-panel border px-4 py-3.5 text-sm', value === k ? 'border-action bg-selected outline-1 -outline-offset-2 outline-action' : 'border-line-strong hover:bg-surface')}>
            <input type="radio" name="modo" className="mt-0.5 size-4 shrink-0 accent-(--action)" checked={value === k} onChange={() => onChange(k)} />
            <span className="font-semibold">{MODES[k][0]}</span>
            <span className="col-start-2 text-ink-2">{MODES[k][1]}</span>
          </label>
        ))}
      </div>
    </fieldset>
  )
}

function Part({ title, text, children }) {
  return (
    <section className="flex flex-wrap gap-x-8 gap-y-4 border-t border-line pt-6">
      <div className="flex-[1_1_12rem]"><h2 className="text-base font-semibold">{title}</h2><p className="mt-1 text-sm text-ink-2">{text}</p></div>
      <div className="flex min-w-0 flex-[3_1_28rem] flex-wrap gap-4 max-sm:flex-[1_1_100%]">{children}</div>
    </section>
  )
}

const wide = 'min-w-[min(100%,14rem)] flex-[1_1_45%]'

/** Values of the form, from a device and its SSH registration, when they exist. */
function initial(device, node, options, asked) {
  const routine = node ? (node.schedule_type === 'routine' ? node.routine_id : 'proprio') : (options.routines.find((r) => r.enabled)?.id ?? 'proprio')
  return {
    name: device?.name ?? asked.name, role: device?.role ?? '', site_id: device?.site_id ?? null,
    vendor: (node?.vendor ?? device?.vendor ?? asked.vendor ?? '').toLowerCase(), model: device?.model ?? '',
    ip: node?.ip ?? '', port: String(node?.port || 22), credential_id: String(node ? (node.credential_id ?? '') : (options.credentials.toSorted((a, b) => b.node_count - a.node_count)[0]?.id ?? '')),
    username: node?.username ?? '', password: '', access_agent_id: String(node?.access_agent_id ?? ''),
    routine: String(routine ?? 'proprio'), frequency: String(node?.frequency || 24), backup_hour: node?.backup_hour || (node ? '' : '03:00'), backup_day: node?.backup_day ?? '',
    enabled: node?.enabled ?? true, tags: node?.tags ?? '', ai_visible: device ? device.reading !== 'oculto' : false,
  }
}

function DeviceForm({ device, node, options, mode, asked }) {
  const [form, setForm] = useState(() => initial(device, node, options, asked))
  const { user } = useSession()
  const { run, busy } = useAction()
  const toast = useToast()
  const client = useQueryClient()
  const navigate = useNavigate()
  const set = (k) => (e) => setForm((f) => ({ ...f, [k]: e.target.type === 'checkbox' ? e.target.checked : e.target.value }))
  const ssh = mode === 'ssh'
  const first = ssh && !node
  const own = form.routine === 'proprio'
  const credential = options.credentials.find((c) => String(c.id) === form.credential_id)

  const saveNode = async () => {
    const body = new FormData()
    const fields = { name: form.name.trim(), vendor: form.vendor, ip: form.ip.trim(), port: form.port, credential_id: form.credential_id, access_agent_id: form.access_agent_id, tags: form.tags, group: node?.group ?? '', schedule_type: own ? 'individual' : 'routine', routine_id: own ? '' : form.routine, frequency: form.frequency, backup_hour: form.backup_hour, backup_day: form.backup_day, enabled: form.enabled ? 'on' : '', ai_visible: form.ai_visible ? 'on' : '' }
    for (const [k, v] of Object.entries(fields)) body.set(k, v)
    if (!form.credential_id) {
      body.set('username', form.username.trim())
      body.set('password', form.password)
    }
    return (await apiFetch(`/nodes${node ? `/${node.id}` : ''}`, { method: 'POST', body })).id
  }
  const submit = async (e) => {
    e.preventDefault()
    const common = { site_id: form.site_id, ai_visible: form.ai_visible, ...(form.role && { role: form.role }) }
    const id = await run(async () => {
      if (!ssh) {
        const body = { ...common, role: form.role || 'outro', name: form.name.trim(), vendor: form.vendor, model: form.model.trim() }
        return (await api(device ? `/devices/${device.id}` : '/devices', { method: device ? 'PATCH' : 'POST', body })).id
      }
      // A device that gains SSH is found by its name, so the name goes first.
      if (device && !node) await api(`/devices/${device.id}`, { method: 'PATCH', body: { name: form.name.trim() } })
      const nodeId = await saveNode()
      const { items } = await client.fetchQuery({ ...devicesQuery, staleTime: 0 })
      const saved = items.find((d) => d.collection?.node_id === nodeId)
      if (!saved) throw new Error('O equipamento foi salvo, mas ainda não apareceu na lista. Atualize a página em instantes.')
      await api(`/devices/${saved.id}`, { method: 'PATCH', body: common })
      if (first && form.enabled && user.can_run) await action(`/nodes/${nodeId}/trigger`).catch((err) => toast(err.message, { tone: 'danger' }))
      return saved.id
    }, { refresh: lists, success: first ? 'Equipamento salvo. O primeiro backup começou.' : 'Equipamento salvo.' })
    if (id) navigate(`${LIST}/${id}`, { replace: true })
  }

  return (
    <form onSubmit={submit} className="space-y-6">
      <Part title="Equipamento" text="Como ele aparece nas listas e no mapa.">
        <Field label="Nome" className={wide}>{(p) => <Input {...p} value={form.name} onChange={set('name')} maxLength={120} required />}</Field>
        <Field label="Local" optional hint="Cidade ou POP. Se não existir, digite e escolha Criar." className={wide}>{(p) => <SitePicker {...p} value={form.site_id} onChange={(v) => setForm((f) => ({ ...f, site_id: v }))} />}</Field>
        <Field label="Marca" optional={!ssh} className={wide}>
          {(p) => (
            <Select {...p} value={form.vendor} onChange={set('vendor')} required={ssh}>
              <option value="">{ssh ? 'Escolha a marca' : 'Não informada'}</option>
              {(ssh ? SSH_VENDORS : [...new Set([...VENDORS, form.vendor].filter(Boolean))]).map((v) => <option key={v} value={v}>{vendorLabel(v)}</option>)}
            </Select>
          )}
        </Field>
        <Field label="Função" className={wide}>
          {(p) => <Select {...p} value={form.role} onChange={set('role')}>{!device && <option value="">{ssh ? 'Reconhecer pelo nome' : 'Não informada'}</option>}{ROLES.map((r) => <option key={r} value={r}>{roleLabel[r]}</option>)}</Select>}
        </Field>
        {!ssh && <Field label="Modelo" optional className={wide}>{(p) => <Input {...p} value={form.model} onChange={set('model')} maxLength={120} />}</Field>}
      </Part>
      {ssh && (
        <>
          <Part title="Acesso" text="Por onde o Mimic entra para ler. Use um usuário só de leitura.">
            <Field label="IP ou hostname" className="min-w-0 flex-[3_1_14rem]">{(p) => <Input {...p} className="font-mono" value={form.ip} onChange={set('ip')} maxLength={253} spellCheck={false} autoCapitalize="off" required />}</Field>
            <Field label="Porta SSH" className="flex-[1_1_6rem]">{(p) => <Input {...p} type="number" min="1" max="65535" className="font-mono" value={form.port} onChange={set('port')} required />}</Field>
            <Field label="Credencial" hint={credential?.node_count > 0 && `A mesma de ${plural(credential.node_count, 'equipamento', 'equipamentos')}.`} className="min-w-0 flex-[1_1_100%]">
              {(p) => <Select {...p} value={form.credential_id} onChange={set('credential_id')}><option value="">Usuário e senha só deste equipamento</option>{options.credentials.map((c) => <option key={c.id} value={c.id}>{c.name}{c.username && ` (${c.username})`}</option>)}</Select>}
            </Field>
            {!form.credential_id && (
              <>
                <Field label="Usuário" className={wide}>{(p) => <Input {...p} value={form.username} onChange={set('username')} autoComplete="off" autoCapitalize="off" required />}</Field>
                <Field label="Senha" hint={node && 'Deixe vazio para manter a atual.'} className={wide}>{(p) => <Input {...p} type="password" value={form.password} onChange={set('password')} autoComplete="new-password" required={!node} />}</Field>
              </>
            )}
            {options.agents.length > 0 && <Field label="Agente de acesso" hint="Só para equipamento que se alcança por outro ponto da rede." className="min-w-0 flex-[1_1_100%]">{(p) => <Select {...p} value={form.access_agent_id} onChange={set('access_agent_id')}><option value="">Direto deste servidor</option>{options.agents.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}</Select>}</Field>}
          </Part>
          <Part title="Quando fazer backup" text="A rotina vale para todos que a usam.">
            <Field label="Rotina" className="min-w-0 flex-[1_1_100%]">
              {(p) => <Select {...p} value={form.routine} onChange={set('routine')}>{options.routines.map((r) => <option key={r.id} value={r.id}>{r.name}: {fmtSchedule(r).toLowerCase()}{!r.enabled && ' (pausada)'}</option>)}<option value="proprio">Horário próprio deste equipamento</option></Select>}
            </Field>
            {own && (
              <>
                <Field label="Frequência" className="min-w-0 flex-[1_1_10rem]">{(p) => <Select {...p} value={form.frequency} onChange={set('frequency')}>{Object.entries(FREQUENCIES).map(([v, l]) => <option key={v} value={v}>{l}</option>)}</Select>}</Field>
                {form.frequency === '168' && <Field label="Dia" className="min-w-0 flex-[1_1_10rem]">{(p) => <Select {...p} value={form.backup_day} onChange={set('backup_day')}><option value="">Qualquer dia</option>{WEEKDAYS.map((d, i) => <option key={d} value={i}>{d}</option>)}</Select>}</Field>}
                <Field label="Horário" optional className="min-w-0 flex-[1_1_8rem]">{(p) => <Input {...p} type="time" value={form.backup_hour} onChange={set('backup_hour')} />}</Field>
              </>
            )}
            <label className="flex flex-[1_1_100%] cursor-pointer items-center gap-3 text-sm"><input type="checkbox" className={checkboxClass} checked={form.enabled} onChange={set('enabled')} />Backup automático ligado</label>
          </Part>
        </>
      )}
      <details open={!device} className="group border-t border-line pt-3">
        <summary className="flex min-h-11 cursor-pointer list-none items-center gap-2 text-sm font-medium text-action"><ChevronRight size={16} className="transition-transform group-open:rotate-90" aria-hidden />Mais opções: {ssh && 'etiquetas e '}acesso da IA</summary>
        <div className="flex flex-wrap gap-x-6 gap-y-4 py-3">
          {ssh && <Field label="Etiquetas" optional hint="Separe com vírgula." className={wide}>{(p) => <Input {...p} value={form.tags} onChange={set('tags')} maxLength={120} placeholder="borda, rádio" />}</Field>}
          <div className={cx(wide, 'text-sm')}>
            <label className="flex min-h-8 cursor-pointer items-center gap-3 font-medium"><input type="checkbox" className={checkboxClass} checked={form.ai_visible} onChange={set('ai_visible')} aria-describedby="mostrar-ia" />Mostrar para a IA</label>
            <p id="mostrar-ia" className="mt-1 text-ink-2">Sem marcar, o backup funciona igual, mas nenhuma IA vê o equipamento.{device?.reading === 'oculto' && form.ai_visible && ' Ao salvar, os arquivos ainda esperam você conferir as senhas.'}</p>
          </div>
        </div>
      </details>
      <div className="flex flex-wrap justify-end gap-2 border-t border-line pt-4">
        <Link to={device ? `${LIST}/${device.id}` : LIST} className={buttonClass()}>Cancelar</Link>
        <Button type="submit" look="primary" icon={first && form.enabled ? Play : undefined} busy={busy}>{first && form.enabled ? 'Salvar e fazer o primeiro backup' : 'Salvar'}</Button>
      </div>
    </form>
  )
}

function Files() {
  const { add } = useUploads()
  const toast = useToast()
  const navigate = useNavigate()
  const input = useRef(null)
  const send = (e) => {
    if (!e.target.files.length) return
    const { skipped } = add(e.target.files)
    if (skipped) toast(`São até ${MAX_FILES} arquivos por vez. ${skipped} ficaram de fora.`, { tone: 'danger' })
    navigate('/network/enviar')
  }
  return (
    <Part title="Arquivos" text={`Um .txt por equipamento, até ${MAX_FILES} de uma vez. Você também pode soltar os arquivos em qualquer tela.`}>
      <div className="space-y-3 text-sm">
        <p className="text-ink-2">O Mimic reconhece o nome e a marca pelo texto e esconde as senhas. Se não reconhecer, ele pergunta.</p>
        <div className="flex flex-wrap gap-2"><Button look="primary" icon={FileUp} onClick={() => input.current.click()}>Escolher arquivos</Button><Link to="/network/enviar" className={buttonClass()}>Colar o texto</Link></div>
        <input ref={input} type="file" multiple hidden accept=".txt,.rsc,.cfg,.log,.conf,.backup,text/plain" onChange={send} />
      </div>
    </Part>
  )
}

const CSV_HEADER = 'name,vendor,ip,port,username,password,group,tags,schedule_type,frequency,backup_hour,backup_day,credential_name,routine_name,agent_name,enabled,ai_visible'

function Csv() {
  const { run, busy } = useAction()
  const input = useRef(null)
  const [result, setResult] = useState(null)
  const send = async (e) => {
    const file = e.target.files[0]
    e.target.value = '' // the same file may be chosen again after a fix
    if (!file) return
    const body = new FormData()
    body.set('csv_file', file)
    const r = await run(() => apiFetch('/nodes/import', { method: 'POST', body }), { refresh: lists })
    if (r) setResult(r)
  }
  return (
    <Part title="Planilha" text="Cada linha vira um equipamento com coleta por SSH.">
      <div className="min-w-0 flex-1 space-y-4 text-sm">
        <p className="text-ink-2">A primeira linha tem os nomes das colunas. Só <code className="font-mono text-ink">name</code>, <code className="font-mono text-ink">vendor</code> e <code className="font-mono text-ink">ip</code> são obrigatórias. A coluna <code className="font-mono text-ink">group</code> vira o local.</p>
        <code className="block rounded-control border border-line bg-code px-4 py-3 font-mono text-xs wrap-anywhere">{CSV_HEADER}</code>
        <p className="text-ink-2">Marcas: {SSH_VENDORS.join(', ')}. As credenciais e rotinas citadas já precisam existir. A IA só vê os que têm <code className="font-mono text-ink">ai_visible</code> com true.</p>
        <Button look="primary" icon={FileSpreadsheet} busy={busy} onClick={() => input.current.click()}>Escolher a planilha</Button>
        <input ref={input} type="file" hidden accept=".csv,text/csv" onChange={send} />
        {result && (
          <Notice tone={result.error ? 'danger' : result.problems.length ? 'warn' : 'ok'} title={result.error || result.message} action={!result.error && <Link to={LIST} className={buttonClass('secondary', 'sm')}>Ver equipamentos</Link>}>
            {result.problems.length > 0 && <ul className="max-h-64 list-disc overflow-y-auto pl-4">{result.problems.map((t) => <li key={t} className="wrap-anywhere">{t}</li>)}</ul>}
          </Notice>
        )}
      </div>
    </Part>
  )
}

const optionsQuery = { queryKey: ['node-options'], queryFn: () => apiFetch('/nodes/options') }

export function NewDevicePage() {
  useTitle('Novo equipamento')
  const f = useFilters()
  const mode = MODES[f.get('modo')] ? f.get('modo') : 'ssh'
  const options = useQuery(optionsQuery)
  const asked = { name: f.get('name'), vendor: f.get('vendor') }
  return (
    <Page>
      <PageTitle title="Novo equipamento" back={{ to: LIST, label: 'Equipamentos' }} />
      <Modes value={mode} onChange={(modo) => f.set({ modo })} options={Object.keys(MODES)} />
      {mode === 'arquivo' ? <Files /> : mode === 'csv' ? <Csv /> : <QueryState query={options}>{(o) => <DeviceForm options={o} mode={mode} asked={asked} />}</QueryState>}
    </Page>
  )
}

export function EditDevicePage() {
  const id = Number(useParams().id)
  const device = useQuery({ queryKey: ['device', id], queryFn: () => api(`/devices/${id}`) })
  const nodeId = device.data?.collection?.node_id
  const node = useQuery({ ...nodeQuery(nodeId), enabled: Boolean(nodeId) })
  const options = useQuery(optionsQuery)
  const [mode, setMode] = useState('sem')
  const [deleting, setDeleting] = useState(false)
  useTitle(device.data ? `Editar ${device.data.name}` : 'Editar equipamento')
  return (
    <Page>
      <QueryState query={device}>
        {(d) => (
          <>
            <PageTitle title={<>Editar <span className="font-mono">{d.name}</span></>} back={{ to: `${LIST}/${id}`, label: d.name }}>
              <Button look="danger" icon={Trash2} onClick={() => setDeleting(true)}>Apagar</Button>
            </PageTitle>
            {!nodeId && <Modes value={mode} onChange={setMode} options={['ssh', 'sem']} />}
            <QueryState query={options}>
              {(o) => nodeId ? <QueryState query={node}>{(n) => <DeviceForm device={d} node={n.node} options={o} mode="ssh" asked={{}} />}</QueryState> : <DeviceForm device={d} options={o} mode={mode} asked={{}} />}
            </QueryState>
            {deleting && <DeleteDialog device={d} onClose={() => setDeleting(false)} />}
          </>
        )}
      </QueryState>
    </Page>
  )
}
