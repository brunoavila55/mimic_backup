import { useState } from 'react'
import { Logo } from '../components/logo'
import { Button, Field, Input, Notice } from '../components/ui'
import { useTitle } from '../lib/hooks'
import { useSession } from '../lib/session'

const MESSAGES = { 401: 'Usuário ou senha incorretos.', 429: 'Muitas tentativas. Aguarde um minuto e tente de novo.' }

export default function LoginPage() {
  const { status, expired, error: offline, login, reload } = useSession()
  useTitle('Entrar')
  const [form, setForm] = useState({ username: '', password: '' })
  const [error, setError] = useState(null)
  const [busy, setBusy] = useState(false)
  const bind = (k) => ({ value: form[k], onChange: (e) => setForm({ ...form, [k]: e.target.value }) })

  const submit = async (e) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await login(form)
    } catch (err) {
      setError(MESSAGES[err.status] ?? err.message)
      setBusy(false)
    }
  }
  return (
    <main className="grid min-h-full place-items-center px-4 py-10">
      <div className="w-full max-w-sm">
        <div className="mb-7 flex flex-col items-center text-center">
          <Logo size={72} />
          <h1 className="mt-3 text-xl font-semibold">Mimic</h1>
          <p className="mt-1 text-sm text-ink-2">Use o mesmo usuário dos backups.</p>
        </div>
        {status === 'offline' ? (
          <Notice tone="danger" title="Servidor indisponível" action={<Button size="sm" onClick={reload}>Tentar de novo</Button>}>
            {offline?.message}
          </Notice>
        ) : (
          <form onSubmit={submit} className="space-y-4 rounded-panel border border-line bg-surface p-5">
            {expired && !error && <Notice>Sua sessão terminou. Entre de novo para continuar de onde parou.</Notice>}
            {error && <Notice tone="danger">{error}</Notice>}
            <Field label="Usuário">
              {/* The login screen has a single purpose, so focus starts in its first field. */}
              {/* eslint-disable-next-line jsx-a11y/no-autofocus */}
              {(p) => <Input {...p} {...bind('username')} autoComplete="username" autoCapitalize="none" spellCheck={false} autoFocus required />}
            </Field>
            <Field label="Senha">
              {(p) => <Input {...p} {...bind('password')} type="password" autoComplete="current-password" required />}
            </Field>
            <Button type="submit" look="primary" busy={busy} className="w-full">Entrar</Button>
          </form>
        )}
      </div>
    </main>
  )
}
