// Stored values stay in English because the code compares them. Only the screen text is translated.
const labels = {
  administrator: 'Administrador', operator: 'Operador', auditor: 'Auditor', viewer: 'Só consulta',
  success: 'Sucesso', error: 'Erro', warning: 'Aviso', info: 'Informação', pending: 'Pendente',
  partial: 'Parcial', never: 'Nunca', exported: 'Enviado', unavailable: 'Sem backup',
  auth: 'Acesso', alert: 'Alerta', backup: 'Backup', credential: 'Credencial', export: 'Envio',
  network: 'Rede', node: 'Equipamento', routine: 'Rotina', sftp: 'SFTP', system: 'Sistema', user: 'Usuário',
  telegram: 'Telegram', webhook: 'Webhook',
}

export function label(value) {
  return labels[String(value ?? '').toLowerCase()] || value
}
