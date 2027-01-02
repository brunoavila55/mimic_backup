import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { Logo } from '../components/logo'
import { Button, Notice, Skeleton, useAction } from '../components/ui'
import { api } from '../lib/api'
import { useTitle } from '../lib/hooks'
import { providerLabel } from '../lib/providers'
import { useSession } from '../lib/session'

const CHECKED = ['client_id', 'redirect_uri', 'response_type', 'code_challenge', 'code_challenge_method', 'scope', 'resource']
const options = [
  { value: 'read', title: 'Só consultar', text: 'Lê configurações, ligações e achados. Não grava nada.' },
  { value: 'read_write', title: 'Consultar e registrar', text: 'Também lê a fila, grava o inventário e registra achados. Quando você pedir, consulta o log e o estado de um MikroTik na hora, só leitura. Nunca apaga nada nem altera equipamentos.' },
]

// Claude or ChatGPT sends the person here to approve the connection.
export default function AuthorizePage() {
  const { user } = useSession()
  const { run, busy } = useAction()
  const [params] = useSearchParams()
  const [scope, setScope] = useState('read')
  const [leaving, setLeaving] = useState(false)
  const check = Object.fromEntries(CHECKED.map((k) => [k, params.get(k) ?? '']))
  const request = { ...check, state: params.get('state') ?? '' }
  const q = useQuery({ queryKey: ['oauth-request', check], queryFn: () => api(`/oauth/request?${new URLSearchParams(check)}`), retry: false, refetchOnWindowFocus: false })
  const name = q.data ? providerLabel(q.data.provider) : ''
  useTitle(name ? `Conectar o ${name}` : 'Conectar')

  const decide = async (allow) => {
    const r = await run(() => api('/oauth/request', { method: 'POST', body: { request, allow, scope } }))
    if (!r) return
    setLeaving(true)
    window.location.assign(r.redirect) // the server only accepts the official address of each service
  }
  return (
    <main className="grid min-h-full place-items-center px-4 py-10">
      <div className="w-full max-w-md">
        <div className="mb-6 flex justify-center"><Logo size={88} /></div>
        {q.isPending ? (
          <Skeleton className="h-72" />
        ) : q.isError ? (
          <Notice tone="danger" title="Não foi possível conectar" action={<Link to="/network/ia/conectar" className="font-medium underline underline-offset-4">Ver o passo a passo</Link>}>{q.error.message}</Notice>
        ) : (
          <div className="space-y-4 rounded-panel border border-line bg-surface p-5">
            <div>
              <h1 className="text-xl font-semibold">Conectar o {name} à rede?</h1>
              <p className="mt-1 text-sm text-ink-2">Você entrou como {user.name}. O histórico vai mostrar as consultas desta conexão.</p>
            </div>
            <fieldset className="space-y-2">
              <legend className="mb-2 text-sm font-medium">O que o {name} pode fazer</legend>
              {options.filter((o) => o.value === 'read' || q.data.can_write).map((o) => (
                <label key={o.value} aria-label={o.title} className="flex cursor-pointer gap-3 rounded-control border border-line p-3 text-sm has-checked:border-line-strong has-checked:bg-selected">
                  <input type="radio" name="scope" value={o.value} checked={scope === o.value} onChange={() => setScope(o.value)} className="mt-0.5 size-4 shrink-0 accent-brand" />
                  <span><span className="font-medium">{o.title}</span><span className="block text-ink-2">{o.text}</span></span>
                </label>
              ))}
            </fieldset>
            <Notice>IPs, nomes de equipamentos e o desenho da rede serão enviados ao {name}. Senhas e chaves mascaradas não são.</Notice>
            <Notice tone="warn">Autorize só se foi você que começou esta conexão agora.</Notice>
            <div className="flex flex-wrap justify-end gap-2">
              <Button disabled={busy || leaving} onClick={() => decide(false)}>Cancelar</Button>
              <Button look="primary" busy={busy || leaving} onClick={() => decide(true)}>Autorizar</Button>
            </div>
          </div>
        )}
      </div>
    </main>
  )
}
