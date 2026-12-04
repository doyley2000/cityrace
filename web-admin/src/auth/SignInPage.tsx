import { type FormEvent, useCallback, useEffect, useRef, useState } from 'react'
import { Navigate, useLocation } from 'react-router'
import { api, problemMessage } from '../api/client'
import { useAuth } from './context'
import type { AuthTokens } from './session'

const GOOGLE_CLIENT_ID = import.meta.env.VITE_GOOGLE_CLIENT_ID
// Dev login exists only on local APIs (AUTH_DEV_LOGIN_ENABLED); hide it from production builds.
const DEV_LOGIN = import.meta.env.DEV || import.meta.env.VITE_DEV_LOGIN === 'true'

export function SignInPage() {
  const { user, signIn } = useAuth()
  const from = (useLocation().state as { from?: string } | null)?.from ?? '/maps'
  const [error, setError] = useState<string | null>(null)

  const done = useCallback(
    (tokens: AuthTokens | undefined, err: unknown) => {
      if (tokens) signIn(tokens)
      else setError(problemMessage(err))
    },
    [signIn],
  )

  if (user) return <Navigate to={from} replace />

  return (
    <section className="narrow">
      <h1>Sign in</h1>
      {GOOGLE_CLIENT_ID && <GoogleButton clientId={GOOGLE_CLIENT_ID} onDone={done} />}
      {DEV_LOGIN && <DevLogin onDone={done} />}
      {!GOOGLE_CLIENT_ID && !DEV_LOGIN && <p>Sign-in is not configured (VITE_GOOGLE_CLIENT_ID).</p>}
      {error && (
        <p role="alert" className="bad">
          {error}
        </p>
      )}
    </section>
  )
}

type Done = (tokens: AuthTokens | undefined, err: unknown) => void

function DevLogin({ onDone }: { onDone: Done }) {
  const [email, setEmail] = useState('editor@example.com')
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const { data, error } = await api.POST('/v1/auth/dev', {
      body: { email, roles: ['editor'] },
    })
    onDone(data, error)
  }
  return (
    <form onSubmit={(e) => void submit(e)} className="stack">
      <label>
        Email (local dev login)
        <input type="email" required value={email} onChange={(e) => setEmail(e.target.value)} />
      </label>
      <button type="submit">Sign in as editor</button>
    </form>
  )
}

interface GoogleId {
  accounts: {
    id: {
      initialize(o: { client_id: string; callback: (r: { credential: string }) => void }): void
      renderButton(el: HTMLElement, o: { theme: string; size: string }): void
    }
  }
}

/** Google Identity Services button; the ID token is exchanged for CityRace tokens. */
function GoogleButton({ clientId, onDone }: { clientId: string; onDone: Done }) {
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const script = document.createElement('script')
    script.src = 'https://accounts.google.com/gsi/client'
    script.async = true
    script.onload = () => {
      const google = (window as unknown as { google: GoogleId }).google
      google.accounts.id.initialize({
        client_id: clientId,
        callback: async ({ credential }) => {
          const { data, error } = await api.POST('/v1/auth/google', {
            body: { id_token: credential },
          })
          onDone(data, error)
        },
      })
      if (ref.current)
        google.accounts.id.renderButton(ref.current, { theme: 'outline', size: 'large' })
    }
    document.head.appendChild(script)
    return () => script.remove()
  }, [clientId, onDone])
  return <div ref={ref} />
}
