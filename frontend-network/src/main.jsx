import { createRoot } from 'react-dom/client'
import { App } from './app'
import { applyTheme } from './lib/theme'
import './styles/app.css'

applyTheme()

// npm run demo: example data in the browser, without a backend. Not part of the production build.
if (import.meta.env.VITE_DEMO) {
  const { startDemo } = await import('./dev/demo')
  startDemo()
}
createRoot(document.getElementById('root')).render(<App />)
