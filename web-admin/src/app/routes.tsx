import type { RouteObject } from 'react-router'
import { Layout } from './Layout'
import { HomePage } from './HomePage'
import { NotFoundPage } from './NotFoundPage'
import { MapEditorPage, MapsPage } from '../features/maps/pages'

export const routes: RouteObject[] = [
  {
    element: <Layout />,
    children: [
      { index: true, element: <HomePage /> },
      { path: 'maps', element: <MapsPage /> },
      { path: 'maps/:mapId', element: <MapEditorPage /> },
      { path: '*', element: <NotFoundPage /> },
    ],
  },
]
