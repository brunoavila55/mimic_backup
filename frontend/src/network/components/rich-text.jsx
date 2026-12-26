import { Link } from 'react-router'
import { CommandBlock } from './ui'

const INLINE = /`([^`\n]+)`|\*\*(.+?)\*\*|\[([^\]\n]+)\]\(([^)\s]+)\)/g

/** Bold, code and links. Only addresses of the network screens become links, the rest stays as text. */
function inline(text) {
  const out = []
  let at = 0
  for (const m of text.matchAll(INLINE)) {
    if (m.index > at) out.push(text.slice(at, m.index))
    const [all, code, bold, label, href] = m
    if (code) out.push(<code key={m.index} className="rounded-[3px] bg-surface-3 px-1 font-mono text-sm wrap-anywhere">{code}</code>)
    else if (bold) out.push(<strong key={m.index} className="font-semibold">{inline(bold)}</strong>)
    else if (/^\/network\/[\w/?=&.-]*$/.test(href)) out.push(<Link key={m.index} to={href} className="text-action underline underline-offset-4">{label}</Link>)
    else out.push(all)
    at = m.index + all.length
  }
  if (at < text.length) out.push(text.slice(at))
  return out
}

/** Splits the small part of Markdown the chat is asked to use. An unfinished code block is still a block. */
export function parseBlocks(text) {
  const blocks = []
  let code = null
  for (const line of text.split('\n')) {
    const fence = line.match(/^\s*```(.*)$/)
    if (code) {
      if (fence) code = null
      else code.lines.push(line)
      continue
    }
    if (fence) {
      code = { type: 'code', lines: [] }
      blocks.push(code)
      continue
    }
    const last = blocks.at(-1)
    const heading = line.match(/^#{1,6}\s+(.*)$/)
    const item = line.match(/^\s*(?:([-*•])|(\d+)[.)])\s+(.*)$/)
    if (!line.trim()) blocks.push({ type: 'gap' })
    else if (heading) blocks.push({ type: 'heading', text: heading[1] })
    else if (item) {
      const type = item[1] ? 'bullets' : 'numbers'
      // A blank line between items does not start another list.
      const list = last?.type === 'gap' && blocks.at(-2)?.type === type ? blocks.at(-2) : last
      if (list?.type === type) list.items.push(item[3])
      else blocks.push({ type, start: Number(item[2]) || 1, items: [item[3]] })
    } else if (last?.type === 'text') last.lines.push(line)
    else if ((last?.type === 'bullets' || last?.type === 'numbers') && /^\s/.test(line)) last.items.push(`${last.items.pop()} ${line.trim()}`)
    else blocks.push({ type: 'text', lines: [line] })
  }
  return blocks.filter((b) => b.type !== 'gap')
}

/** Text written by the AI. It is never handled as HTML. */
export function RichText({ text }) {
  return (
    <div className="space-y-3 wrap-anywhere">
      {parseBlocks(text).map((b, i) => {
        if (b.type === 'code') return <CommandBlock key={i} label="Revise antes de usar" text={b.lines.join('\n')} />
        if (b.type === 'heading') return <h3 key={i} className="pt-1 text-base font-semibold">{inline(b.text)}</h3>
        if (b.type === 'bullets') return <ul key={i} className="list-disc space-y-1 pl-5">{b.items.map((t, n) => <li key={n}>{inline(t)}</li>)}</ul>
        if (b.type === 'numbers') return <ol key={i} start={b.start} className="list-decimal space-y-1 pl-5">{b.items.map((t, n) => <li key={n}>{inline(t)}</li>)}</ol>
        return <p key={i} className="whitespace-pre-line">{inline(b.lines.join('\n'))}</p>
      })}
    </div>
  )
}
