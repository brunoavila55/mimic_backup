import { useQuery } from '@tanstack/react-query'
import { FileText, Route, Search, Server } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router'
import { cx, SeverityIcon } from './ui'
import { api, query } from '../lib/api'
import { useDebounced } from '../lib/hooks'
import { itemKindLabel, roleLabel, statusLabel } from '../lib/labels'

function results(data) {
  if (!data) return []
  return [
    ...data.findings.map((f) => ({ key: 'f' + f.id, group: 'Achados', to: `/network/ia/achados?status=todos&achado=${f.id}`, icon: <SeverityIcon severity={f.severity} />, label: f.title, detail: statusLabel[f.status] })),
    ...data.devices.map((d) => ({ key: 'd' + d.id, group: 'Equipamentos', to: `/network/equipamentos/${d.id}`, icon: <Server size={18} aria-hidden className="text-ink-3" />, label: d.name, detail: d.match && d.match !== d.name ? `${d.match} · ${roleLabel[d.role]}` : roleLabel[d.role] })),
    ...data.items.map((i, n) => ({
      key: 'i' + n,
      group: 'IPs e interfaces',
      to: `/network/equipamentos/${i.device.id}?aba=configuracao&linha=${i.line_start}`,
      icon: <span className="w-[18px]" />,
      label: i.name,
      mono: true,
      detail: `${i.device.name} · ${itemKindLabel[i.kind]}`,
    })),
    ...data.paths.map((p) => ({ key: 'p' + p.id, group: 'Caminhos', to: `/network/mapa?caminho=${p.id}`, icon: <Route size={18} aria-hidden className="text-ink-3" />, label: p.name, detail: p.kind === 'principal' ? 'Principal' : 'Reserva' })),
  ]
}

export function SearchPalette({ onClose }) {
  const ref = useRef(null)
  const [text, setText] = useState('')
  const [active, setActive] = useState(0)
  const navigate = useNavigate()
  const q = useDebounced(text.trim(), 150)
  const found = useQuery({
    queryKey: ['search', q],
    queryFn: ({ signal }) => api('/search' + query({ q }), { signal }),
    enabled: q.length > 1,
    placeholderData: (prev) => prev,
  })
  // The last option opens the page that also reads the configurations.
  const whole = { key: 'tudo', group: 'Ver tudo', to: `/network/busca${query({ q: text.trim() })}`, icon: <FileText size={18} aria-hidden className="text-ink-3" />, label: `Procurar “${text.trim()}” nas configurações`, detail: '' }
  const list = q.length > 1 ? [...results(found.data), whole] : []

  useEffect(() => {
    const el = ref.current
    if (!el.open) el.showModal()
    return () => el.close()
  }, [])
  const go = (r) => {
    if (!r) return
    onClose()
    navigate(r.to)
  }
  const onKeyDown = (e) => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      if (list.length) setActive((a) => (a + (e.key === 'ArrowDown' ? 1 : list.length - 1)) % list.length)
    } else if (e.key === 'Enter') go(list[active])
  }
  useEffect(() => {
    document.getElementById(`busca-${active}`)?.scrollIntoView?.({ block: 'nearest' })
  }, [active])
  return (
    // eslint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-noninteractive-element-interactions
    <dialog
      ref={ref}
      aria-label="Buscar"
      onClose={onClose}
      onClick={(e) => e.target === ref.current && onClose()}
      className="anim-fade mx-auto mt-[8dvh] w-[calc(100vw-1.5rem)] max-w-xl overflow-hidden rounded-panel bg-surface p-0 text-ink shadow-pop backdrop:bg-scrim"
    >
      <div className="flex items-center gap-3 border-b border-line px-4">
        <Search size={18} className="text-ink-3" aria-hidden />
        <input
          role="combobox"
          aria-expanded={list.length > 0}
          aria-controls="busca-lista"
          aria-activedescendant={list.length ? `busca-${active}` : undefined}
          aria-label="Buscar equipamento, IP ou achado"
          placeholder="Nome, IP, VLAN ou palavra do achado"
          value={text}
          onChange={(e) => {
            setText(e.target.value)
            setActive(0)
          }}
          onKeyDown={onKeyDown}
          className="h-13 w-full bg-transparent text-[1rem] outline-none placeholder:text-ink-3"
        />
      </div>
      <div className="max-h-[60dvh] overflow-y-auto py-2">
        {q.length < 2 && <p className="px-4 py-3 text-sm text-ink-2">Digite pelo menos duas letras ou parte de um IP.</p>}
        {q.length > 1 && found.isError && <p className="px-4 py-3 text-sm text-danger">{found.error.message}</p>}
        {q.length > 1 && found.data && list.length === 1 && <p className="px-4 py-3 text-sm text-ink-2">Nenhum nome, IP ou achado com “{q}”.</p>}
        <ul id="busca-lista" role="listbox" aria-label="Resultados">
          {list.map((r, i) => (
            <li key={r.key} role="presentation">
              {r.group !== list[i - 1]?.group && <p className="px-4 pt-2 pb-1 text-xs font-medium text-ink-3">{r.group}</p>}
              {/* eslint-disable-next-line jsx-a11y/click-events-have-key-events */}
              <div
                id={`busca-${i}`}
                role="option"
                tabIndex={-1}
                aria-selected={i === active}
                onMouseMove={() => i !== active && setActive(i)}
                onClick={() => go(r)}
                className={cx('flex cursor-pointer items-center gap-3 px-4 py-2 text-sm', i === active && 'bg-selected')}
              >
                {r.icon}
                <span className={cx('min-w-0 flex-1 truncate', r.mono && 'font-mono')}>{r.label}</span>
                <span className="max-w-[45%] shrink-0 truncate text-xs text-ink-3">{r.detail}</span>
              </div>
            </li>
          ))}
        </ul>
      </div>
    </dialog>
  )
}
