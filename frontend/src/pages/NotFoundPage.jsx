import { Link } from 'react-router'

export function NotFoundPage() {
  return <div className="react-not-found"><span className="dashboard-eyebrow">404 · Página não encontrada</span><h1>Esta página não existe</h1><p>O endereço pode ter mudado.</p><Link to="/" className="btn btn-primary">Voltar para a visão geral</Link></div>
}
