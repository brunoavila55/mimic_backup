// Small fetch wrapper: JSON and errors with a message ready to show.
// Mimic checks the origin of every change, so there is no token to send.
const BASE = '/api/v1/network'

// Grows at each login or logout, so a late answer never ends the session that came after it.
let generation = 0
export const sessionChanged = () => {
  generation++
}

export class ApiError extends Error {
  constructor(status, code, message) {
    super(message)
    this.status = status
    this.code = code
  }
}

const OFFLINE = 'Sem resposta do servidor. Confira a rede ou a VPN e tente de novo.'

let transport = (path, init) => fetch(path.startsWith('/auth/') ? `/api/v1${path}` : BASE + path, init)
// Only used by the example data mode (npm run demo) and by tests.
export const setTransport = (fn) => {
  transport = fn
}

export async function api(path, { method = 'GET', body, signal } = {}) {
  const started = generation
  const headers = {}
  const isForm = body instanceof FormData
  if (body !== undefined && !isForm) headers['Content-Type'] = 'application/json'
  let res
  try {
    res = await transport(path, {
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
    if (started === generation && res.status === 401 && !path.startsWith('/auth/')) window.dispatchEvent(new Event('session-ended'))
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
