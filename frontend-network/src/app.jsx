import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { SearchX } from 'lucide-react'
import { lazy, Suspense } from 'react'
import { BrowserRouter, Link, Route, Routes } from 'react-router'
import { buttonClass, EmptyState, ToastProvider } from './components/ui'
import { Shell } from './layout/shell'
import { SessionProvider, useSession } from './lib/session'
import { UploadProvider } from './lib/uploads'
import FindingsPage from './pages/findings'
import LoginPage from './pages/login'

const OverviewPage = lazy(() => import('./pages/overview'))
const DevicesPage = lazy(() => import('./pages/devices'))
const DevicePage = lazy(() => import('./pages/device'))
const MapPage = lazy(() => import('./pages/map'))
const SettingsPage = lazy(() => import('./pages/settings'))
const UploadPage = lazy(() => import('./pages/upload'))
const ReviewPage = lazy(() => import('./pages/review'))
const ConnectPage = lazy(() => import('./pages/connect'))
const AuthorizePage = lazy(() => import('./pages/authorize'))

const makeClient = () =>
  new QueryClient({
    defaultOptions: {
      queries: {
        staleTime: 10_000,
        retry: (n, e) => n < 2 && (e.status === 0 || e.status >= 500),
      },
    },
  })

function NotFound() {
  return (
    <EmptyState icon={SearchX} title="Página não encontrada" action={<Link to="/" className={buttonClass('primary')}>Ir para a Visão geral</Link>}>
      O endereço pode ter mudado.
    </EmptyState>
  )
}

function Screens() {
  const { status } = useSession()
  if (status === 'loading') return null
  if (status !== 'ready') return <LoginPage />
  return (
    <UploadProvider>
      <Routes>
        <Route path="autorizar" element={<Suspense><AuthorizePage /></Suspense>} />
        <Route element={<Shell />}>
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
        </Route>
      </Routes>
    </UploadProvider>
  )
}

export function App({ client = makeClient() }) {
  return (
    <QueryClientProvider client={client}>
      <ToastProvider>
        <SessionProvider>
          <BrowserRouter basename="/network">
            <Screens />
          </BrowserRouter>
        </SessionProvider>
      </ToastProvider>
    </QueryClientProvider>
  )
}
