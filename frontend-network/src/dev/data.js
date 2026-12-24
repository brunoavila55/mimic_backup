// Synthetic network used by `npm run demo` and by the tests. Documentation IPs only.
const now = Date.now()
const ago = (h) => new Date(now - h * 3600_000).toISOString()

export const sites = ['Centro', 'Alto da Serra', 'Vila Nova', 'Distrito Industrial', 'Porto', 'Fazendinha'].map((name, i) => ({ id: i + 1, name }))

const seed = [
  ['core-01', 'mikrotik', 'CCR2216-1G-12XS-2XQ', '7.18.2', 'core', 1, 'lido'],
  ['core-02', 'mikrotik', 'CCR2216-1G-12XS-2XQ', '7.18.2', 'core', 1, 'lido'],
  ['borda-01', 'mikrotik', 'CCR2116-12G-4S+', '6.49.17', 'borda', 1, 'lido'],
  ['borda-02', 'huawei', 'NE8000-M4', 'V800R022', 'borda', 5, 'parcial'],
  ['operadora-a', '', '', '', 'outro', null, 'sem_backup'],
  ['operadora-b', '', '', '', 'outro', null, 'sem_backup'],
  ['bng-01', 'mikrotik', 'CCR2116-12G-4S+', '7.16.1', 'bng', 1, 'lido'],
  ['bng-02', 'huawei', 'NE40E-X3', 'V800R021', 'bng', 2, 'lendo'],
  ['cgnat-01', 'mikrotik', 'CCR2216-1G-12XS-2XQ', '7.18.2', 'cgnat', 1, 'pendente'],
  ['sw-agg-centro', 'huawei', 'S6730-H48X6C', 'V200R022', 'switch', 1, 'lido'],
  ['sw-agg-serra', 'huawei', 'S6730-H48X6C', 'V200R022', 'switch', 2, 'pendente'],
  ['olt-centro-01', 'huawei_olt', 'MA5800-X7', 'V100R021', 'olt', 1, 'aguardando_liberacao'],
]
const extraRoles = ['olt', 'switch', 'acesso', 'acesso', 'acesso', 'switch']
const devicesRaw = [...seed]
export function buildDevices(total) {
  const list = devicesRaw.map((d) => d.slice())
  for (let i = list.length; i < total; i++) {
    const site = 1 + (i % 6)
    const role = extraRoles[i % extraRoles.length]
    const reading = ['pendente', 'pendente', 'lido', 'sem_backup', 'pendente', 'aguardando_liberacao'][(i * 7) % 6]
    list.push([`${role === 'acesso' ? 'rb' : role === 'olt' ? 'olt' : 'sw'}-${sites[site - 1].name.toLowerCase().split(' ')[0]}-${String(i).padStart(2, '0')}`, i % 4 === 0 ? 'huawei' : 'mikrotik', i % 4 === 0 ? 'S5735-L24' : 'RB5009UG+S+', i % 4 === 0 ? 'V200R021' : '7.16.1', role, site, reading])
  }
  return list.map(([name, vendor, model, os_version, role, site_id, reading], i) => ({
    id: i + 1,
    name,
    vendor,
    model,
    os_version,
    serial: vendor ? `HX${100200 + i * 37}` : '',
    hostname: vendor ? name : '',
    role,
    site_id,
    site_name: site_id ? sites[site_id - 1].name : null,
    reading,
    coverage: reading === 'lido' ? 100 : reading === 'parcial' ? 64 : reading === 'lendo' ? 38 : 0,
    open_findings: 0,
    worst_severity: null,
    last_backup_at: reading === 'sem_backup' ? null : ago(8 + ((i * 53) % 1400)),
    current_backup_id: reading === 'sem_backup' ? null : 100 + i + 1,
    path_kind: null,
    link_count: 0,
  }))
}

export const ref = (d) => ({ id: d.id, name: d.name, role: d.role, vendor: d.vendor })

export const linkSeed = [
  [1, 'sfp28-1', 2, 'sfp28-1', 'fibra', 'principal', 25000, 'confirmada'],
  [1, 'sfp-sfpplus1', 3, 'sfp-sfpplus1', 'fibra', 'principal', 10000, 'confirmada'],
  [2, 'sfp-sfpplus1', 4, 'GigabitEthernet0/1/0', 'fibra', 'principal', 10000, 'confirmada'],
  [3, 'sfp-sfpplus4', 5, '', 'transporte', 'principal', 10000, 'confirmada'],
  [4, 'GigabitEthernet0/1/4', 6, '', 'transporte', 'principal', 10000, 'confirmada'],
  [1, 'sfp-sfpplus3', 7, 'sfp-sfpplus1', 'fibra', 'principal', 10000, 'confirmada'],
  [2, 'sfp-sfpplus3', 8, 'GigabitEthernet0/2/0', 'fibra', 'principal', 10000, 'confirmada'],
  [7, 'sfp-sfpplus2', 9, 'sfp28-1', 'cabo', 'principal', 10000, 'confirmada'],
  [7, 'sfp-sfpplus3', 10, 'XGigabitEthernet0/0/1', 'fibra', 'principal', 10000, 'confirmada'],
  [8, 'GigabitEthernet0/2/4', 11, 'XGigabitEthernet0/0/1', 'radio', 'principal', 1000, 'confirmada'],
  [10, 'XGigabitEthernet0/0/4', 12, 'ethernet 0/9/0', 'fibra', 'principal', 10000, 'confirmada'],
  [10, 'XGigabitEthernet0/0/8', 11, 'XGigabitEthernet0/0/8', 'outro', 'backup', null, 'sugerida', 'IPs na mesma sub-rede ponto a ponto: 198.51.100.41/30 e 198.51.100.42/30'],
  [3, 'ether1', 9, 'ether1', 'outro', 'principal', null, 'sugerida', 'A descrição de ether1 em borda-01 cita cgnat-01'],
]

export const pathSeed = [
  ['Saída principal', 'principal', [1, 3, 5]],
  ['Assinantes do Centro', 'principal', [10, 7, 1, 3, 5]],
  ['Saída reserva', 'reserva', [1, 2, 4, 6]],
]

const ros = `# 2026-12-23 03:10:12 by RouterOS 6.49.17
# software id = EXEM-PLO1
#
# model = CCR2116-12G-4S+
# serial number = HX100274
/interface bridge
add name=lo-bgp protocol-mode=none
/interface ethernet
set [ find default-name=ether1 ] comment="cgnat-01 gerencia"
set [ find default-name=sfp-sfpplus1 ] comment="core-01" mtu=1500
set [ find default-name=sfp-sfpplus4 ] comment="operadora-a" l2mtu=9216 mtu=9000
/interface vlan
add interface=sfp-sfpplus4 name=vlan-transito vlan-id=310
/ip address
add address=192.0.2.2/30 interface=sfp-sfpplus1 network=192.0.2.0
add address=198.51.100.2/30 interface=vlan-transito network=198.51.100.0
add address=203.0.113.1/32 interface=lo-bgp network=203.0.113.1
/ip firewall filter
add action=accept chain=input connection-state=established,related
add action=accept chain=input protocol=icmp
add action=accept chain=input dst-port=8291 protocol=tcp
/ip service
set telnet disabled=no
set www disabled=yes
set winbox port=8291
/routing bgp instance
set default as=64500 router-id=203.0.113.1
/routing bgp peer
add name=operadora-a remote-address=198.51.100.1 remote-as=64496 tcp-md5-key=[SEGREDO:chave:9f31c0aa]
/snmp community
set [ find default=yes ] addresses=0.0.0.0/0 name=[SEGREDO:community:41d7e2b9]
/system identity
set name=borda-01
/user
add group=full name=noc password=[SEGREDO:senha:c07a55e1]`.split('\n')

export function configText(deviceName) {
  const lines = ros.slice()
  lines[lines.indexOf('set name=borda-01')] = `set name=${deviceName}`
  for (let i = 1; lines.length < 1200; i++) lines.push(`/queue simple add max-limit=300M/300M name=assinante-${i} target=203.0.113.${i % 254}/32`)
  return lines
}

export const findingSeed = [
  {
    title: 'Winbox e Telnet abertos para a internet na borda',
    severity: 'critica',
    category: 'seguranca',
    confidence: 'alta',
    devices: [3],
    description: 'A porta 8291 (Winbox) aceita conexão de qualquer origem no firewall de input, e o Telnet está ativo. Não há regra de bloqueio no fim da cadeia input.',
    impact: 'Qualquer pessoa na internet pode tentar senha no roteador que faz a saída principal. Se alguém entrar, pode derrubar ou desviar o tráfego de todos os clientes.',
    fix_commands: '/ip firewall address-list add list=gerencia address=192.0.2.128/25\n/ip firewall filter set [find chain=input dst-port=8291] src-address-list=gerencia\n/ip service set telnet disabled=yes\n/ip firewall filter add chain=input action=drop in-interface=vlan-transito comment="bloqueia input da internet"',
    undo_commands: '/ip firewall filter remove [find comment="bloqueia input da internet"]\n/ip firewall filter set [find chain=input dst-port=8291] !src-address-list\n/ip service set telnet disabled=no',
    fix_notes: 'Confira antes se a sua estação está dentro de 192.0.2.128/25.',
    access_risk: true,
    access_risk_note: 'Se a sua estação não estiver na lista gerencia, você perde o acesso ao roteador. Use o Safe Mode.',
    evidences: [
      [3, 21, 21, 'Winbox aceito de qualquer origem'],
      [3, 23, 23, 'Telnet ativo'],
    ],
    age: 5,
  },
  {
    title: 'Sessão BGP com a operadora A sem filtro de entrada nem de saída',
    severity: 'critica',
    category: 'roteamento',
    confidence: 'alta',
    devices: [3],
    description: 'O peer operadora-a não tem in-filter nem out-filter. Todos os prefixos recebidos são aceitos e tudo o que está na tabela BGP pode ser anunciado.',
    impact: 'Pode causar vazamento de rotas entre operadoras e fazer a sua rede virar trânsito, com saturação da saída.',
    fix_commands: '/routing filter add chain=op-a-out prefix=203.0.113.0/24 action=accept\n/routing filter add chain=op-a-out action=discard\n/routing bgp peer set [find name=operadora-a] out-filter=op-a-out',
    undo_commands: '/routing bgp peer set [find name=operadora-a] out-filter=""\n/routing filter remove [find chain=op-a-out]',
    access_risk: true,
    access_risk_note: 'A sessão BGP pode reiniciar. Faça em janela de manutenção.',
    evidences: [[3, 29, 29, 'Peer sem in-filter e out-filter']],
    age: 5,
  },
  {
    title: 'MTU diferente entre core-01 e borda-01',
    severity: 'alta',
    category: 'mtu',
    confidence: 'alta',
    devices: [1, 3],
    description: 'A ponta em core-01 usa MTU 9000 e a ponta em borda-01 usa 1500 na mesma ligação.',
    impact: 'Pode causar perda de pacotes grandes e adjacência OSPF presa em ExStart.',
    fix_commands: '/interface ethernet set [find default-name=sfp-sfpplus1] mtu=9000',
    undo_commands: '/interface ethernet set [find default-name=sfp-sfpplus1] mtu=1500',
    access_risk: true,
    access_risk_note: 'A interface pode reiniciar e interromper a saída principal por alguns segundos.',
    evidences: [
      [1, 9, 9, 'MTU em core-01'],
      [3, 9, 9, 'MTU em borda-01'],
    ],
    age: 6,
  },
  { title: 'A mesma senha de administrador em três equipamentos', severity: 'alta', category: 'seguranca', confidence: 'alta', devices: [3, 7, 9], evidences: [[3, 35, 35, '']], age: 6, status: 'confirmado' },
  { title: 'VLAN 412 existe em sw-agg-centro e falta em olt-centro-01', severity: 'alta', category: 'camada_2', confidence: 'media', devices: [10, 12], evidences: [[10, 12, 12, '']], age: 9 },
  { title: 'PPPoE sem ajuste de MSS no bng-01', severity: 'media', category: 'mtu', confidence: 'media', devices: [7], evidences: [[7, 12, 12, '']], age: 26 },
  { title: 'RADIUS com um único servidor', severity: 'media', category: 'assinantes', confidence: 'alta', devices: [7], evidences: [[7, 30, 30, '']], age: 26 },
  { title: 'SNMP responde a qualquer origem', severity: 'media', category: 'seguranca', confidence: 'alta', devices: [3, 1, 2], evidences: [[3, 31, 31, '']], age: 30 },
  { title: 'Caminho Saída principal não tem segundo enlace até a operadora', severity: 'media', category: 'topologia', confidence: 'media', devices: [3], evidences: [[3, 10, 10, '']], age: 40 },
  { title: 'Equipamento sem servidor NTP', severity: 'baixa', category: 'operacao', confidence: 'alta', devices: [9], evidences: [[9, 1, 1, '']], age: 50 },
  { title: 'Firewall só em IPv4, com IPv6 ativo na borda', severity: 'baixa', category: 'ipv6', confidence: 'baixa', devices: [3], evidences: [[3, 18, 21, '']], age: 60 },
  { title: 'VLANs 77 e 78 sem nenhuma porta', severity: 'info', category: 'camada_2', confidence: 'alta', devices: [10], evidences: [[10, 12, 12, '']], age: 70 },
  { title: 'SSH em porta diferente da padrão', severity: 'info', category: 'seguranca', confidence: 'alta', devices: [2], evidences: [[2, 27, 27, '']], age: 90, status: 'falso_positivo', status_reason: 'É o nosso padrão.' },
].map((f, i) => ({
  id: i + 1,
  description: 'O equipamento está configurado assim no backup atual. Veja o trecho abaixo.',
  impact: 'Pode dificultar o diagnóstico quando houver falha.',
  fix_commands: '',
  undo_commands: '',
  fix_notes: 'A correção depende do desenho da rede. Revise com a equipe antes de mudar.',
  access_risk: false,
  access_risk_note: '',
  status: 'aberto',
  status_reason: '',
  ...f,
  created_at: ago(f.age),
  updated_at: ago(f.age),
}))

export const inventory = [
  ['interface', 'sfp-sfpplus1', { mtu: 1500, descricao: 'core-01' }, 9],
  ['interface', 'sfp-sfpplus4', { mtu: 9000, descricao: 'operadora-a' }, 10],
  ['vlan', 'vlan-transito', { id: 310, interface: 'sfp-sfpplus4' }, 12],
  ['ip', '192.0.2.2/30', { endereco: '192.0.2.2/30', interface: 'sfp-sfpplus1' }, 14],
  ['ip', '198.51.100.2/30', { endereco: '198.51.100.2/30', interface: 'vlan-transito' }, 15],
  ['peer_bgp', 'operadora-a', { endereco_remoto: '198.51.100.1', as_remoto: 64496 }, 29],
  ['servico', 'winbox', { porta: 8291 }, 25],
  ['servico', 'telnet', { ativo: true }, 23],
].map(([kind, name, attributes, line], i) => ({ id: i + 1, kind, name, attributes, presumed: {}, line_start: line, line_end: line }))

export { ago }
