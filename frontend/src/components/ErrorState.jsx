import { Icon } from './Icons'

export function ErrorState({ error, onRetry, title = 'Não foi possível abrir esta tela' }) {
  return <div className="react-state react-state-error" role="alert">
    <span className="react-state-icon"><Icon name="alert" size={22}/></span>
    <strong>{title}</strong>
    <small>{error?.message || 'Aconteceu um erro inesperado.'}</small>
    {onRetry && <button type="button" className="btn btn-secondary btn-sm" onClick={onRetry}>Tentar de novo</button>}
  </div>
}
