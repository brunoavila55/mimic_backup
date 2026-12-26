import { Search, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link } from 'react-router'
import { fold } from '../lib/format'
import { parseRange } from '../lib/ip-space'
import { Button, CopyButton, cx, IconButton, Input, Section } from './ui'
import { isCut, isSinglePrefix, KIND_TEXT, openNetwork, pluralBig, STATE_META, stripSingleMask } from './ip-meta'

const rowBase = 'flex flex-wrap items-center gap-x-4 gap-y-1.5 border-b border-line px-4 py-2.5 text-sm last:border-0'

function Sources({ items }) {
  const [all, setAll] = useState(false)
  const shown = all ? items : items.slice(0, 3)
  return (
    <ul className="basis-full space-y-0.5 text-xs text-ink-2">
      {shown.map((s, i) => (
        <li key={`${s.device_id}-${s.backup_id}-${s.line}-${i}`} className="wrap-anywhere">
          <Link to={`/network/equipamentos/${s.device_id}?aba=configuracao&backup=${s.backup_id}&linha=${s.line}`} className="text-action hover:underline">
            {s.device}, linha {s.line}
          </Link>
          {s.port && (
            <>
              {' '}
              · <span className="font-mono">{s.port}</span>
            </>
          )}
          {s.address && (
            <>
              {' '}
              · <span className="font-mono">{s.address}</span>
            </>
          )}
          {s.comment && <> · {s.comment}</>}
        </li>
      ))}
      {items.length > 3 && (
        <li>
          <button type="button" className="text-action hover:underline" onClick={() => setAll(!all)}>
            {all ? 'Mostrar menos' : `Mais ${items.length - 3}`}
          </button>
        </li>
      )}
    </ul>
  )
}

function EntryRow({ e, canWrite, onName, onRelease }) {
  const single = isSinglePrefix(e.prefix)
  const badgeStyle = STATE_META[e.kind]?.badge ?? 'border-line bg-surface-3 text-ink-2'
  return (
    <li className={rowBase}>
      <span className="min-w-0 flex-1 basis-48">
        {e.prefix && !single ? (
          <Link to={openNetwork(e.prefix)} className="font-mono font-medium wrap-anywhere text-action hover:underline">
            {e.block}
          </Link>
        ) : (
          <span className="font-mono font-medium wrap-anywhere">{single ? stripSingleMask(e.prefix) : e.block}</span>
        )}
        {e.name && (
          <span className="block text-ink-2">
            {e.name}
            {e.by_llm && <span className="text-xs text-ink-3"> (sugestão da LLM)</span>}
          </span>
        )}
      </span>
      <span className={cx('rounded-full border px-2 py-0.5 text-xs font-medium', badgeStyle)}>{KIND_TEXT[e.kind] ?? e.kind}</span>
      {canWrite && e.prefix && !e.id && !['rede', 'especial'].includes(e.kind) && (
        <Button size="sm" look="quiet" onClick={() => onName(e)}>
          {e.name ? 'Renomear' : 'Dar nome'}
        </Button>
      )}
      {canWrite && e.id && (
        <Button size="sm" look="quiet" onClick={() => onRelease(e)}>
          Soltar
        </Button>
      )}
      {e.sources.length > 0 && <Sources items={e.sources} />}
    </li>
  )
}

function FreeRow({ run, canWrite, onReserve }) {
  const single = isSinglePrefix(run.prefix)
  return (
    <li className={cx(rowBase, 'border-l-2 border-l-(color:--ip-free-line) bg-(color:--ip-free-bg)/35')}>
      <span className="min-w-0 flex-1 basis-48">
        {single ? (
          <span className="font-mono font-medium wrap-anywhere text-ok">{stripSingleMask(run.prefix)}</span>
        ) : (
          <Link to={openNetwork(run.prefix)} className="font-mono font-medium wrap-anywhere text-ok hover:underline">
            {run.prefix}
          </Link>
        )}
        <span className="ml-2 text-xs text-ink-2 tnum">
          {run.count > 999_999_999_999n ? 'bloco livre' : pluralBig(run.count, 'IP livre', 'IPs livres')}
        </span>
      </span>
      <span className={cx('rounded-full border px-2 py-0.5 text-xs font-medium', STATE_META.livre.badge)}>Livre</span>
      <div className="flex items-center gap-1">
        <CopyButton text={single ? stripSingleMask(run.prefix) : run.prefix} look="quiet" />
        {canWrite && (
          <Button size="sm" look="quiet" onClick={() => onReserve(run.prefix)}>
            Reservar
          </Button>
        )}
      </div>
    </li>
  )
}

function matchesEntry(e, q) {
  if (fold(e.block).includes(q)) return true
  if (e.prefix && fold(e.prefix).includes(q)) return true
  if (e.name && fold(e.name).includes(q)) return true
  if (fold(KIND_TEXT[e.kind] ?? e.kind).includes(q)) return true
  return (e.sources ?? []).some(
    (s) =>
      fold(s.device).includes(q) ||
      fold(s.port).includes(q) ||
      fold(s.address).includes(q) ||
      fold(s.comment).includes(q),
  )
}

export function IpList({ view, runs, canWrite, onName, onRelease, onReserve }) {
  const [query, setQuery] = useState('')

  const items = useMemo(() => {
    const out = []
    for (let i = 0; i < (view.entries?.length ?? 0); i++) {
      const entry = view.entries[i]
      const r = parseRange(entry.prefix || entry.block)
      out.push({
        type: 'entry',
        key: `e-${entry.kind}-${entry.block}-${entry.id ?? i}`,
        from: r?.from ?? 0n,
        to: r?.to ?? 0n,
        entry,
      })
    }
    for (const run of runs) {
      const r = parseRange(run.prefix)
      out.push({
        type: 'free',
        key: `f-${run.prefix}`,
        from: r?.from ?? 0n,
        to: r?.to ?? 0n,
        run,
      })
    }
    out.sort((a, b) => {
      if (a.from !== b.from) return a.from < b.from ? -1 : 1
      if (a.to !== b.to) return a.to > b.to ? -1 : 1
      if (a.type !== b.type) return a.type === 'entry' ? -1 : 1
      return 0
    })
    return out
  }, [view.entries, runs])

  const needle = fold(query.trim())
  const filtered = useMemo(() => {
    if (!needle) return items
    return items.filter((item) => {
      if (item.type === 'free') {
        return fold(item.run.prefix).includes(needle) || (needle.length >= 3 && 'livres'.startsWith(needle))
      }
      return matchesEntry(item.entry, needle)
    })
  }, [items, needle])

  return (
    <Section
      title="Endereços e trechos livres"
      action={
        <span className="text-xs text-ink-2 tnum">
          {needle ? `${filtered.length} de ${items.length}` : `${items.length} ${items.length === 1 ? 'trecho' : 'trechos'}`}
        </span>
      }
      flush
    >
      <div className="border-b border-line px-4 py-2.5">
        <div className="relative max-w-md">
          <Search size={15} className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-ink-3" aria-hidden />
          <Input
            type="search"
            aria-label="Filtrar endereços e trechos livres"
            placeholder="Filtrar por IP, equipamento, porta, nome ou livre"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            className="pr-8 pl-8.5"
          />
          {query && (
            <IconButton
              icon={X}
              size={15}
              label="Limpar filtro"
              className="absolute top-1/2 right-1 size-7 -translate-y-1/2"
              onClick={() => setQuery('')}
            />
          )}
        </div>
      </div>

      {filtered.length === 0 ? (
        <p className="px-4 py-4 text-sm text-ink-2">
          {needle ? 'Nenhum endereço ou trecho combina com o filtro.' : 'Nada desta rede aparece nos backups e não há trechos livres listados.'}
        </p>
      ) : (
        <ul>
          {filtered.map((item) =>
            item.type === 'free' ? (
              <FreeRow key={item.key} run={item.run} canWrite={canWrite} onReserve={onReserve} />
            ) : (
              <EntryRow key={item.key} e={item.entry} canWrite={canWrite} onName={onName} onRelease={onRelease} />
            ),
          )}
        </ul>
      )}

      {isCut(view) && (
        <p className="border-t border-line bg-warn-bg/40 px-4 py-3 text-sm text-warn">
          A lista é longa demais e foi cortada. Abra uma parte menor da rede para ver todos os itens.
        </p>
      )}
    </Section>
  )
}
