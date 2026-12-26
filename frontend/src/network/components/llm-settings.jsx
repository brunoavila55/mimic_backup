import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '../lib/api'
import { Button, Field, Input, QueryState, Section, Segmented, SkeletonRows, useAction } from './ui'

const PROVIDERS = [{ value: '', label: 'Desligada' }, { value: 'selfhost', label: 'Servidor próprio' }, { value: 'cloudflare', label: 'Cloudflare' }]
const CLOUDFLARE_MODEL = '@cf/google/gemma-4-26b-a4b-it'

function Form({ saved }) {
  const { run, busy } = useAction()
  const [form, setForm] = useState({ provider: saved.provider, base_url: saved.base_url, account_id: saved.account_id, model: saved.model, key: '' })
  const [tested, setTested] = useState(false)
  const set = (name) => (e) => { setTested(false); setForm({ ...form, [name]: e.target.value }) }
  const choose = (provider) => {
    setTested(false)
    setForm({ ...form, provider, key: '', model: provider === saved.provider ? saved.model : provider === 'cloudflare' ? CLOUDFLARE_MODEL : '' })
  }
  const cloud = form.provider === 'cloudflare'
  const keeps = saved.has_key && form.provider === saved.provider && (cloud ? form.account_id === saved.account_id : form.base_url === saved.base_url)
  const submit = async (e) => {
    e.preventDefault()
    setTested(false)
    const ok = await run(async () => {
      await api('/llm', { method: 'PUT', body: form })
      if (form.provider) await api('/llm/test', { method: 'POST' })
      return true
    }, { refresh: ['llm', 'ipam', 'chat-settings'], success: form.provider ? undefined : 'LLM desligada.' })
    if (ok) { setForm((f) => ({ ...f, key: '' })); setTested(Boolean(form.provider)) }
  }
  return (
    <form onSubmit={submit} className="grid max-w-xl gap-4">
      <p className="text-sm text-ink-2">Responde no Chat com IA, dá nome às sub-redes, sugere ligações pelos comentários das portas e entende pedidos de backup. Sem ela, o Mimic continua calculando os IPs livres.</p>
      <Segmented label="Onde a LLM roda" value={form.provider} onChange={choose} options={PROVIDERS} className="max-w-full justify-self-start" />
      {form.provider === 'selfhost' && (
        <Field label="Endereço" hint="Ollama, LM Studio, vLLM ou outro compatível com a API da OpenAI. O Mimic roda em um container: use o IP do servidor, não localhost.">
          {(p) => <Input {...p} type="url" required placeholder="http://192.0.2.10:11434/v1" value={form.base_url} onChange={set('base_url')} />}
        </Field>
      )}
      {cloud && (
        <Field label="ID da conta" hint="No painel da Cloudflare, em Workers AI.">
          {(p) => <Input {...p} required spellCheck={false} autoComplete="off" value={form.account_id} onChange={set('account_id')} />}
        </Field>
      )}
      {form.provider && (
        <>
          <Field label="Modelo" hint={cloud ? 'O nome como aparece no catálogo do Workers AI. O chat precisa de um que use ferramentas (function calling).' : 'O nome como aparece no servidor. O chat precisa de um que use ferramentas (tools) e de pelo menos 16 mil tokens de contexto. O Ollama usa menos que isso por padrão.'}>
            {(p) => <Input {...p} required spellCheck={false} autoComplete="off" value={form.model} onChange={set('model')} />}
          </Field>
          <Field label="Chave" optional={!cloud} hint={keeps ? 'Já existe uma chave guardada. Deixe vazio para manter.' : cloud ? 'Um token da Cloudflare com acesso ao Workers AI. Fica criptografado e não aparece de novo.' : 'Só se o servidor pedir. Fica criptografada e não aparece de novo.'}>
            {(p) => <Input {...p} type="password" autoComplete="new-password" required={cloud && !keeps} value={form.key} onChange={set('key')} />}
          </Field>
          <p className="text-sm text-ink-2">{cloud ? 'Vão para a Cloudflare' : 'Vão para o seu servidor'}: nomes dos equipamentos e das portas, comentários e IPs, só de arquivos já liberados, e o texto das perguntas e dos pedidos de backup. A configuração e as senhas nunca vão.</p>
        </>
      )}
      <div className="flex flex-wrap items-center gap-3">
        <Button type="submit" look="primary" busy={busy}>{form.provider ? 'Salvar e testar' : 'Salvar'}</Button>
        {tested && <span role="status" className="text-sm text-ok">Salva. A LLM respondeu.</span>}
      </div>
    </form>
  )
}

export function LLMSettings() {
  const q = useQuery({ queryKey: ['llm'], queryFn: () => api('/llm') })
  return (
    <Section title="LLM">
      <QueryState query={q} skeleton={<SkeletonRows rows={3} />}>{(d) => <Form saved={d} />}</QueryState>
    </Section>
  )
}
