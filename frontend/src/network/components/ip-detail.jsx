import { ArrowUpRight, Layers, Server, X } from 'lucide-react'
import { useMemo } from 'react'
import { Link } from 'react-router'
import { freeBlockAt } from '../lib/ip-space'
import { Button, buttonClass, CopyButton, cx, IconButton } from './ui'
import { isSinglePrefix, KIND_TEXT, openNetwork, STATE_META, stripSingleMask } from './ip-meta'

function SourceRow({ s, highlight }) {
  return (
    <li className={cx('rounded-control border px-2.5 py-2 text-xs', highlight ? 'border-(color:--ip-used-line) bg-surface-2' : 'border-line bg-surface')}>
      <div className="flex flex-wrap items-center justify-between gap-x-2 gap-y-0.5">
        <Link
          to={`/network/equipamentos/${s.device_id}?aba=configuracao&backup=${s.backup_id}&linha=${s.line}`}
          className="font-medium wrap-anywhere text-action hover:underline"
        >
          {s.device}
        </Link>
        <Link
          to={`/network/equipamentos/${s.device_id}?aba=configuracao&backup=${s.backup_id}&linha=${s.line}`}
          className="text-ink-2 hover:text-ink hover:underline"
        >
          linha {s.line}
        </Link>
      </div>
      {(s.port || s.address) && (
        <p className="mt-1 font-mono text-ink-2 wrap-anywhere">
          {s.port}
          {s.port && s.address && ' · '}
          {s.address}
        </p>
      )}
      {s.comment && <p className="mt-1 text-ink-2 wrap-anywhere">{s.comment}</p>}
    </li>
  )
}

export function IpDetail({ cell, view, canWrite, onClose, onReserve, onName, onRelease }) {
  const ip = cell ? stripSingleMask(cell.prefix) : ''
  const blockSuggestion = useMemo(() => {
    if (!cell || cell.state !== 'livre' || !view) return null
    const block = freeBlockAt(view, ip, view.size)
    return block && block !== cell.prefix ? block : null
  }, [cell, ip, view])

  if (!cell) {
    return (
      <aside aria-label="Detalhe do endereço" className="rounded-panel border border-line bg-surface p-4 max-lg:hidden">
        <p className="text-sm font-medium text-ink">Selecione um IP na grade</p>
        <p className="mt-1 text-xs text-ink-2">
          Clique num quadrado ou use as setas do teclado para ver quem usa o endereço, abrir uma sub-rede ou reservar.
        </p>
      </aside>
    )
  }

  const meta = STATE_META[cell.state] ?? STATE_META.desconhecido
  const entry = cell.entry
  const canName = Boolean(canWrite && entry && entry.prefix && !entry.id && !['rede', 'especial'].includes(entry.kind))
  const canRelease = Boolean(canWrite && entry?.id)
  const entryHasSubView = Boolean(entry?.prefix && !isSinglePrefix(entry.prefix) && entry.prefix !== view.prefix)
  const otherSources = (entry?.sources ?? []).filter(
    (s) => !cell.host || s.device_id !== cell.host.device_id || s.line !== cell.host.line || s.address !== cell.host.address,
  )
  const maxBits = view.ipv4 ? 32 : 128

  return (
    // Below lg it stays at the bottom of the screen, so the person does not lose their place in the grid.
    <aside
      aria-label={`Detalhe de ${ip}`}
      className="anim-fade rounded-panel border border-line bg-surface max-lg:fixed max-lg:inset-x-0 max-lg:bottom-0 max-lg:z-30 max-lg:max-h-[55dvh] max-lg:overflow-y-auto max-lg:rounded-b-none max-lg:border-line-strong max-lg:shadow-pop"
    >
      <div className="flex items-start justify-between gap-2 border-b border-line px-4 py-3">
        <div className="min-w-0">
          <p className="font-mono text-base font-semibold wrap-anywhere text-ink">{ip}</p>
          <span className={cx('mt-1 inline-flex items-center rounded-full border px-2 py-0.5 text-xs font-medium', meta.badge)}>
            {meta.label}
          </span>
        </div>
        <IconButton icon={X} size={16} label="Fechar detalhe" className="size-8" onClick={onClose} />
      </div>

      <div className="space-y-4 p-4 text-sm">
        {cell.state === 'livre' && (
          <>
            <p className="text-ink-2">
              Não aparece em nenhum backup. Confira no equipamento ou na rede antes de configurar.
            </p>
            <div className="flex flex-wrap gap-2">
              <CopyButton text={ip} label="Copiar IP" />
              {canWrite && (
                <Button size="sm" look="primary" onClick={() => onReserve(cell.prefix)}>
                  Reservar este IP
                </Button>
              )}
            </div>

            {view.size < maxBits && (
              <div className="rounded-control border border-line bg-surface-2 p-3">
                {blockSuggestion ? (
                  <>
                    <p className="text-xs font-medium text-ink-2">Bloco /{view.size} livre contendo este IP</p>
                    <p className="mt-1 font-mono text-sm font-semibold text-ok wrap-anywhere">{blockSuggestion}</p>
                    <div className="mt-2.5 flex flex-wrap gap-2">
                      <CopyButton text={blockSuggestion} label="Copiar bloco" />
                      {canWrite && (
                        <Button size="sm" onClick={() => onReserve(blockSuggestion)}>
                          Reservar /{view.size}
                        </Button>
                      )}
                    </div>
                  </>
                ) : (
                  <p className="text-xs text-ink-2">
                    Não há um bloco /{view.size} alinhado e totalmente livre contendo este endereço.
                  </p>
                )}
              </div>
            )}
          </>
        )}

        {cell.state === 'subrede' && entry && (
          <>
            <div className="rounded-control border border-dashed border-(color:--ip-subnet-line) bg-(color:--ip-subnet-bg) p-3">
              <div className="flex items-center gap-1.5 text-xs font-medium text-(color:--ip-subnet)">
                <Layers size={14} aria-hidden />
                <span>Dentro de uma sub-rede em uso</span>
              </div>
              <p className="mt-1 font-mono text-sm font-semibold text-ink wrap-anywhere">{entry.prefix || entry.block}</p>
              {entry.name && (
                <p className="mt-0.5 text-xs text-ink-2">
                  {entry.name}
                  {entry.by_llm && <span className="text-ink-3"> (sugestão da LLM)</span>}
                </p>
              )}
              <p className="mt-1.5 text-xs text-ink-2">
                Abra a sub-rede para ver quais endereços estão livres dentro dela.
              </p>
              {entry.prefix && (
                <div className="mt-2.5">
                  <Link to={openNetwork(entry.prefix)} className={buttonClass('primary', 'sm')}>
                    Abrir sub-rede
                    <ArrowUpRight size={15} aria-hidden />
                  </Link>
                </div>
              )}
            </div>

            <div className="flex flex-wrap gap-2">
              <CopyButton text={ip} label="Copiar IP" />
              {canName && (
                <Button size="sm" onClick={() => onName(entry)}>
                  {entry.name ? 'Renomear' : 'Dar nome'}
                </Button>
              )}
            </div>

            {entry.sources.length > 0 && (
              <div>
                <p className="mb-1.5 text-xs font-medium text-ink-2">Onde aparece nos backups</p>
                <ul className="space-y-1.5">
                  {entry.sources.slice(0, 8).map((s, i) => (
                    <SourceRow key={`${s.device_id}-${s.backup_id}-${s.line}-${i}`} s={s} />
                  ))}
                </ul>
                {entry.sources.length > 8 && (
                  <p className="mt-1.5 text-xs text-ink-3">Mais {entry.sources.length - 8} ocorrências na lista abaixo.</p>
                )}
              </div>
            )}
          </>
        )}

        {cell.state !== 'livre' && cell.state !== 'subrede' && (
          <>
            {entry && (
              <div className="space-y-1">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="font-mono text-xs text-ink-2 wrap-anywhere">{entry.block}</span>
                  <span className="text-xs text-ink-3">{KIND_TEXT[entry.kind]}</span>
                </div>
                {entry.name && (
                  <p className="font-medium text-ink wrap-anywhere">
                    {entry.name}
                    {entry.by_llm && <span className="text-xs font-normal text-ink-3"> (sugestão da LLM)</span>}
                  </p>
                )}
              </div>
            )}

            {cell.host && (
              <div>
                <p className="mb-1.5 flex items-center gap-1.5 text-xs font-medium text-ink-2">
                  <Server size={13} aria-hidden />
                  Equipamento configurado
                </p>
                <ul className="space-y-1.5">
                  <SourceRow s={cell.host} highlight />
                </ul>
              </div>
            )}

            {otherSources.length > 0 && (
              <div>
                <p className="mb-1.5 text-xs font-medium text-ink-2">
                  {cell.host ? 'Outras referências nos backups' : 'Onde aparece nos backups'}
                </p>
                <ul className="space-y-1.5">
                  {otherSources.slice(0, 6).map((s, i) => (
                    <SourceRow key={`${s.device_id}-${s.backup_id}-${s.line}-${i}`} s={s} />
                  ))}
                </ul>
                {otherSources.length > 6 && (
                  <p className="mt-1.5 text-xs text-ink-3">Mais {otherSources.length - 6} ocorrências na lista abaixo.</p>
                )}
              </div>
            )}

            {!entry && !cell.host && (
              <p className="text-xs text-ink-2">
                Este endereço não veio na lista de livres e não tem detalhe carregado. Se a lista foi cortada, abra uma parte menor da rede.
              </p>
            )}

            <div className="flex flex-wrap gap-2 pt-1">
              <CopyButton text={ip} label="Copiar IP" />
              {entryHasSubView && (
                <Link to={openNetwork(entry.prefix)} className={buttonClass('secondary', 'sm')}>
                  Abrir {entry.prefix}
                  <ArrowUpRight size={15} aria-hidden />
                </Link>
              )}
              {canName && (
                <Button size="sm" onClick={() => onName(entry)}>
                  {entry.name ? 'Renomear' : 'Dar nome'}
                </Button>
              )}
              {canRelease && (
                <Button size="sm" look="danger" onClick={() => onRelease(entry)}>
                  Soltar
                </Button>
              )}
            </div>
          </>
        )}
      </div>
    </aside>
  )
}
