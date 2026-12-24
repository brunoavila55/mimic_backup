export function LoadingState({ label = 'Carregando' }) {
  return <div className="react-state" role="status"><span className="react-spinner"/><strong>{label}</strong><small>Aguarde um momento.</small></div>
}

export function LoadingScreen({ label }) {
  return <main className="react-screen-center"><img src="/static/img/logo.svg" alt=""/><LoadingState label={label} /></main>
}
