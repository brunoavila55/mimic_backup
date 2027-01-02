import { lazy, Suspense } from 'react'
import { Lock } from 'lucide-react'
import { Navigate, Outlet, Route, Routes, useLocation, useSearchParams } from 'react-router'
import { ProtectedRoute } from './routes/ProtectedRoute'
import { AppShell } from './layouts/AppShell'
import { LoginPage } from './pages/LoginPage'
import { NotFoundPage } from './pages/NotFoundPage'
import { EmptyState, SkeletonRows, ToastProvider } from './network/components/ui'
import { useSession } from './network/lib/session'
import { UploadProvider } from './network/lib/uploads'

const AuthorizePage = lazy(() => import('./network/pages/authorize'))
const OverviewPage = lazy(() => import('./network/pages/overview'))
const IpamPage = lazy(() => import('./network/pages/ipam'))
const FindingsPage = lazy(() => import('./network/pages/findings'))
const DevicesPage = lazy(() => import('./network/pages/devices'))
const DevicePage = lazy(() => import('./network/pages/device'))
const NewDevicePage = lazy(() => import('./network/pages/device-edit').then((m) => ({ default: m.NewDevicePage })))
const EditDevicePage = lazy(() => import('./network/pages/device-edit').then((m) => ({ default: m.EditDevicePage })))
const CasesPage = lazy(() => import('./network/pages/cases'))
const CasePage = lazy(() => import('./network/pages/case'))
const QueuePage = lazy(() => import('./network/pages/queue'))
const ConnectionsPage = lazy(() => import('./network/pages/connections'))
const SearchPage = lazy(() => import('./network/pages/search'))
const NodeRedirect = lazy(() => import('./network/pages/node-redirect'))
const MapPage = lazy(() => import('./network/pages/map'))
const TopologyPage = lazy(() => import('./network/pages/topology'))
const TVPage = lazy(() => import('./network/pages/tv'))
const SettingsPage = lazy(() => import('./network/pages/settings'))
const UploadPage = lazy(() => import('./network/pages/upload'))
const ReviewPage = lazy(() => import('./network/pages/review'))
const ConnectPage = lazy(() => import('./network/pages/connect'))

// Uploads continue while the person visits other pages.
const Providers = () => <ToastProvider><UploadProvider><Outlet /></UploadProvider></ToastProvider>
const Loading = () => <Suspense fallback={<SkeletonRows />}><Outlet /></Suspense>

// The server refuses these changes too. This only avoids a screen where nothing works.
function WriterOnly() {
  const { user } = useSession()
  return user.can_write ? <Outlet /> : <EmptyState icon={Lock} title="Seu perfil é só de consulta">Peça a um administrador ou operador para fazer esta mudança.</EmptyState>
}

/** Sends an old address to the new one with the same filters. */
function Moved({ to }) {
  const { search } = useLocation()
  return <Navigate to={to + search} replace />
}

/** The drawn maps come first. Paths, suggestions and the automatic map keep their addresses. */
function MapRoute() {
  const [params] = useSearchParams()
  if (params.get('modo')) return <MapPage />
  // The mode stays in the address after the path is closed.
  if (params.get('caminho') || params.get('novo')) return <Navigate to={`?${params}&modo=automatico`} replace />
  return <TopologyPage />
}

export default function App() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/tv" element={<Suspense><TVPage /></Suspense>} />
      <Route element={<ProtectedRoute />}>
        <Route element={<Providers />}>
          <Route path="network/autorizar" element={<div className="net" style={{ minHeight: '100dvh' }}><Suspense><AuthorizePage /></Suspense></div>} />
          <Route element={<AppShell />}>
            <Route element={<Loading />}>
              <Route index element={<OverviewPage />} />
              <Route path="network/equipamentos" element={<DevicesPage />} />
              <Route path="network/equipamentos/:id" element={<DevicePage />} />
              <Route path="network/mapa" element={<MapRoute />} />
              <Route path="network/ips" element={<IpamPage />} />
              <Route path="network/busca" element={<SearchPage />} />
              <Route path="network/ia" element={<Navigate to="/network/ia/casos" replace />} />
              <Route path="network/ia/casos" element={<CasesPage />} />
              <Route path="network/ia/casos/:id" element={<CasePage />} />
              <Route path="network/ia/achados" element={<FindingsPage />} />
              <Route path="network/ia/fila" element={<QueuePage />} />
              <Route path="network/ia/conexoes" element={<ConnectionsPage />} />
              <Route path="network/ia/conectar" element={<ConnectPage />} />
              <Route element={<WriterOnly />}>
                <Route path="network/equipamentos/novo" element={<NewDevicePage />} />
                <Route path="network/equipamentos/:id/editar" element={<EditDevicePage />} />
                <Route path="nodes/new" element={<Moved to="/network/equipamentos/novo" />} />
                <Route path="nodes/import" element={<Navigate to="/network/equipamentos/novo?modo=csv" replace />} />
                <Route path="nodes/:id/edit" element={<NodeRedirect to="/editar" />} />
                <Route path="network/enviar" element={<UploadPage />} />
                <Route path="network/conferir/:id" element={<ReviewPage />} />
              </Route>
              <Route path="settings" element={<Navigate to="/settings/profile" replace />} />
              <Route path="settings/:tab" element={<SettingsPage />} />
              {/* Addresses from when backups and the network were separate areas. */}
              <Route path="network" element={<Navigate to="/" replace />} />
              <Route path="network/chat" element={<Navigate to="/network/ia/conexoes" replace />} />
              <Route path="network/configuracoes" element={<Navigate to="/settings" replace />} />
              <Route path="network/achados" element={<Moved to="/network/ia/achados" />} />
              <Route path="network/conectar" element={<Moved to="/network/ia/conectar" />} />
              <Route path="settings/ia" element={<Navigate to="/network/ia/conexoes" replace />} />
              <Route path="nodes" element={<Navigate to="/network/equipamentos" replace />} />
              <Route path="nodes/:id" element={<NodeRedirect />} />
              <Route path="*" element={<NotFoundPage />} />
            </Route>
          </Route>
        </Route>
      </Route>
    </Routes>
  )
}
