import { useEffect, useState } from 'react'
import { Navigate, useLocation, useNavigate } from 'react-router'
import { useAuth } from '../hooks/useAuth'

export function LoginPage() {
  const [form, setForm] = useState({ username: '', password: '' })
  const [code, setCode] = useState(null) // null until the server asks for it
  const [showPassword, setShowPassword] = useState(false)
  const [error, setError] = useState('')
  const { isAuthenticated, isLoading, login, loginPending } = useAuth()
  const navigate = useNavigate()
  const { state } = useLocation()
  const from = state?.from
  const destination = from ? from.pathname + from.search : '/'

  useEffect(() => { document.title = 'Mimic | Entrar' }, [])
  if (!isLoading && isAuthenticated) return <Navigate to={destination} replace />

  const submit = async (event) => {
    event.preventDefault()
    setError('')
    try {
      await login(code === null ? form : { ...form, code })
      navigate(destination, { replace: true })
    } catch (requestError) {
      if (requestError.code === 'code_required') { setCode(''); return }
      if (requestError.code === 'invalid_code') setCode('')
      setError(requestError.message)
    }
  }

  const back = () => { setCode(null); setError(''); setForm({ ...form, password: '' }) }

  return <main className="react-login">
    <section className="react-login-brand">
      <div className="react-login-brand-inner">
        <div className="react-login-logo"><img src="/static/img/logo.svg" alt="Mimic"/><span>Mimic</span></div>
        <span className="dashboard-eyebrow"><span className="dashboard-live-dot"/>Gestão da infraestrutura de rede</span>
        <h1>Conheça a sua rede.<br/><em>Saiba o que corrigir.</em></h1>
        <p>Equipamentos, backups, mapa da rede e análise das configurações em um só lugar.</p>
        <div className="react-login-proof"><div><strong>SHA-256</strong><span>Controle de integridade</span></div><div><strong>AES-GCM</strong><span>Segredos criptografados</span></div><div><strong>RBAC</strong><span>Acesso por perfil</span></div></div>
      </div>
    </section>
    <section className="react-login-panel">
      <form className="react-login-form" onSubmit={submit}>
        <div><span className="dashboard-eyebrow">Acesso seguro</span><h2>{code === null ? 'Bem-vindo de volta' : 'Código de verificação'}</h2><p>{code === null ? 'Entre para abrir o painel.' : 'Abra o aplicativo autenticador no celular e digite os 6 números. Sem o celular, use um código de recuperação.'}</p></div>
        {error && <div className="react-form-error" role="alert">{error}</div>}
        {code === null ? <>
        <label className="form-group"><span>Usuário</span><input className="form-input" name="username" autoComplete="username" autoFocus required value={form.username} onChange={(event) => setForm({ ...form, username: event.target.value })}/></label>
        <label className="form-group"><span>Senha</span><div className="password-input"><input className="form-input" type={showPassword ? 'text' : 'password'} name="password" autoComplete="current-password" required value={form.password} onChange={(event) => setForm({ ...form, password: event.target.value })}/><button type="button" aria-label={showPassword ? 'Ocultar senha' : 'Mostrar senha'} aria-pressed={showPassword} onClick={() => setShowPassword(!showPassword)}>{showPassword ? 'Ocultar' : 'Mostrar'}</button></div></label>
        </> : <label className="form-group"><span>Código</span><input key="code" className="form-input" name="code" autoComplete="one-time-code" autoCapitalize="characters" spellCheck="false" maxLength={24} autoFocus required value={code} onChange={(event) => setCode(event.target.value)}/></label>}
        <button type="submit" className="btn btn-primary react-login-submit" disabled={loginPending}>{loginPending ? 'Entrando…' : 'Entrar'}</button>
        {code !== null && <button type="button" className="btn btn-secondary react-login-submit" onClick={back}>Voltar</button>}
        <small className="react-login-note">Acesso só para pessoas autorizadas.</small>
      </form>
    </section>
  </main>
}
