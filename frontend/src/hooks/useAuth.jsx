import { createContext, useContext, useEffect, useMemo } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { sessionChanged } from '../network/lib/api'

const AuthContext = createContext(null)

// Nothing read by one person stays in memory for the next one.
function endSession(queryClient) {
  sessionChanged()
  queryClient.setQueryData(['auth', 'me'], null)
  queryClient.removeQueries({ predicate: (query) => query.queryKey[0] !== 'auth' })
}

export function AuthProvider({ children }) {
  const queryClient = useQueryClient()
  const authQuery = useQuery({
    queryKey: ['auth', 'me'],
    queryFn: api.me,
    retry: false,
    staleTime: 60_000,
  })
  const loginMutation = useMutation({
    mutationFn: api.login,
    onSuccess: (user) => {
      sessionChanged()
      queryClient.setQueryData(['auth', 'me'], user)
    },
  })
  const logoutMutation = useMutation({
    mutationFn: api.logout,
    onSuccess: () => endSession(queryClient),
  })
  // A network request found that the session is over.
  useEffect(() => {
    const ended = () => endSession(queryClient)
    window.addEventListener('session-ended', ended)
    return () => window.removeEventListener('session-ended', ended)
  }, [queryClient])

  const value = useMemo(() => ({
    user: authQuery.data || null,
    isLoading: authQuery.isLoading,
    isAuthenticated: Boolean(authQuery.data),
    error: authQuery.error,
    login: loginMutation.mutateAsync,
    loginPending: loginMutation.isPending,
    logout: logoutMutation.mutateAsync,
  }), [authQuery.data, authQuery.error, authQuery.isLoading, loginMutation.isPending, loginMutation.mutateAsync, logoutMutation.mutateAsync])

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}

export function useAuth() {
  const context = useContext(AuthContext)
  if (!context) throw new Error('useAuth must be used inside AuthProvider')
  return context
}
