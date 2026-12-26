import { lazy, Suspense } from 'react'
import { Lock } from 'lucide-react'
import { Navigate, Outlet, Route, Routes } from 'react-router'
import { ProtectedRoute } from './routes/ProtectedRoute'
import { AppShell } from './layouts/AppShell'
import { LoginPage } from './pages/LoginPage'
import { NotFoundPage } from './pages/NotFoundPage'
import { EmptyState, SkeletonRows, ToastProvider } from './network/components/ui'
import { useSession } from './network/lib/session'
import { UploadProvider } from './network/lib/uploads'
import { ChatProvider } from './network/lib/chat'

const AuthorizePage = lazy(() => import('./network/pages/authorize'))
const OverviewPage = lazy(() => import('./network/pages/overview'))
const IpamPage = lazy(() => import('./network/pages/ipam'))
const FindingsPage = lazy(() => import('./network/pages/findings'))
const DevicesPage = lazy(() => import('./network/pages/devices'))
const DevicePage = lazy(() => import('./network/pages/device'))
const NodeRedirect = lazy(() => import('./network/pages/node-redirect'))
const MapPage = lazy(() => import('./network/pages/map'))
const SettingsPage = lazy(() => import('./network/pages/settings'))
const UploadPage = lazy(() => import('./network/pages/upload'))
const ReviewPage = lazy(() => import('./network/pages/review'))
const ConnectPage = lazy(() => import('./network/pages/connect'))
const ChatPage = lazy(() => import('./network/pages/chat'))

// Uploads and answers continue while the person visits other pages.
const Providers = () => <ToastProvider><UploadProvider><ChatProvider><Outlet /></ChatProvider></UploadProvider></ToastProvider>
const Loading = () => <Suspense fallback={<SkeletonRows />}><Outlet /></Suspense>

// The server refuses these changes too. This only avoids a screen where nothing works.
function WriterOnly() {
  const { user } = useSession()
  return user.can_write ? <Outlet /> : <EmptyState icon={Lock} title="Seu perfil é só de consulta">Peça a um administrador ou operador para enviar ou conferir backups.</EmptyState>
}

export default function App() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route element={<ProtectedRoute />}>
        <Route element={<Providers />}>
          <Route path="network/autorizar" element={<div className="net" style={{ minHeight: '100dvh' }}><Suspense><AuthorizePage /></Suspense></div>} />
          <Route element={<AppShell />}>
            <Route element={<Loading />}>
              <Route index element={<OverviewPage />} />
              <Route path="network/equipamentos" element={<DevicesPage />} />
              <Route path="network/equipamentos/:id" element={<DevicePage />} />
              <Route path="network/mapa" element={<MapPage />} />
              <Route path="network/ips" element={<IpamPage />} />
              <Route path="network/achados" element={<FindingsPage />} />
              <Route path="network/chat" element={<ChatPage />} />
              <Route element={<WriterOnly />}>
                <Route path="network/enviar" element={<UploadPage />} />
                <Route path="network/conferir/:id" element={<ReviewPage />} />
              </Route>
              <Route path="network/conectar" element={<ConnectPage />} />
              <Route path="settings" element={<Navigate to="/settings/profile" replace />} />
              <Route path="settings/:tab" element={<SettingsPage />} />
              {/* Addresses from when backups and the network were separate areas. */}
              <Route path="network" element={<Navigate to="/" replace />} />
              <Route path="network/configuracoes" element={<Navigate to="/settings/ia" replace />} />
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
