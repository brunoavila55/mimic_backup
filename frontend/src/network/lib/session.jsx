import { useAuth } from '../../hooks/useAuth'

/** The person logged in to Mimic, with what their role can do in the network screens. The server checks it again. */
export function useSession() {
  const { user } = useAuth()
  const can = (permission) => user.permissions?.includes(permission) ?? false
  return { user: { ...user, name: user.username, can_write: can('manage_nodes'), can_audit: can('view_audit'), can_manage_users: can('manage_users') } }
}
