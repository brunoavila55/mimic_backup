import { SearchX } from 'lucide-react'
import { lazy, Suspense } from 'react'
import { Link, Route, Routes } from 'react-router'
import { buttonClass, EmptyState, SkeletonRows } from './components/ui'

const OverviewPage = lazy(() => import('./pages/overview'))
const FindingsPage = lazy(() => import('./pages/findings'))
const DevicesPage = lazy(() => import('./pages/devices'))
const DevicePage = lazy(() => import('./pages/device'))
const MapPage = lazy(() => import('./pages/map'))
const SettingsPage = lazy(() => import('./pages/settings'))
const UploadPage = lazy(() => import('./pages/upload'))
const ReviewPage = lazy(() => import('./pages/review'))
const ConnectPage = lazy(() => import('./pages/connect'))

function NotFound() {
  return (
    <EmptyState icon={SearchX} title="Página não encontrada" action={<Link to="/network" className={buttonClass('primary')}>Ir para a rede</Link>}>
      O endereço pode ter mudado.
    </EmptyState>
  )
}

/** Map, findings and AI connections, inside Mimic's workspace. */
export function NetworkRoutes() {
  return (
    <Suspense fallback={<SkeletonRows />}>
      <Routes>
        <Route index element={<OverviewPage />} />
        <Route path="achados" element={<FindingsPage />} />
        <Route path="equipamentos" element={<DevicesPage />} />
        <Route path="equipamentos/:id" element={<DevicePage />} />
        <Route path="mapa" element={<MapPage />} />
        <Route path="configuracoes" element={<SettingsPage />} />
        <Route path="enviar" element={<UploadPage />} />
        <Route path="conferir/:id" element={<ReviewPage />} />
        <Route path="conectar" element={<ConnectPage />} />
        <Route path="*" element={<NotFound />} />
      </Routes>
    </Suspense>
  )
}
