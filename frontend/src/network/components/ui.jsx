import { useQueryClient } from '@tanstack/react-query'
import {
  Check,
  ChevronLeft,
  CircleAlert,
  CircleCheck,
  CircleDashed,
  CircleDot,
  CirclePause,
  CircleSlash,
  Clock,
  Copy,
  Hand,
  Info,
  LoaderCircle,
  OctagonAlert,
  ShieldCheck,
  TriangleAlert,
  X,
} from 'lucide-react'
import { createContext, useCallback, useContext, useEffect, useId, useRef, useState } from 'react'
import { Link } from 'react-router'
import { copyText } from '../lib/clipboard'
import { fmtNumber } from '../lib/format'
import { collectionLabel, confidenceLabel, readingLabel, severityLabel, statusLabel } from '../lib/labels'

export const cx = (...c) => c.filter(Boolean).join(' ')

/* ---------- buttons ---------- */

const buttonLook = {
  primary: 'bg-action text-on-action hover:bg-action-hover border-transparent',
  secondary: 'bg-transparent text-ink border-line-strong hover:bg-surface-3',
  quiet: 'bg-transparent text-action border-transparent hover:bg-surface-3',
  danger: 'bg-surface text-danger border-danger hover:bg-danger-bg',
}

export const buttonClass = (look = 'secondary', size = 'md') =>
  cx(
    'inline-flex shrink-0 items-center justify-center gap-2 rounded-control border font-medium whitespace-nowrap transition-colors duration-100 disabled:cursor-not-allowed disabled:opacity-55',
    size === 'sm' ? 'h-9 px-3 text-sm' : 'h-11 px-4 text-sm',
    buttonLook[look],
  )

export function Button({ look, size, icon: Icon, busy, children, className, type = 'button', disabled, ...rest }) {
  return (
    <button type={type} disabled={disabled || busy} className={cx(buttonClass(look, size), className)} {...rest}>
      {busy ? <LoaderCircle size={16} className="animate-spin" aria-hidden /> : Icon && <Icon size={16} aria-hidden />}
      {children}
    </button>
  )
}

export function IconButton({ icon: Icon, label, className, size = 18, ...rest }) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      className={cx(
        'inline-grid size-10 shrink-0 place-items-center rounded-control text-ink-2 transition-colors duration-100 hover:bg-surface-3 hover:text-ink disabled:opacity-40',
        className,
      )}
      {...rest}
    >
      <Icon size={size} aria-hidden />
    </button>
  )
}

/* ---------- fields ---------- */

export const inputClass =
  'h-11 w-full rounded-control border border-line-strong bg-canvas px-3 text-sm text-ink placeholder:text-ink-3 focus:outline-2 focus:outline-offset-0 focus:outline-focus max-md:text-[1rem]'

export function Field({ label, hint, error, optional, children, className }) {
  const id = useId()
  return (
    <div className={className}>
      <label htmlFor={id} className="mb-1 block text-sm font-medium">
        {label}
        {optional && <span className="font-normal text-ink-3"> (opcional)</span>}
      </label>
      {children({ id, 'aria-describedby': hint || error ? id + '-d' : undefined, 'aria-invalid': error ? true : undefined })}
      {(error || hint) && (
        <p id={id + '-d'} className={cx('mt-1 text-xs', error ? 'text-danger' : 'text-ink-3')}>
          {error || hint}
        </p>
      )}
    </div>
  )
}

export function Input({ className, ...rest }) {
  return <input className={cx(inputClass, className)} {...rest} />
}

export function Select({ className, children, ...rest }) {
  return (
    <select className={cx(inputClass, 'truncate pr-1 max-md:px-2 max-md:text-sm', className)} {...rest}>
      {children}
    </select>
  )
}

export function Segmented({ label, value, onChange, options, className }) {
  return (
    <div role="group" aria-label={label} className={cx('inline-flex rounded-control border border-line-strong bg-surface p-0.5', className)}>
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          aria-pressed={value === o.value}
          onClick={() => onChange(o.value)}
          className={cx(
            'inline-flex h-9.5 items-center gap-1.5 rounded-[4px] px-3 text-sm font-medium',
            value === o.value ? 'bg-selected text-ink' : 'text-ink-2 hover:text-ink',
          )}
        >
          {o.icon && <o.icon size={15} aria-hidden />}
          {o.label}
        </button>
      ))}
    </div>
  )
}

/* ---------- badges ---------- */

const sevIcon = { critica: OctagonAlert, alta: TriangleAlert, media: CircleAlert, baixa: CircleDot, info: Info }
const sevText = { critica: 'text-critica', alta: 'text-alta', media: 'text-media', baixa: 'text-baixa', info: 'text-info' }
const sevBg = {
  critica: 'bg-critica-bg',
  alta: 'bg-alta-bg',
  media: 'bg-media-bg',
  baixa: 'bg-baixa-bg',
  info: 'bg-info-bg',
}

export function SeverityIcon({ severity, size = 18, className }) {
  const Icon = sevIcon[severity] ?? Info
  return <Icon size={size} role="img" aria-label={severityLabel[severity]} className={cx('shrink-0', sevText[severity], className)} />
}

export function SeverityBadge({ severity, className }) {
  const Icon = sevIcon[severity] ?? Info
  return (
    <span
      className={cx(
        'inline-flex h-6 shrink-0 items-center gap-1 rounded-full px-2 text-xs font-semibold',
        sevText[severity],
        sevBg[severity],
        className,
      )}
    >
      <Icon size={14} aria-hidden />
      {severityLabel[severity]}
    </span>
  )
}

const statusIcon = {
  aberto: CircleDot,
  confirmado: CircleCheck,
  risco_aceito: ShieldCheck,
  falso_positivo: CircleSlash,
  resolvido: Check,
}

export function StatusBadge({ status }) {
  const Icon = statusIcon[status] ?? CircleDot
  return (
    <span className="inline-flex items-center gap-1 text-xs font-medium whitespace-nowrap text-ink-2">
      <Icon size={14} aria-hidden />
      {statusLabel[status]}
    </span>
  )
}

export const ConfidenceText = ({ value }) => <span className="text-xs text-ink-2">{confidenceLabel[value]}</span>

export function Coverage({ value, reading }) {
  const label = readingLabel[reading]
  const partial = reading === 'parcial' || reading === 'lendo'
  return (
    <span className="inline-flex items-center gap-2 text-sm whitespace-nowrap">
      {(partial || reading === 'lido') && (
        <span className="h-1.5 w-14 overflow-hidden rounded-full bg-surface-3 max-md:hidden" aria-hidden>
          <span className="block h-full rounded-full bg-ink-3" style={{ width: `${value}%` }} />
        </span>
      )}
      <span className={cx(reading === 'aguardando_liberacao' && 'font-medium text-warn', ['sem_backup', 'oculto'].includes(reading) && 'text-ink-3')}>
        {label}
        {partial && ` ${value}%`}
      </span>
    </span>
  )
}

const collectionLook = {
  em_dia: [CircleCheck, 'text-ok'],
  atrasado: [Clock, 'text-warn'],
  falhou: [OctagonAlert, 'text-danger'],
  sem_backup: [CircleDashed, 'text-warn'],
  pausado: [CirclePause, 'text-ink-3'],
  manual: [Hand, 'text-ink-3'],
}

/** Situation of the SSH backup of a device. */
export function CollectionBadge({ status = 'manual', children }) {
  const [Icon, color] = collectionLook[status]
  return (
    <span className={cx('inline-flex items-center gap-1.5 text-sm whitespace-nowrap', color)}>
      <Icon size={16} className="shrink-0" aria-hidden />
      <span>{collectionLabel[status]}{children}</span>
    </span>
  )
}

/* ---------- messages and states ---------- */

const noticeLook = {
  info: ['bg-info-bg text-ink', Info, 'text-info'],
  ok: ['bg-ok-bg text-ink', CircleCheck, 'text-ok'],
  warn: ['bg-warn-bg text-ink', TriangleAlert, 'text-warn'],
  danger: ['bg-danger-bg text-ink', OctagonAlert, 'text-danger'],
}

export function Notice({ tone = 'info', title, children, action, className }) {
  const [box, Icon, icon] = noticeLook[tone]
  return (
    <div role={tone === 'danger' ? 'alert' : undefined} className={cx('flex gap-3 rounded-control px-3.5 py-3 text-sm', box, className)}>
      <Icon size={18} className={cx('mt-px shrink-0', icon)} aria-hidden />
      <div className="min-w-0 flex-1">
        {title && <p className="font-semibold">{title}</p>}
        {children && <div className={title ? 'mt-0.5' : ''}>{children}</div>}
        {action && <div className="mt-2.5">{action}</div>}
      </div>
    </div>
  )
}

export function EmptyState({ icon: Icon, title, children, action }) {
  return (
    <div className="mx-auto flex max-w-md flex-col items-center px-6 py-14 text-center">
      {Icon && <Icon size={28} strokeWidth={1.6} className="mb-3 text-ink-3" aria-hidden />}
      <h2 className="text-lg font-semibold">{title}</h2>
      {children && <p className="mt-1.5 text-sm text-pretty text-ink-2">{children}</p>}
      {action && <div className="mt-5 flex flex-wrap justify-center gap-2">{action}</div>}
    </div>
  )
}

export function ErrorState({ error, onRetry }) {
  return (
    <div className="p-4">
      <Notice tone="danger" title="Não foi possível carregar" action={onRetry && <Button size="sm" onClick={onRetry}>Tentar de novo</Button>}>
        {error?.message}
      </Notice>
    </div>
  )
}

export function Skeleton({ className }) {
  return <div aria-hidden className={cx('animate-pulse rounded-control bg-surface-3', className)} />
}

export function SkeletonRows({ rows = 8, className = 'h-12' }) {
  return (
    <div role="status" aria-label="Carregando" className="space-y-2 p-4">
      {Array.from({ length: rows }, (_, i) => (
        <Skeleton key={i} className={className} />
      ))}
    </div>
  )
}

/** Handles loading and error of a query; children receive the data. */
export function QueryState({ query, skeleton, children }) {
  if (query.isPending) return skeleton ?? <SkeletonRows />
  if (query.isError && !query.data) return <ErrorState error={query.error} onRetry={query.refetch} />
  return children(query.data)
}

/* ---------- copy ---------- */

export function CopyButton({ text, label = 'Copiar', size = 'sm', look = 'secondary' }) {
  const [state, setState] = useState('idle')
  const timer = useRef()
  useEffect(() => () => clearTimeout(timer.current), [])
  const onClick = async () => {
    try {
      await copyText(text)
      setState('ok')
    } catch {
      setState('error')
    }
    clearTimeout(timer.current)
    timer.current = setTimeout(() => setState('idle'), 2000)
  }
  return (
    <Button size={size} look={look} icon={state === 'ok' ? Check : Copy} onClick={onClick}>
      <span aria-live="polite">{state === 'ok' ? 'Copiado' : state === 'error' ? 'Selecione e copie' : label}</span>
    </Button>
  )
}

export function CommandBlock({ text, label }) {
  return (
    <div className="overflow-hidden rounded-control border border-line bg-code">
      <div className="flex items-center justify-between gap-2 border-b border-line py-1.5 pr-1.5 pl-3">
        <span className="text-xs font-medium text-ink-2">{label}</span>
        <CopyButton text={text} />
      </div>
      {/* Scrollable region needs keyboard access. */}
      {/* eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex */}
      <pre tabIndex={0} className="overflow-x-auto px-3 py-2.5 font-mono text-sm leading-6">
        {text}
      </pre>
    </div>
  )
}

/* ---------- dialog and side panel ---------- */

export function Dialog({ title, onClose, children, footer, wide }) {
  const ref = useRef(null)
  const id = useId()
  useEffect(() => {
    const el = ref.current
    if (!el.open) el.showModal()
    return () => el.close()
  }, [])
  return (
    // The native dialog traps focus and closes with Esc; clicking the backdrop also closes.
    // eslint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-noninteractive-element-interactions
    <dialog
      ref={ref}
      aria-labelledby={id}
      onCancel={(e) => {
        e.preventDefault()
        onClose()
      }}
      onClick={(e) => e.target === ref.current && onClose()}
      className={cx(
        'anim-fade m-auto max-h-[92dvh] w-[calc(100vw-1.5rem)] overflow-hidden rounded-panel bg-surface p-0 text-ink shadow-pop backdrop:bg-scrim',
        wide === 'full' ? 'max-w-5xl' : wide ? 'max-w-2xl' : 'max-w-md',
      )}
    >
      <div className="flex max-h-[92dvh] flex-col">
        <div className="flex items-center justify-between gap-3 border-b border-line py-2.5 pr-2.5 pl-5">
          <h2 id={id} className="text-lg font-semibold">
            {title}
          </h2>
          <IconButton icon={X} label="Fechar" onClick={onClose} />
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto p-5">{children}</div>
        {footer && <div className="flex flex-wrap justify-end gap-2 border-t border-line px-5 py-3">{footer}</div>}
      </div>
    </dialog>
  )
}

/* ---------- toasts ---------- */

const ToastContext = createContext(() => {})
export const useToast = () => useContext(ToastContext)

export function ToastProvider({ children }) {
  const [items, setItems] = useState([])
  const push = useCallback((message, { tone = 'ok', action } = {}) => {
    const id = Math.random()
    // A plain success replaces the previous one, so a sequence of actions does not pile up.
    setItems((l) => [...l.filter((t) => t.action || t.tone === 'danger').slice(-2), { id, message, tone, action }])
    setTimeout(() => setItems((l) => l.filter((t) => t.id !== id)), action ? 9000 : 5000)
  }, [])
  const drop = (id) => setItems((l) => l.filter((t) => t.id !== id))
  return (
    <ToastContext value={push}>
      {children}
      <div role="status" aria-live="polite" className="net pointer-events-none fixed inset-x-3 bottom-3 z-50 flex flex-col items-center gap-2 sm:left-auto sm:items-end">
        {items.map((t) => (
          <div key={t.id} className="anim-fade pointer-events-auto flex max-w-md items-center gap-3 rounded-control border border-line bg-surface py-2 pr-2 pl-3.5 text-sm shadow-pop">
            {t.tone === 'danger' ? <OctagonAlert size={18} className="shrink-0 text-danger" aria-hidden /> : <CircleCheck size={18} className="shrink-0 text-ok" aria-hidden />}
            <span className="min-w-0">{t.message}</span>
            {t.action && (
              <Button
                size="sm"
                look="quiet"
                className="text-action"
                onClick={() => {
                  t.action.run()
                  drop(t.id)
                }}
              >
                {t.action.label}
              </Button>
            )}
            <IconButton icon={X} size={16} label="Dispensar" className="size-7" onClick={() => drop(t.id)} />
          </div>
        ))}
      </div>
    </ToastContext>
  )
}

/** Runs a mutation, shows its error as a toast and refreshes the given query keys. */
export function useAction() {
  const toast = useToast()
  const client = useQueryClient()
  const [busy, setBusy] = useState(false)
  const run = useCallback(
    async (fn, { refresh = [], success, undo } = {}) => {
      setBusy(true)
      try {
        const result = await fn()
        if (success) toast(typeof success === 'function' ? success(result) : success, { action: undo && { label: 'Desfazer', run: undo } })
        return result ?? true
      } catch (e) {
        toast(e.message, { tone: 'danger' })
        return false
      } finally {
        // Also after an error: the screen may be showing something that no longer exists.
        await Promise.all(refresh.map((k) => client.invalidateQueries({ queryKey: [k] })))
        setBusy(false)
      }
    },
    [client, toast],
  )
  return { run, busy }
}

/* ---------- page ---------- */

export function PageHeader({ title, children, description }) {
  return (
    <header className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 px-4 pt-6 pb-4 lg:px-8">
      <div className="min-w-0">
        <h1 className="text-xl font-semibold">{title}</h1>
        {description && <p className="mt-0.5 max-w-prose text-sm text-ink-2">{description}</p>}
      </div>
      {children && <div className="flex flex-wrap items-center gap-2">{children}</div>}
    </header>
  )
}

export function Section({ title, action, children, className, flush }) {
  return (
    <section className={cx('rounded-panel border border-line bg-surface', className)}>
      {title && (
        <div className="flex min-h-11 items-center justify-between gap-3 border-b border-line px-4 py-1.5">
          <h2 className="text-base font-semibold">{title}</h2>
          {action}
        </div>
      )}
      <div className={flush ? '' : 'p-4'}>{children}</div>
    </section>
  )
}

/** Area of a screen: same margins and width everywhere. */
export const Page = ({ children, className }) => <div className={cx('max-w-[80rem] space-y-7 px-4 pt-6 pb-12 lg:px-8', className)}>{children}</div>

/** Title and actions of a screen that uses Page. `back` is {to, label}. */
export function PageTitle({ title, description, back, mono, children }) {
  return (
    <div>
      {back && <Link to={back.to} className="mb-2 inline-flex min-h-8 items-center gap-1.5 text-sm text-action hover:underline"><ChevronLeft size={16} aria-hidden />{back.label}</Link>}
      <div className="flex flex-wrap items-start justify-between gap-x-6 gap-y-4">
        <div className="min-w-0">
          <h1 className={cx('text-xl font-semibold wrap-anywhere', mono && 'font-mono')}>{title}</h1>
          {description && <p className="mt-1 max-w-prose text-sm text-ink-2">{description}</p>}
        </div>
        {children && <div className="flex flex-wrap gap-2">{children}</div>}
      </div>
    </div>
  )
}

/** Title and content without a box around them. */
export function Block({ title, action, children, className }) {
  return (
    <section className={cx('min-w-0', className)}>
      <div className="mb-2 flex min-h-8 flex-wrap items-center justify-between gap-x-3"><h2 className="text-base font-semibold">{title}</h2>{action}</div>
      {children}
    </section>
  )
}

/** Parts of a screen. items: [{label, count, on, to}] or [{label, count, on, onClick}]. */
export function Tabs({ label, items, className }) {
  return (
    <nav aria-label={label} className={cx('flex gap-5 overflow-x-auto', className)}>
      {items.map((t) => {
        const look = cx('inline-flex h-11 shrink-0 items-center gap-1.5 border-b-2 px-1 text-sm whitespace-nowrap -outline-offset-2', t.on ? 'border-action font-semibold' : 'border-transparent text-ink-2 hover:text-ink')
        const text = <>{t.label}{t.count !== undefined && <span className="tnum font-normal text-ink-3">{fmtNumber(t.count)}</span>}</>
        return t.to ? <Link key={t.label} to={t.to} aria-current={t.on ? 'page' : undefined} className={look}>{text}</Link> : <button key={t.label} type="button" aria-pressed={t.on} onClick={t.onClick} className={look}>{text}</button>
      })}
    </nav>
  )
}

/** Row of short facts. items: [[label, value]]; empty values are left out. */
export function FactRow({ items }) {
  return (
    <dl className="flex flex-wrap gap-x-6 gap-y-4 border-y border-line py-4 text-sm">
      {items.filter(([, v]) => v).map(([k, v]) => <div key={k} className="min-w-0 flex-[1_1_9.5rem]"><dt className="text-xs text-ink-3">{k}</dt><dd className="mt-0.5 wrap-anywhere">{v}</dd></div>)}
    </dl>
  )
}

/** Lines added and removed. */
export const Delta = ({ add, del }) => <span className="tnum font-mono text-sm whitespace-nowrap"><span className="text-ok">+{add}</span> <span className="text-danger">−{del}</span></span>

export const checkboxClass = 'size-[18px] shrink-0 cursor-pointer accent-(--action)'
export const textLink = 'inline-flex min-h-8 items-center text-sm font-medium text-action underline-offset-4 hover:underline'
