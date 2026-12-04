import type { RouteObject } from 'react-router'
import { Layout } from './Layout'
import { HomePage } from './HomePage'
import { NotFoundPage } from './NotFoundPage'
import { MapEditorPage, MapsPage } from '../features/maps/pages'
import { RequireAuth } from '../auth/RequireAuth'
import { SignInPage } from '../auth/SignInPage'

export const routes: RouteObject[] = [
  {
    element: <Layout />,
    children: [
      { index: true, element: <HomePage /> },
      { path: 'sign-in', element: <SignInPage /> },
      {
        element: <RequireAuth />,
        children: [
          { path: 'maps', element: <MapsPage /> },
          { path: 'maps/:mapId', element: <MapEditorPage /> },
        ],
      },
      { path: '*', element: <NotFoundPage /> },
    ],
  },
]
