import { useState } from 'react'
import { api } from '../../api/client'
import { Button, Dialog, Input, Section, useAction } from './ui'

function Field({ label, ...rest }) {
  return <label className="grid gap-1 text-sm"><span className="font-medium">{label}</span><Input required {...rest} /></label>
}
const codeField = { label: 'Código do aplicativo', autoComplete: 'one-time-code', spellCheck: false, maxLength: 24 }

/** Password, then the QR code, then the recovery codes. */
function Enable({ onClose }) {
  const { run, busy } = useAction()
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const [setup, setSetup] = useState(null)
  const [recovery, setRecovery] = useState(null)
  const submit = async (e) => {
    e.preventDefault()
    if (!setup) {
      const result = await run(() => api.setupTwoFactor({ password }))
      if (result) setSetup(result)
      return
    }
    const result = await run(() => api.enableTwoFactor({ code }), { refresh: ['settings'] })
    if (result) setRecovery(result.recovery_codes)
    else setCode('')
  }
  if (recovery) {
    return (
      <Dialog title="Guarde os códigos de recuperação" onClose={onClose} footer={<Button look="primary" onClick={onClose}>Já guardei</Button>}>
        <div className="grid gap-3 text-sm">
          <p>A verificação está ligada. Sem o celular, cada código abaixo serve para entrar uma vez. Eles não aparecem de novo: anote ou salve fora do celular.</p>
          <ul className="grid gap-x-4 gap-y-1 font-mono sm:grid-cols-2">{recovery.map((c) => <li key={c}>{c}</li>)}</ul>
        </div>
      </Dialog>
    )
  }
  return (
    <Dialog title="Ligar a verificação em duas etapas" onClose={onClose} footer={<><Button onClick={onClose}>Cancelar</Button><Button type="submit" form="two-factor" look="primary" busy={busy}>{setup ? 'Ligar' : 'Continuar'}</Button></>}>
      <form id="two-factor" onSubmit={submit} className="grid gap-3 text-sm">
        {setup ? (
          <>
            <p>No Google Authenticator, Microsoft Authenticator ou outro aplicativo do tipo, leia o QR code. Depois digite os 6 números que aparecem.</p>
            <img src={setup.qr} alt="QR code para o aplicativo autenticador" className="mx-auto size-48 [image-rendering:pixelated]" />
            <p className="text-ink-2">Está no próprio celular? <a href={setup.uri} className="text-action hover:underline">Abrir no aplicativo</a> ou digite a chave: <span className="font-mono wrap-anywhere text-ink">{setup.secret}</span></p>
            <Field key="code" {...codeField} inputMode="numeric" value={code} onChange={(e) => setCode(e.target.value)} />
          </>
        ) : (
          <>
            <p>Confirme a sua senha para começar. Tenha o celular em mãos.</p>
            <Field key="password" label="Sua senha" type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
          </>
        )}
      </form>
    </Dialog>
  )
}

function Disable({ onClose }) {
  const { run, busy } = useAction()
  const [form, setForm] = useState({ password: '', code: '' })
  const submit = async (e) => {
    e.preventDefault()
    if (await run(() => api.disableTwoFactor(form), { refresh: ['settings'], success: 'Verificação em duas etapas desligada.' })) onClose()
  }
  return (
    <Dialog title="Desligar a verificação em duas etapas?" onClose={onClose} footer={<><Button onClick={onClose}>Cancelar</Button><Button type="submit" form="two-factor" look="danger" busy={busy}>Desligar</Button></>}>
      <form id="two-factor" onSubmit={submit} className="grid gap-3 text-sm">
        <p>Quem descobrir a sua senha consegue entrar. Um código de recuperação também serve abaixo.</p>
        <Field label="Sua senha" type="password" autoComplete="current-password" value={form.password} onChange={(e) => setForm({ ...form, password: e.target.value })} />
        <Field {...codeField} value={form.code} onChange={(e) => setForm({ ...form, code: e.target.value })} />
      </form>
    </Dialog>
  )
}

export function TwoFactor({ enabled, codesLeft }) {
  const [dialog, setDialog] = useState(null)
  const close = () => setDialog(null)
  return (
    <Section title="Verificação em duas etapas" action={enabled ? <Button size="sm" onClick={() => setDialog('disable')}>Desligar</Button> : <Button size="sm" look="primary" onClick={() => setDialog('enable')}>Ligar</Button>}>
      <p className="text-sm text-ink-2">
        {enabled
          ? `Ligada. Além da senha, o Mimic pede o código do seu celular. Códigos de recuperação restantes: ${codesLeft}.${codesLeft < 3 ? ' Para receber novos, desligue e ligue de novo.' : ''}`
          : 'Desligada. Ligue para o Mimic pedir também um código do seu celular: só a senha deixa de bastar para entrar.'}
      </p>
      {dialog === 'enable' && <Enable onClose={close} />}
      {dialog === 'disable' && <Disable onClose={close} />}
    </Section>
  )
}
