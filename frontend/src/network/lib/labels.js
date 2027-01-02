// Names shown for the domain values. Order matters: lists follow it.
export const SEVERITIES = ['critica', 'alta', 'media', 'baixa', 'info']
export const severityLabel = { critica: 'Crítica', alta: 'Alta', media: 'Média', baixa: 'Baixa', info: 'Info' }

export const STATUSES = ['aberto', 'confirmado', 'risco_aceito', 'falso_positivo', 'resolvido']
export const statusLabel = {
  aberto: 'Aberto',
  confirmado: 'Confirmado',
  risco_aceito: 'Risco aceito',
  falso_positivo: 'Falso positivo',
  resolvido: 'Resolvido',
}
export const confidenceLabel = { alta: 'Confiança alta', media: 'Confiança média', baixa: 'Confiança baixa' }

// What can be asked to a device, in the words of the cases.
export const checkLabel = {
  log: 'Log', relogio: 'Relógio', recursos: 'Recursos', processador: 'Processador', saude: 'Temperatura e energia', interfaces: 'Estado das portas', erros_portas: 'Erros das portas',
  enderecos: 'Endereços IP', vizinhos: 'Vizinhos', arp: 'Tabela ARP', ospf: 'OSPF', bgp: 'BGP', rota_padrao: 'Rota padrão', rota: 'Rota para', ping: 'Ping para',
  trafego: 'Tráfego da porta', porta: 'Link e sinal da porta', sessoes_ppp: 'Clientes conectados', conexoes: 'Conexões', comando: '',
}

export const ROLES = ['core', 'borda', 'bng', 'cgnat', 'acesso', 'olt', 'switch', 'cpe', 'outro']
export const roleLabel = {
  core: 'Core',
  borda: 'Borda',
  bng: 'BNG',
  cgnat: 'CGNAT',
  acesso: 'Acesso',
  olt: 'OLT',
  switch: 'Switch',
  cpe: 'CPE',
  outro: 'Outro',
}

export const readingLabel = {
  sem_backup: 'Sem backup',
  aguardando_liberacao: 'Conferir senhas',
  pendente: 'Na fila',
  lendo: 'Lendo agora',
  parcial: 'Lido em parte',
  lido: 'Lido',
  oculto: 'Oculto da IA',
}

// How the SSH backup of a device is going. "manual" is a device that Mimic does not reach.
export const collectionLabel = {
  em_dia: 'Em dia',
  atrasado: 'Atrasado',
  falhou: 'Falhou',
  sem_backup: 'Sem backup',
  pausado: 'Pausado',
  manual: 'Manual',
}

const vendors = {
  mikrotik: 'MikroTik',
  huawei: 'Huawei',
  huawei_olt: 'Huawei OLT',
  cisco: 'Cisco',
  juniper: 'Juniper',
  hillstone: 'Hillstone',
  zte: 'ZTE',
  fiberhome: 'FiberHome',
  datacom: 'Datacom',
  intelbras: 'Intelbras',
  ubiquiti: 'Ubiquiti',
}
export const VENDORS = Object.keys(vendors)
export const vendorLabel = (v) => vendors[v] ?? (v || 'Marca não reconhecida')

export const LINK_KINDS = ['fibra', 'radio', 'cabo', 'transporte', 'vpn', 'outro']
export const linkKindLabel = {
  fibra: 'Fibra',
  radio: 'Rádio',
  cabo: 'Cabo',
  transporte: 'Transporte',
  vpn: 'VPN',
  outro: 'Não informado',
}
export const LINK_ROLES = ['principal', 'backup', 'agregado']
export const linkRoleLabel = { principal: 'Principal', backup: 'Backup', agregado: 'Agregado' }

export const itemKindLabel = {
  interface: 'Interfaces',
  ip: 'Endereços IP',
  vlan: 'VLANs',
  rota: 'Rotas',
  peer_bgp: 'Peers BGP',
  ospf: 'OSPF',
  servico: 'Serviços',
  firewall: 'Firewall',
  outro: 'Outros',
}

export const holdLabel = {
  escolher_equipamento: 'Diga de qual equipamento é',
  marca_nova: 'Primeiro arquivo desta marca',
  trecho_suspeito: 'Tem trecho que parece senha',
}
