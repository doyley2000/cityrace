import { Navigate, Outlet, useLocation } from 'react-router'
import { canAuthor, useAuth } from './context'

/** Routes inside need a signed-in editor; others are sent to sign in. */
export function RequireAuth() {
  const { user, signOut } = useAuth()
  const location = useLocation()
  if (!user) return <Navigate to="/sign-in" replace state={{ from: location.pathname }} />
  if (!canAuthor(user)) {
    return (
      <section>
        <h1>No access</h1>
        <p>
          {user.display_name} is signed in but does not have the editor role. Ask an admin to grant
          it.
        </p>
        <button onClick={() => void signOut()}>Sign out</button>
      </section>
    )
  }
  return <Outlet />
}
