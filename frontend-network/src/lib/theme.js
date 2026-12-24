import { useSyncExternalStore } from 'react'

const KEY = 'mimic-network-theme'
const media = window.matchMedia('(prefers-color-scheme: dark)')
const listeners = new Set()

function read() {
  try {
    return localStorage.getItem(KEY) ?? 'dark'
  } catch {
    return 'dark' // like the rest of Mimic
  }
}
let choice = read()

const resolved = () => (choice === 'sistema' ? (media.matches ? 'dark' : 'light') : choice)

export function applyTheme() {
  document.documentElement.dataset.theme = resolved()
  listeners.forEach((l) => l())
}
media.addEventListener('change', applyTheme)

export function setTheme(value) {
  choice = value
  try {
    localStorage.setItem(KEY, value)
  } catch {
    // Private window: the choice lasts until the page is closed.
  }
  applyTheme()
}

const subscribe = (l) => {
  listeners.add(l)
  return () => listeners.delete(l)
}
export const useThemeChoice = () => useSyncExternalStore(subscribe, () => choice)
export const useTheme = () => useSyncExternalStore(subscribe, resolved)
