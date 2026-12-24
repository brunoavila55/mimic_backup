import { Plus } from 'lucide-react'
import { useId, useMemo, useRef, useState } from 'react'
import { fold } from '../lib/format'
import { cx, inputClass } from './ui'

/**
 * Searchable list driven by the keyboard. `options`: [{value, label, detail}].
 * With `free`, any typed text is accepted. With `onCreate`, offers to create what was typed.
 */
export function Combobox({ options, value, onChange, onCreate, free, placeholder, inputRef, className, mono, onSubmit, ...rest }) {
  const id = useId()
  const own = useRef(null)
  const ref = inputRef ?? own
  const selected = options.find((o) => o.value === value)
  const shown = free ? (value ?? '') : (selected?.label ?? '')
  const [text, setText] = useState(null) // null = not typing
  const [open, setOpen] = useState(false)
  const first = free ? -1 : 0 // free text keeps what was typed unless the user picks from the list
  const [active, setActive] = useState(first)

  const matches = useMemo(() => {
    const words = fold(text ?? '').split(/\s+/).filter(Boolean)
    const hit = (o) => words.every((w) => fold(`${o.label} ${o.detail ?? ''}`).includes(w))
    const found = options.filter(hit)
    const start = fold(text ?? '')
    if (start) found.sort((a, b) => fold(b.label).startsWith(start) - fold(a.label).startsWith(start))
    return found.slice(0, 50)
  }, [options, text])
  const typed = (text ?? '').trim()
  const canCreate = onCreate && typed && !options.some((o) => fold(o.label) === fold(typed))
  const total = matches.length + (canCreate ? 1 : 0)

  const choose = (i) => {
    if (i < matches.length) onChange(matches[i].value)
    else if (canCreate) onCreate(typed)
    setText(null)
    setOpen(false)
  }
  const onKeyDown = (e) => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      setOpen(true)
      if (open && total) setActive((a) => (e.key === 'ArrowDown' ? (a + 1) % total : a <= 0 ? total - 1 : a - 1))
    } else if (e.key === 'Enter') {
      if (open && total && active >= 0 && (typed || !value)) {
        e.preventDefault()
        choose(active)
      } else if (onSubmit) {
        e.preventDefault()
        setOpen(false)
        onSubmit()
      }
    } else if (e.key === 'Escape' && open) {
      e.preventDefault()
      e.stopPropagation()
      setOpen(false)
      setText(null)
    } else if (e.key === 'Tab' && open && typed && total && active >= 0) {
      choose(active)
    }
  }
  return (
    <div className={cx('relative', className)}>
      <input
        {...rest}
        ref={ref}
        role="combobox"
        aria-expanded={open}
        aria-controls={id}
        aria-autocomplete="list"
        aria-activedescendant={open && total ? `${id}-${active}` : undefined}
        autoComplete="off"
        spellCheck={false}
        placeholder={placeholder}
        className={cx(inputClass, mono && 'font-mono')}
        value={text ?? shown}
        onFocus={(e) => {
          e.target.select()
          setActive(first)
        }}
        onClick={() => setOpen(true)}
        onChange={(e) => {
          setText(e.target.value)
          setOpen(true)
          setActive(first)
          if (free) onChange(e.target.value)
          else if (value) onChange(null)
        }}
        onKeyDown={onKeyDown}
        onBlur={() => {
          setOpen(false)
          setText(null)
        }}
      />
      {open && total > 0 && (
        <ul id={id} role="listbox" className="anim-fade absolute top-full left-0 z-30 mt-1 max-h-72 w-full min-w-56 overflow-y-auto rounded-control border border-line bg-surface py-1 shadow-pop">
          {matches.map((o, i) => (
            // Keyboard selection happens in the input through aria-activedescendant.
            // eslint-disable-next-line jsx-a11y/click-events-have-key-events
            <li
              key={o.value}
              id={`${id}-${i}`}
              role="option"
              aria-selected={i === active}
              onMouseDown={(e) => e.preventDefault()}
              onMouseMove={() => active !== i && setActive(i)}
              onClick={() => choose(i)}
              className={cx('flex cursor-pointer items-baseline justify-between gap-3 px-3 py-1.5 text-sm max-md:py-2.5', i === active && 'bg-selected')}
            >
              <span className={cx('truncate', mono && 'font-mono')}>{o.label}</span>
              {o.detail && <span className="shrink-0 text-xs text-ink-3">{o.detail}</span>}
            </li>
          ))}
          {canCreate && (
            // eslint-disable-next-line jsx-a11y/click-events-have-key-events
            <li
              id={`${id}-${matches.length}`}
              role="option"
              aria-selected={active === matches.length}
              onMouseDown={(e) => e.preventDefault()}
              onMouseMove={() => setActive(matches.length)}
              onClick={() => choose(matches.length)}
              className={cx('flex cursor-pointer items-center gap-2 px-3 py-1.5 text-sm font-medium text-action', active === matches.length && 'bg-selected')}
            >
              <Plus size={15} aria-hidden /> Criar “{typed}”
            </li>
          )}
        </ul>
      )}
    </div>
  )
}
