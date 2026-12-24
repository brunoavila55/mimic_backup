import { useQueryClient } from '@tanstack/react-query'
import { createContext, useContext, useEffect, useState } from 'react'
import { api, sessionChanged } from './api'

const SessionContext = createContext(null)
export const useSession = () => useContext(SessionContext)

async function currentState() {
  try {
    const { user } = await api('/session')
    return { status: 'ready', user }
  } catch (error) {
    if (error.status === 401) return { status: 'login', user: null }
    if (error.code === 'setup_required') window.location.assign('/setup')
    return { status: 'offline', user: null, error }
  }
}

/** status: loading | login | ready | offline */
export function SessionProvider({ children }) {
  const client = useQueryClient()
  const [state, setState] = useState({ status: 'loading', user: null })
  const reload = () => currentState().then(setState)
  // The same account and session of the rest of Mimic.
  const login = async (credentials) => {
    await api('/auth/login', { method: 'POST', body: credentials })
    sessionChanged()
    await reload()
  }
  useEffect(() => {
    currentState().then(setState)
    const ended = () => {
      sessionChanged()
      client.clear()
      setState((s) => (s.status === 'ready' ? { status: 'login', user: null, expired: true } : s))
    }
    window.addEventListener('session-ended', ended)
    return () => window.removeEventListener('session-ended', ended)
  }, [client])

  const logout = async () => {
    await api('/auth/logout', { method: 'POST' }).catch(() => {})
    client.clear()
    sessionChanged()
    setState({ status: 'login', user: null })
  }
  return <SessionContext value={{ ...state, login, logout, reload }}>{children}</SessionContext>
}
