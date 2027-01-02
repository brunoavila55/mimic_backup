<p align="center">
  <img src="docs/assets/mimic-logo.png" alt="Mimic — Backup Systems" width="460">
</p>

<h1 align="center">Mimic Backup Systems</h1>

<p align="center">
  Network configuration backups, version history, a network map, and problem analysis with your own AI.
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-605a8a" alt="License: AGPL-3.0"></a>
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&amp;logoColor=white" alt="Go 1.27">
  <img src="https://img.shields.io/badge/PostgreSQL-19-4169E1?logo=postgresql&amp;logoColor=white" alt="PostgreSQL 19">
  <a href="https://github.com/brunoavila55/mimic_backup/releases"><img src="https://img.shields.io/github/v/release/brunoavila55/mimic_backup?label=release&amp;color=80c451" alt="Latest release"></a>
</p>

<p align="center">
  <a href="#docker-installation">Installation</a> ·
  <a href="#getting-started">Getting started</a> ·
  <a href="#network-map-and-ai-analysis">Network map and AI</a> ·
  <a href="#supported-devices">Supported devices</a> ·
  <a href="#contributing">Contributing</a>
</p>

---

**Mimic** centralizes and automates configuration backups for switches, routers, OLTs, and firewalls accessible over SSH. Track your inventory, backup runs, and device history through a web interface, without collecting files manually or waiting for a failure to discover configuration changes. The same backups draw your network map and let Claude or ChatGPT look for problems, with every password masked.

The interface is in Brazilian Portuguese.

Built for network teams, ISPs, and infrastructure administrators who need to know **what changed, when it changed, and which devices need attention**. Host Mimic on your own infrastructure.

## What's included

| Feature | What you can do |
| --- | --- |
| **SSH backups** | Run manual or automated configuration captures using vendor-specific commands. |
| **Scheduling** | Set schedules per device or reuse backup routines. |
| **History and comparison** | Browse versions and inspect added and removed lines. |
| **Centralized inventory** | Organize devices by vendor, group, and tags, with CSV import and export. |
| **Operations dashboard** | Track failures, devices without recent backups, upcoming runs, and configuration changes. |
| **Reusable credentials** | Share SSH credentials across devices, with AES-GCM encryption at rest. |
| **Network map** | Draw links and main paths between devices, collected over SSH or added by hand. |
| **AI analysis** | Connect your own Claude or ChatGPT account on the web to read the configurations and record findings, with the lines that prove them. |
| **Secret masking** | Passwords, keys, and communities are masked before any AI reads a configuration. |
| **SFTP export** | Synchronize backups with an external destination. |
| **Alerts** | Configure change, failure, and recovery notifications through Webhook or Telegram. |
| **Access control** | Assign permissions to administrators, operators, auditors, and viewers. |
| **Audit logs** | Review activity records and operational events. |

### How it works

1. Add a device, its SSH credential, and a backup routine.
2. Mimic connects over SSH and captures the configuration using the vendor driver.
3. The output is normalized and compared with the latest version using SHA-256.
4. When the configuration changes, a new version is saved in PostgreSQL and becomes available for comparison.
5. Based on your settings, the system sends alerts and exports backups over SFTP.
6. The newest version of each device goes to the network map, masked, ready for AI analysis.

Backups are text snapshots of device configurations. The application does not automatically restore configurations to devices; follow the vendor's procedure to reapply them.

## Supported devices

Mimic includes the following drivers for SSH collection:

| Vendor | Capture command |
| --- | --- |
| **Cisco** | `show running-config` |
| **MikroTik / RouterOS** | `/export` |
| **Huawei** | `display current-configuration` |
| **Juniper / Junos** | `show configuration \| no-more` |
| **Hillstone / StoneOS** | `show configuration running` |

Devices of any other vendor, such as OLTs without a driver, can enter the map with an uploaded or pasted configuration.

Devices must accept SSH connections, and the account used must have permission to run the capture command. Compatibility depends on the device model and operating system version; validate captures in your environment before expanding your inventory.

## Docker installation

### Requirements

- Git, Docker, and Docker Compose available on the server.
- Network access from the Mimic server to devices over SSH.
- Access to the SFTP destination and alert services if you use these integrations.

Compose starts the application and PostgreSQL, with persistent volumes for data and uploads. The Docker image compiles both the backend and frontend during the build.

### 1. Clone the project

```bash
git clone https://github.com/brunoavila55/mimic_backup.git
cd mimic_backup
cp .env.example .env
```

### 2. Configure the environment

Edit `.env` and fill in the two required values:

| Variable | Purpose | Default |
| --- | --- | --- |
| `POSTGRES_PASSWORD` | A strong, unique password for PostgreSQL. | Required |
| `SECRET_KEY` | A key containing at least 32 random characters to encrypt credentials and stored configurations. | Required |
| `EXTERNAL_PORT` | The application port exposed on the server. | `3000` |
| `TZ` | The application and database time zone. | `America/Sao_Paulo` |
| `COOKIE_SECURE` | Set to `true` when serving the application over HTTPS. | `false` |
| `APP_ORIGIN` | The full public URL, such as `https://mimic.example.com`, when using a reverse proxy. | Empty |
| `TRUSTED_PROXIES` | Network of the reverse proxy, such as `172.18.0.0/16`. Without it, everyone behind the proxy shares the same login attempt limit. | Empty |

To generate a random value, run `openssl rand -hex 32`. Run it again to generate the other secret, then copy each result into the corresponding field in `.env`.

> Keep a secure copy of `SECRET_KEY`. Changing or losing this key prevents the application from reading the stored configurations and the SSH, SFTP, and alert credentials, which are encrypted with it.

### 3. Start the application

```bash
docker compose up --build -d
docker compose ps
```

Open **[http://localhost:3000](http://localhost:3000)**, or use your server's address and configured port. To follow startup logs:

```bash
docker compose logs -f app
```

The `/health` endpoint is used by the container healthchecks. See also the [Docker installation guide](DOCKER.md), or [install without Docker](TUTORIAL.md) (in Portuguese).

## Network map and AI analysis

Mimic turns the backups it already collects into a network map that your own AI can read to find problems. It is part of the same screens: each device has one page with its SSH backup, history, inventory, links and findings.

- **Automatic:** the newest successful backup of each node enters the map within seconds. Nothing else to configure.
- **Manual:** you can also add devices without SSH, upload `.txt` files, or paste a configuration.
- **Masked:** passwords, keys, and communities are masked before any AI reads the text. The first file of each vendor, and any suspicious one, waits until someone reviews it and releases it. IP addresses, names, and descriptions are not masked.
- **Read only for devices:** nothing is ever changed on a device. Fixes are suggestions for a person to review.

Each person connects their own Claude or ChatGPT account in **IA → Conexões** (AI, Connections), signing in with their Mimic user. There is nothing to install.

### Drawn maps, ping and the TV

**Mapa da rede** opens the maps that your team draws: any number of maps, ten shapes, and straight lines on an invisible grid. **Automático** is the map placed by Mimic, and **Lista** has every link and suggestion.

Turn on **Pingar sempre** on a device and Mimic pings it every 10 seconds. It is down after three losses in a row. On a map, a device that stopped together with everything above it shows as affected, not as another outage, and an alert rule with **Equipamento que cai ou volta** sends one message for the origin. The top of the map is the highest device, or the ones marked as **É o topo**.

Mimic pings as a normal user, which Linux allows through `net.ipv4.ping_group_range`. The Compose file already sets it. Outside of Docker, if the screen says that Mimic cannot ping, run `sysctl -w net.ipv4.ping_group_range="0 2147483647"`. The pings leave from the Mimic server, so a device that is only reachable through an access agent does not answer.

**Abrir na TV** creates an address that shows one map without login. Anyone with the address sees the names, the situation of the devices and the traffic of the links on that map, never IPs or ports. Cancel it on the same screen.

**Procurar ligações** reads the neighbors of the MikroTik devices of a map. A link that both ends see is confirmed.

### Monitoring by SNMP

Turn it on in the **Monitoramento** tab of a device, or for many devices at once in **Configurações → Monitoramento**. Every minute Mimic reads the traffic and errors of each port, CPU, memory, temperature, voltage, optical power and, on radios, signal, noise, CCQ and rates. It knows MikroTik, Ubiquiti airOS (AirGrid and Rocket M5), Huawei, Cisco and Juniper, and reads only the ports of other brands.

Use a community or an SNMPv3 user that can only read, and allow only the address of the Mimic server on the device. Mimic never writes by SNMP. The readings leave from the Mimic server on UDP port 161, so a device that is only reachable through an access agent is not read.

The history keeps 7 days by minute, 90 days by 5 minutes and 2 years by hour. On a drawn map, a link with the name of a port shows arrows in both directions, and the connected AI can read the numbers with `consultar_medicoes`.

### Backups from UNM2000 (FiberHome OLTs)

UNM2000 can only send its backups by FTP, so Mimic has an FTP server just for that. It starts off. An administrator turns it on in **Configurações → UNM2000** with the IP of UNM2000, and gets the address, user and password to type there.

- **It only receives.** Any other address is dropped before a word, and who enters can only send: nothing stored can be listed, read or deleted by FTP.
- **FTP encrypts nothing.** The password and the files cross the network in the clear. Use it only inside your network or through a VPN, never through the internet.
- **Files are stored encrypted**, in the `mimic_data` volume (`DATA_DIR` outside Docker). Equal files take the space once. Old ones go after 90 days, counted from the last file received, and the total stops at 20 GB. Both are settings.
- **AI apps do not see these files yet**, because their format still has to be checked for passwords and customer data.

With Docker, the FTP ports are closed until you add the second file:

```bash
docker compose -f docker-compose.yml -f docker-compose.ftp.yml up -d
```

It opens port 21 and ports 30000 to 30009, used by passive mode. Set `FTP_BIND` in `.env` to open them only in the management network; `.env.example` also shows how to avoid repeating the two files. Docker Desktop and some networks hide the real address of UNM2000 behind the one of Docker. Mimic then refuses it and shows the address, and you can allow it, but from there on only the password protects the door. Limit port 21 to UNM2000 in the firewall of the server too.

Without Docker, Mimic waits on port 2121. `FTP_ADDR` changes it, like `192.0.2.5:2121`, and `FTP_PORT` is the number shown on the screen when something forwards another port to it.

### Monitoring from Zabbix

Devices that a Zabbix already watches can be read from there. Connect one or more servers, version 6, 7 or 8, in **Configurações → Monitoramento**, with the address and an API token. Then **Encontrar equipamentos** matches the devices by IP or name, or choose the host in the **Monitoramento** tab of a device. Each device has one source, SNMP or Zabbix.

Use a Zabbix user that can only read the host groups you want, with a role that has API access. Zabbix 8 turns it off in the roles of a new installation, except Super admin. Mimic only reads, and the history stays in Zabbix. It recognizes ports, CPU, memory, temperature and optical power by the units and keys of the official templates, and **Outros itens do Zabbix** shows a chart of any other item.

### Cases

When you ask the connected AI to investigate a problem, it opens a case in Mimic. The case shows what was consulted, the probable cause, the lines or the change that prove it, and a suggested fix with the way back. It stays in **IA → Casos** (AI, Cases), and the AI checks earlier cases when a similar problem appears. Only a person applies the fix and closes the case. If the cause was wrong, say what it was and the AI will not repeat it.

### Free queries

On a MikroTik where you turn it on (device page, **IA** tab), the connected AI can write its own read commands, such as `/ip route print where dst-address=0.0.0.0/0`. Mimic accepts only `print` of state menus, `monitor ... once`, and limited `ping` and `traceroute`. It refuses anything that changes, restarts, writes files or runs scripts. At each visit Mimic asks the device whether its own user can only read, and stops if it cannot confirm. Use a user of the group `read`.

### Diagnosing a problem

When something is wrong, the connected AI can ask Mimic for the log and the current state of a MikroTik: resources, health, ports and their errors, optical signal, traffic, neighbors, ARP, OSPF, BGP, the route to an address, ping, and others. Mimic connects by SSH at that moment, only when asked, and does not store the answer.

The AI picks queries from a fixed, read-only list and cannot write commands. Secrets are masked, and each access is recorded. It works for devices shown to the AI with a released backup, over connections of an Administrator or Operator that can write.

Use a separate user on the router. The built-in `read` group usually allows more than reading, such as rebooting. `test` is only needed for ping:

```
/user group add name=mimic-ro policy=ssh,read,test
/user add name=mimic group=mimic-ro address=192.0.2.10/32 password=CHANGE_ME
```

On RouterOS 6, without the `sensitive` policy, `/export` leaves the passwords out of the backup.

### Publishing for the AI apps

The AI provider's servers call Mimic, so they need HTTPS and `APP_ORIGIN`. They only use these paths. If nobody needs the screens from outside, publish only them:

| Path | Used for |
| --- | --- |
| `/mcp` | Queries, always with a token |
| `/oauth/register`, `/oauth/token`, `/oauth/revoke` | Connecting an account |
| `/.well-known/oauth-*` | Discovery |

A person approves the connection once, on the Mimic screens. After that it works from anywhere, including a phone.

### IP addresses

**Endereços IP** (IP addresses) reads the addresses in use from the latest backups and calculates what is free in the networks you register. A free block can be reserved. "Free" means that no backup mentions it.

Mimic has no AI of its own. The AI you connect reads the port comments while it reads the backups, and can suggest links and subnet names. A name written by a person is never replaced.

## Getting started

1. **Create the administrator.** On your first visit, complete the setup wizard to check the environment and create the initial account.
2. **Add an SSH credential.** You can reuse it across multiple devices.
3. **Define a routine.** Choose the capture frequency and time.
4. **Add your devices.** Enter the address, SSH port, vendor, credential, and schedule. Use CSV import to add devices in bulk.
5. **Run the first backup manually.** Check the connection and captured content before relying on the automatic routine.
6. **Configure integrations.** Add the SFTP destination and alert rules to suit your operations.

### Access roles

| Role | Main permissions |
| --- | --- |
| **Administrator** | Full administration, including users and system settings. |
| **Operator** | Device and operations management, backup execution, and backup export. |
| **Auditor** | Read access and access to audit logs. |
| **Viewer** | Read access without operational changes. |

## Operations and persistence

- **HTTPS:** when publishing the interface, configure HTTPS on the reverse proxy, set `COOKIE_SECURE=true`, set `APP_ORIGIN` to the access URL, and set `TRUSTED_PROXIES` to the network of the proxy.
- **Sign-in:** 5 wrong passwords block that account for 15 minutes, only for the address they came from. Each person can turn on two-step verification in **Configurações → Meu perfil** (Settings, My profile), with any authenticator app. If someone loses the phone and the recovery codes, an administrator turns it off in the user list. If the only administrator loses both, run `UPDATE users SET totp_enabled = false, totp_secret = '', recovery_codes = '' WHERE username = '...'` in the database.
- **Data:** preserve the `mimic_pgdata19`, `mimic_uploads` and `mimic_data` volumes: the database, application uploads, and the files received from UNM2000. The last one only opens with the same `SECRET_KEY`.
- **Backups:** keep backups of PostgreSQL, uploads, and the encryption key. Exporting device configurations over SFTP does not replace a backup of the application database.
- **Updates:** back up your data before updating. Mimic applies schema migrations at startup.
- **Coming from v0.8 or older:** the database moved from PostgreSQL 15 to 19. After `git pull`, run `sh scripts/upgrade-postgres.sh`. It copies the data, compares the number of rows, and leaves the old volume untouched.

## Local development

The project uses **Go 1.27**, **Fiber v2**, **PostgreSQL 19**, **React 19**, and **Vite**. To work on the frontend, use **Node.js 26** and npm.

With PostgreSQL available and a database created, configure the backend in your terminal:

```bash
export DATABASE_URL='host=localhost user=mimic password=YOUR_PASSWORD dbname=mimic_db port=5432 sslmode=disable'
export SECRET_KEY="$(openssl rand -hex 32)"
export PORT=3000
export TZ=America/Sao_Paulo
go run ./cmd/mimic
```

Keep the same `SECRET_KEY` between local runs to retain access to saved credentials. The command above generates a key for the initial setup. Templates and assets are loaded from the repository root.

In another terminal, start the frontend:

```bash
cd frontend
npm ci
npm run dev
```

Vite serves the frontend at **[http://localhost:5173](http://localhost:5173)** and proxies requests to the backend on port 3000. Complete the initial setup through the backend at [http://localhost:3000](http://localhost:3000) before using the development frontend.

To serve the compiled frontend directly through Go, run `npm run build` inside `frontend/`, then start the backend. The compiled screens are used whenever they exist; `SPA_ENABLED=false` goes back to the older pages. Some forms still use Go templates during the interface migration.

### Checks

From the repository root:

```bash
go test ./...
```

Set `TEST_DATABASE_URL` (PostgreSQL URL, e.g. `postgres://mimic:password@127.0.0.1:5432/network_test?sslmode=disable`) and `MIMIC_TEST_DATABASE_URL` (key=value DSN, e.g. `host=127.0.0.1 port=5432 user=mimic password=password dbname=mimic_test sslmode=disable`) to separate databases on a disposable PostgreSQL 19 instance to include the integration tests. Queries of the network module live in `internal/network/queries`; after changing them, run `sqlc generate`.

Inside `frontend/`:

```bash
npm run lint
npm test
npm run build
```

## Development documentation

- [Workspace design system](docs/development/design.md)
- [Frontend migration inventory](docs/development/frontend-migration.md)

## Contributing

Bug reports, documentation improvements, and new drivers are welcome.

- [Open an issue](https://github.com/brunoavila55/mimic_backup/issues) describing the problem, the version used, and the steps to reproduce it. For capture issues, include the device vendor, model, and operating system version, and remove sensitive information.
- To contribute code, open a pull request describing the change and the checks performed.
- To add a vendor, implement the `Driver` interface in [`internal/services/ssh/vendors/`](internal/services/ssh/vendors/) and register the driver. Include the required preparation commands, capture command, and normalization logic.

## License

Distributed under the **GNU Affero General Public License v3.0 (AGPL-3.0)**. See [LICENSE](LICENSE) for the full terms.
