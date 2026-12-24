import { lazy, Suspense } from 'react'
import { Navigate, Outlet, Route, Routes } from 'react-router'
import { ProtectedRoute } from './routes/ProtectedRoute'
import { AppShell } from './layouts/AppShell'
import { DashboardPage } from './pages/DashboardPage'
import { LoginPage } from './pages/LoginPage'
import { NodeDetailsPage } from './pages/NodeDetailsPage'
import { NodesPage } from './pages/NodesPage'
import { NotFoundPage } from './pages/NotFoundPage'
import { SettingsPage } from './pages/SettingsPage'
import { NetworkRoutes } from './network/NetworkRoutes'
import { ToastProvider } from './network/components/ui'
import { UploadProvider } from './network/lib/uploads'

const AuthorizePage = lazy(() => import('./network/pages/authorize'))

// Uploads continue while the person visits other pages.
const NetworkProviders = () => <ToastProvider><UploadProvider><Outlet /></UploadProvider></ToastProvider>

export default function App() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route element={<ProtectedRoute />}>
        <Route element={<NetworkProviders />}>
        <Route path="network/autorizar" element={<div className="net" style={{ minHeight: '100dvh' }}><Suspense><AuthorizePage /></Suspense></div>} />
        <Route element={<AppShell />}>
          <Route index element={<DashboardPage />} />
          <Route path="nodes" element={<NodesPage />} />
          <Route path="nodes/:id" element={<NodeDetailsPage />} />
          <Route path="settings" element={<Navigate to="/settings/profile" replace />} />
          <Route path="settings/:tab" element={<SettingsPage />} />
          <Route path="network/*" element={<NetworkRoutes />} />
          <Route path="*" element={<NotFoundPage />} />
        </Route>
        </Route>
      </Route>
    </Routes>
  )
}
