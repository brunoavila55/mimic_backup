import { sessionGuard } from '../network/lib/api'

export class ApiError extends Error {
  constructor(message, { status = 0, code = 'request_failed', fields = {} } = {}) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.fields = fields
  }
}

export async function apiFetch(path, options = {}) {
  const endSession = sessionGuard()
  const headers = new Headers(options.headers)
  const isForm = options.body instanceof FormData
  if (options.body && !isForm && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  headers.set('Accept', 'application/json')

  let response
  try {
    response = await fetch(`/api/v1${path}`, {
      ...options,
      headers,
      credentials: 'include',
    })
  } catch {
    throw new ApiError('Sem resposta do servidor. Confira a sua conexão.')
  }

  const contentType = response.headers.get('content-type') || ''
  const payload = contentType.includes('application/json') ? await response.json() : null
  if (!response.ok) {
    if (response.status === 401 && path !== '/auth/me' && path !== '/auth/login') endSession()
    const detail = payload?.error
    throw new ApiError(detail?.message || `O pedido falhou (${response.status}).`, {
      status: response.status,
      code: detail?.code,
      fields: detail?.fields,
    })
  }
  return payload?.data ?? payload
}

/**
 * Runs an action of the pages rendered in Go, which answer with a message in a header instead of JSON.
 * Returns the message, or throws it when the server refused.
 */
export async function action(path, { method = 'POST', body } = {}) {
  const endSession = sessionGuard()
  let response
  try {
    response = await fetch(path, { method, body, headers: { 'HX-Request': 'true' }, credentials: 'include' })
  } catch {
    throw new ApiError('Sem resposta do servidor. Confira a sua conexão.')
  }
  if (response.status === 401) {
    endSession()
    throw new ApiError('A sua sessão terminou. Entre de novo.', { status: 401 })
  }
  let notice
  try { notice = JSON.parse(response.headers.get('HX-Trigger')).showNotification } catch { /* no message */ }
  if (!response.ok && !notice) notice = { message: (await response.text()).slice(0, 200) }
  if (!response.ok || notice?.type === 'error' || notice?.type === 'warning') {
    throw new ApiError(notice?.message || `O pedido falhou (${response.status}).`, { status: response.status })
  }
  return notice?.message
}

export const api = {
  me: () => apiFetch('/auth/me'),
  login: (credentials) => apiFetch('/auth/login', { method: 'POST', body: JSON.stringify(credentials) }),
  setupTwoFactor: (body) => apiFetch('/auth/2fa/setup', { method: 'POST', body: JSON.stringify(body) }),
  enableTwoFactor: (body) => apiFetch('/auth/2fa/enable', { method: 'POST', body: JSON.stringify(body) }),
  disableTwoFactor: (body) => apiFetch('/auth/2fa/disable', { method: 'POST', body: JSON.stringify(body) }),
  resetTwoFactor: (userId) => apiFetch(`/users/${userId}/2fa/reset`, { method: 'POST' }),
  logout: () => apiFetch('/auth/logout', { method: 'POST' }),
  dashboard: () => apiFetch('/dashboard'),
  node: (id) => apiFetch(`/nodes/${id}`),
  resetNodeHostKey: (id) => apiFetch(`/nodes/${id}/reset-host-key`, { method: 'POST' }),
  // Only with original the text has the passwords. The server checks who asks and records it.
  backup: (id, { original = false } = {}) => apiFetch(`/backups/${id}${original ? '?original=1' : ''}`),
  backupDiff: (id) => apiFetch(`/backups/${id}/diff`),
  settings: (tab) => apiFetch(`/${tab}`),
}
