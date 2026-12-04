import { createContext, useContext } from 'react'
import type { AuthTokens, User } from './session'

export interface Auth {
  user: User | null
  signIn: (tokens: AuthTokens) => void
  signOut: () => Promise<void>
}

export const AuthContext = createContext<Auth | null>(null)

export function useAuth(): Auth {
  const auth = useContext(AuthContext)
  if (!auth) throw new Error('useAuth outside AuthProvider')
  return auth
}

/** Map authoring needs the editor or admin role (contract: Admin Maps tag). */
export const canAuthor = (u: { roles: string[] }) =>
  u.roles.includes('editor') || u.roles.includes('admin')
