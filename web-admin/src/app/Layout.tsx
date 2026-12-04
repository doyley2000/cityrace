import { NavLink, Outlet } from 'react-router'

export function Layout() {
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
      </header>
      <main className="content">
        <Outlet />
      </main>
    </div>
  )
}
