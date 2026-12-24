import { SearchX } from 'lucide-react'
import { Link } from 'react-router'
import { buttonClass, EmptyState } from '../network/components/ui'
import { useTitle } from '../network/lib/hooks'

export function NotFoundPage() {
  useTitle('Página não encontrada')
  return (
    <EmptyState icon={SearchX} title="Esta página não existe" action={<Link to="/" className={buttonClass('primary')}>Voltar para a visão geral</Link>}>
      O endereço pode ter mudado.
    </EmptyState>
  )
}
