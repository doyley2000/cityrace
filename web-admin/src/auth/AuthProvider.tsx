import { type ReactNode, useEffect, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { AuthContext } from './context'
import { getSession, onSessionChange, setSession } from './session'

export function AuthProvider({ children }: { children: ReactNode }) {
  const [tokens, setTokens] = useState(getSession)
  const queryClient = useQueryClient()
  useEffect(() => onSessionChange(setTokens), [])

  const signOut = async () => {
    const refresh = getSession()?.refresh_token
    if (refresh)
      await api.POST('/v1/auth/logout', { body: { refresh_token: refresh } }).catch(() => {})
    setSession(null)
    queryClient.clear()
  }

  return (
    <AuthContext.Provider value={{ user: tokens?.user ?? null, signIn: setSession, signOut }}>
      {children}
    </AuthContext.Provider>
  )
}
