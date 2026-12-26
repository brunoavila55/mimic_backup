import { useQuery } from '@tanstack/react-query'
import { LoaderCircle, MessageSquareText, Send, Square } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import { BackupCard } from '../components/backup-card'
import { RichText } from '../components/rich-text'
import { Button, buttonClass, cx, EmptyState, inputClass, Notice, PageHeader, QueryState } from '../components/ui'
import { api } from '../lib/api'
import { useChat } from '../lib/chat'
import { useTitle } from '../lib/hooks'
import { useSession } from '../lib/session'

const EXAMPLES = ['Quero o backup do ', 'Me manda dois IPs para o PTP do ', 'Como eu configuro o ']

function Exchange({ item, onRetry }) {
  return (
    <li className="space-y-3">
      <p className="ml-auto w-fit max-w-[85%] rounded-panel bg-selected px-3.5 py-2.5 whitespace-pre-wrap wrap-anywhere">{item.question}</p>
      {item.text.trim() && <RichText text={item.text} />}
      {item.backups.map((b) => <BackupCard key={b.device_id} backup={b} />)}
      {item.state === 'busy' && (item.step || !item.text) && <p className="flex items-center gap-2 text-sm text-ink-2"><LoaderCircle size={16} className="animate-spin" aria-hidden />{item.step || 'Pensando'}</p>}
      {item.state === 'stopped' && <p className="text-sm text-ink-3">Você parou esta resposta.</p>}
      {item.state === 'error' && <Notice tone="danger" action={onRetry && <Button size="sm" onClick={onRetry}>Perguntar de novo</Button>}>{item.error}</Notice>}
    </li>
  )
}

function Conversation() {
  const { items, busy, ask, stop, clear } = useChat()
  const [text, setText] = useState('')
  const box = useRef(null)
  const scroller = useRef(null)
  const follow = useRef(true)
  const last = items.at(-1)
  useEffect(() => {
    // Follows the answer, unless the person scrolled up to read.
    if (follow.current && scroller.current) scroller.current.scrollTop = scroller.current.scrollHeight
  }, [items])
  const send = (question) => {
    if (busy || !question.trim()) return
    follow.current = true
    ask(question.trim())
    setText('')
  }
  const pick = (example) => {
    setText(example)
    box.current.focus()
  }
  return (
    <div className="flex h-full flex-col">
      <PageHeader title="Chat com IA">{items.length > 0 && <Button size="sm" onClick={clear}>Nova conversa</Button>}</PageHeader>
      <div
        ref={scroller}
        className="min-h-0 flex-1 overflow-y-auto px-4 lg:px-6"
        onScroll={(e) => { follow.current = e.target.scrollHeight - e.target.scrollTop - e.target.clientHeight < 80 }}
      >
        {items.length === 0 ? (
          <EmptyState icon={MessageSquareText} title="Pergunte sobre a sua rede" action={EXAMPLES.map((e) => <Button key={e} size="sm" onClick={() => pick(e)}>{e.trim()}…</Button>)}>
            A IA vê nomes, portas, comentários e IPs dos backups liberados, não a configuração. Ela não acessa os equipamentos.
          </EmptyState>
        ) : (
          <ol className="max-w-3xl space-y-7 pt-1 pb-6">
            {items.map((i) => <Exchange key={i.id} item={i} onRetry={i === last ? () => send(i.question) : undefined} />)}
          </ol>
        )}
      </div>
      <p role="status" className="sr-only">{busy ? last.step || 'A IA está respondendo' : last?.state === 'done' ? 'Resposta pronta' : ''}</p>
      <form className="border-t border-line px-4 py-3 lg:px-6" onSubmit={(e) => { e.preventDefault(); send(text) }}>
        <div className="flex max-w-3xl items-end gap-2">
          <textarea
            ref={box}
            aria-label="Sua pergunta"
            placeholder="Escreva a sua pergunta"
            value={text}
            maxLength={20000}
            rows={Math.min(8, Math.max(2, text.split('\n').length))}
            autoComplete="off"
            data-gramm="false"
            className={cx(inputClass, 'h-auto! min-w-0 flex-1 resize-none py-2')}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key !== 'Enter' || e.shiftKey || e.nativeEvent.isComposing) return
              e.preventDefault()
              send(text)
            }}
          />
          {busy ? <Button icon={Square} onClick={stop}>Parar</Button> : <Button type="submit" look="primary" icon={Send} disabled={!text.trim()}>Enviar</Button>}
        </div>
        <p className="mt-1.5 max-w-3xl text-xs text-ink-3">Não escreva senhas. Revise os comandos e confirme se um IP está livre antes de usar.</p>
      </form>
    </div>
  )
}

export default function ChatPage() {
  useTitle('Chat com IA')
  const { user } = useSession()
  const q = useQuery({ queryKey: ['chat-settings'], queryFn: () => api('/chat/settings') })
  return (
    <QueryState query={q}>
      {(d) => d.configured ? <Conversation /> : (
        <EmptyState icon={MessageSquareText} title="O chat ainda não foi ligado" action={user.permissions?.includes('manage_system') && <Link to="/settings/llm" className={buttonClass('primary')}>Configurar a LLM</Link>}>
          {user.permissions?.includes('manage_system') ? 'O chat usa a LLM do Mimic, em um servidor próprio ou na Cloudflare. Falta configurar.' : 'Peça a um administrador para configurar a LLM.'}
        </EmptyState>
      )}
    </QueryState>
  )
}
