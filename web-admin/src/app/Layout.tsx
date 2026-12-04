import { NavLink, Outlet } from 'react-router'
import { useAuth } from '../auth/context'

export function Layout() {
  const { user, signOut } = useAuth()
  return (
    <div className="shell">
      <header className="topbar">
        <span className="brand">CityRace Admin</span>
        <nav>
          <NavLink to="/" end>
            Status
          </NavLink>
          <NavLink to="/maps">Maps</NavLink>
        </nav>
        <span className="spacer" />
        {user ? (
          <span>
            {user.display_name}{' '}
            <button className="link" onClick={() => void signOut()}>
              Sign out
            </button>
          </span>
        ) : (
          <NavLink to="/sign-in">Sign in</NavLink>
        )}
      </header>
      <main className="content">
        <Outlet />
      </main>
    </div>
  )
}
