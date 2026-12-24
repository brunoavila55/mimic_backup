# Fixtures sintéticas (`testdata/`)

Todos os arquivos desta pasta são **totalmente sintéticos**, gerados para testes de mascaramento, upload e análise pelo Claude Code. Nenhum dado real de cliente, equipamento ou segredo foi usado.

- **Endereços IP:** apenas blocos de documentação (RFC 5737 e RFC 3849): `192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24` e `2001:db8::/32`.
- **ASNs:** apenas faixa de documentação (RFC 5398): `64496`–`64511` (`64500` provedor, `64496` Operadora Alfa, `64497` Operadora Beta, `64498` PTT Exemplo).
- **Segredos:** gerados aleatoriamente apenas para teste (com exceção da community conhecida `public`). Ao lado de cada `.txt` existe um `<nome>.secrets.json` com:
  - `secrets`: valores que **não** podem aparecer na saída mascarada (incluindo partes e valor concatenado quando há continuação de linha com `\`);
  - `not_secrets`: identificadores, IPs, interfaces e nomes que **devem** sobreviver ao mascaramento.

## Topologia entre os equipamentos

| Equipamento | Marca / formato | Loopback | Enlaces principais |
|---|---|---|---|
| `borda-01` | MikroTik RouterOS v6 (`mikrotik_v6`) | `192.0.2.1/32` | `sfp-sfpplus1` ↔ `ne-core-01` `100GE0/1/0` (`192.0.2.16/30`), `sfp-sfpplus2` ↔ `core-01` `sfp28-3` (`192.0.2.28/30`, backup), `sfp-sfpplus3` ↔ Operadora Alfa AS `64496` (`198.51.100.0/30`) |
| `ne-core-01` | Huawei NE8000 VRP (`huawei_vrp`) | `192.0.2.4/32` | `100GE0/1/0` ↔ `borda-01`, `100GE0/1/1` ↔ `core-01` `sfp28-1` (`192.0.2.20/30`), `100GE0/1/2` ↔ Operadora Beta AS `64497` (`198.51.100.4/30`), `100GE0/1/3` ↔ PTT Exemplo AS `64498` (`198.51.100.8/29`) |
| `core-01` | MikroTik RouterOS v7 (`mikrotik_v7`) | `192.0.2.2/32` | `sfp28-1` ↔ `ne-core-01`, `sfp28-2` ↔ `bng-01` `sfp28-1` (`192.0.2.24/30`), `sfp28-3` ↔ `borda-01` (backup) |
| `bng-01` | MikroTik RouterOS v7 (`mikrotik_v7`) | `192.0.2.3/32` | `sfp28-1` ↔ `core-01`, `sfp28-2` ↔ `sw-agg-01` `XGigabitEthernet0/0/1` (trunk VLANs 99, 200, 300) |
| `sw-agg-01` | Huawei S6730 VRP (`huawei_switch`) | `192.0.2.5/32` | `XGigabitEthernet0/0/1` ↔ `bng-01` (trunk 99, 200, 300, 400), `XGigabitEthernet0/0/2` ↔ `olt-01` `0/19/0` (trunk 99, 200, 300), `XGigabitEthernet0/0/3` ↔ `radio-01` `eth0` (trunk 99, 350) |
| `olt-01` | Huawei MA5800 (`huawei_olt`) | `192.0.2.6/32` | `0/19/0` ↔ `sw-agg-01` (VLANs 99, 200, 300) |
| `radio-01` | Desconhecida / AirLinkOS (`desconhecida`) | — (`192.0.2.199/26` na VLAN 99) | `eth0` ↔ `sw-agg-01` `XGigabitEthernet0/0/3` (VLANs 99, 350) |

## Problemas plantados propositalmente

| # | Categoria | Problema | Arquivo e linha |
|---|---|---|---|
| 1 | MTU | Divergência de MTU no enlace `ne-core-01` ↔ `core-01`: `9000` de um lado e `1500` do outro | `testdata/huawei_vrp/ne-core-01.txt:71-74` (`mtu 9000`) e `testdata/mikrotik_v7/core-01.txt:12` (`mtu=1500`) |
| 2 | Camada 2 | VLAN `400` (`CORP-CLIENTE`) configurada no trunk do `sw-agg-01` para o `bng-01`, mas ausente no `bng-01` | `testdata/huawei_switch/sw-agg-01.txt:8` e `:68`; ausente em `testdata/mikrotik_v7/bng-01.txt:27-29` |
| 3 | Segurança | Serviços de gerência expostos sem restrição de IP (`winbox`, `telnet` e `api`) | `testdata/mikrotik_v6/borda-01.txt:80`, `:84` e `:85` |
| 4 | Segurança | SNMP com community `public` sem ACL restritiva (`0.0.0.0/0` na borda e sem ACL na OLT) | `testdata/mikrotik_v6/borda-01.txt:38` e `testdata/huawei_olt/olt-01.txt:89` |
| 5 | Roteamento | Peer BGP da Operadora Beta (AS `64497`) sem `route-policy` de entrada/saída e sem `route-limit` | `testdata/huawei_vrp/ne-core-01.txt:115-116` e `:127` |
| 6 | Segurança | Mesma senha local usada para o usuário `noc-backup` em dois equipamentos (correlação pelo HMAC mascarado) | `testdata/mikrotik_v6/borda-01.txt:50` e `testdata/mikrotik_v7/core-01.txt:56` |
| 7 | MTU | Perfis PPPoE com `change-tcp-mss=no` e sem regra `change-mss` em `/ip firewall mangle` | `testdata/mikrotik_v7/bng-01.txt:35-36` |
| 8 | Segurança | Resolvedor DNS aberto (`allow-remote-requests=yes`) sem regra de bloqueio na porta 53 vinda do trânsito | `testdata/mikrotik_v6/borda-01.txt:62` |
| 9 | IPv6 | Endereçamento e roteamento IPv6 ativos sem nenhum `/ipv6 firewall filter` | `testdata/mikrotik_v6/borda-01.txt:57-60` e `testdata/mikrotik_v7/core-01.txt:63-65` |
| 10 | Operação | NTP e syslog remoto desativados no rádio (e syslog remoto ausente na borda) | `testdata/desconhecida/radio-01.txt:14` e `:16`; ausente em `testdata/mikrotik_v6/borda-01.txt` |

## Casos especiais de mascaramento cobertos

- `testdata/mikrotik_v7/bng-01.txt`: PPPoE, RADIUS (inclusive com valor quebrado por `\` nas linhas 52–53), WireGuard (`private-key` e `preshared-key`), Wi-Fi PSK, IPsec PSK, comentário com senha (linha 48), script com token em URL (linha 101) e script com string quebrada por `\` (linhas 102–103).
- `testdata/huawei_vrp/ne-core-01.txt`: `snmp-agent community ... cipher`, `local-user ... irreversible-cipher`, `password simple`, `ospf authentication-mode md5 ... cipher` e `bgp peer ... password cipher`.
- `testdata/huawei_switch/sw-agg-01.txt`: `snmp-agent community ... cipher`, `irreversible-cipher`, `password simple` e `ssh key-string`.
- `testdata/huawei_olt/olt-01.txt`: sintaxe MA5800 com `password-auth` de ONT, senha PPPoE de ONT, `irreversible-cipher` e SNMP (`public` e `cipher`).
- `testdata/desconhecida/radio-01.txt`: formato genérico chave/valor com `wpa_psk`, `snmp.community`, `auth.admin.password`, `auth.radius.secret` e `api.key`.
