// Small fetch wrapper: JSON and errors with a message ready to show.
// Mimic checks the origin of every change, so there is no token to send.
const BASE = '/api/v1/network'

// Grows at each login or logout, so a late answer never ends the session that came after it.
let generation = 0
export const sessionChanged = () => {
  generation++
}

/** Call it before a request. The result ends the session, unless another one started meanwhile. */
export const sessionGuard = () => {
  const started = generation
  return () => started === generation && window.dispatchEvent(new Event('session-ended'))
}

export class ApiError extends Error {
  constructor(status, code, message) {
    super(message)
    this.status = status
    this.code = code
  }
}

const OFFLINE = 'Sem resposta do servidor. Confira a rede ou a VPN e tente de novo.'

export async function api(path, { method = 'GET', body, signal } = {}) {
  const endSession = sessionGuard()
  const headers = {}
  const isForm = body instanceof FormData
  if (body !== undefined && !isForm) headers['Content-Type'] = 'application/json'
  let res
  try {
    res = await fetch(BASE + path, {
      method,
      headers,
      signal,
      credentials: 'same-origin',
      body: body === undefined || isForm ? body : JSON.stringify(body),
    })
  } catch (e) {
    if (e.name === 'AbortError') throw e
    throw new ApiError(0, 'sem_conexao', OFFLINE)
  }
  if (res.status === 204) return null
  const data = await res.json().catch(() => null)
  if (!res.ok) {
    const err = data?.error
    if (res.status === 401) endSession()
    throw new ApiError(res.status, err?.code ?? 'erro', err?.message ?? 'O servidor não conseguiu responder. Tente de novo.')
  }
  return data
}

export const query = (params) => {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(params ?? {})) {
    if (v !== undefined && v !== null && v !== '') p.set(k, v)
  }
  const s = p.toString()
  return s ? '?' + s : ''
}
