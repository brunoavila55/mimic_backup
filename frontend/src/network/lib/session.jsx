import { useAuth } from '../../hooks/useAuth'

/** The person logged in to Mimic, with what their role can do. The server checks it again. */
export function useSession() {
  const { user } = useAuth()
  const can = (permission) => user.permissions?.includes(permission) ?? false
  return { user: { ...user, name: user.username, can_write: can('manage_nodes'), can_run: can('run_backups'), can_export: can('export_backups'), can_audit: can('view_audit'), can_manage_users: can('manage_users'), can_see_secrets: can('view_secrets') } }
}
