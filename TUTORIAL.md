# Instalar o Mimic sem Docker

Passo a passo para Debian 12 ou 13 e Ubuntu 24.04, em um servidor limpo.

> **O jeito mais simples é com Docker.** Ele já traz o banco e as versões certas: veja [DOCKER.md](DOCKER.md). Siga este tutorial só se você não puder usar Docker.

Rode os comandos como `root` (`sudo -i`). Você vai precisar de 2 GB de memória para compilar.

| Programa | Versão |
| --- | --- |
| Go | 1.27 |
| Node.js | 26 (só para compilar as telas) |
| PostgreSQL | 19 |

## 1. Pacotes e PostgreSQL 19

O PostgreSQL da distribuição é mais antigo. Use o repositório oficial do projeto:

```bash
apt update
apt install -y curl ca-certificates git xz-utils libatomic1 openssl nginx postgresql-common
/usr/share/postgresql-common/pgdg/apt.postgresql.org.sh -y
apt install -y postgresql-19
```

## 2. Go e Node.js

```bash
cd /tmp
curl -fsSLO https://go.dev/dl/go1.27.5.linux-amd64.tar.gz
rm -rf /usr/local/go && tar -C /usr/local -xzf go1.27.5.linux-amd64.tar.gz

curl -fsSLO https://nodejs.org/dist/v26.15.1/node-v26.15.1-linux-x64.tar.xz
mkdir -p /usr/local/node && tar -C /usr/local/node --strip-components=1 -xJf node-v26.15.1-linux-x64.tar.xz

echo 'export PATH=$PATH:/usr/local/go/bin:/usr/local/node/bin' > /etc/profile.d/mimic.sh
```

Em servidor ARM, troque `amd64` e `x64` por `arm64`.

## 3. Usuário e código

```bash
useradd --system --create-home --home-dir /opt/mimic --shell /bin/bash mimic
su - mimic -c 'git clone https://github.com/brunoavila55/mimic_backup.git app'
```

## 4. Compilar

Primeiro as telas, depois o servidor:

```bash
su - mimic -c 'cd ~/app/frontend && npm ci && npm run build'
su - mimic -c 'cd ~/app && CGO_ENABLED=0 go build -o mimic_bin ./cmd/mimic'
```

## 5. Banco de dados

Este comando cria uma senha forte, o usuário e o banco. O usuário `mimic` é dono do banco porque o Mimic cria as próprias tabelas:

```bash
DB_PASS=$(openssl rand -hex 24)
su - postgres -c "psql -c \"CREATE ROLE mimic LOGIN PASSWORD '$DB_PASS'\""
su - postgres -c "createdb --owner=mimic mimic_db"
```

Continue na mesma janela: o próximo passo usa essa senha.

## 6. Configuração

```bash
umask 077
cat > /etc/mimic.env <<EOF
DATABASE_URL=postgres://mimic:$DB_PASS@127.0.0.1:5432/mimic_db?sslmode=disable
SECRET_KEY=$(openssl rand -hex 32)
PORT=3000
TZ=America/Sao_Paulo
SPA_ENABLED=true
COOKIE_SECURE=false
APP_ORIGIN=
EOF
umask 022
```

| Variável | Para que serve |
| --- | --- |
| `SECRET_KEY` | Criptografa as senhas dos equipamentos. Precisa ter 32 caracteres ou mais |
| `SPA_ENABLED` | Usa as telas compiladas no passo 4. Já é o padrão quando elas existem; `false` volta às páginas antigas, sem o mapa da rede |
| `COOKIE_SECURE` | Mude para `true` quando o acesso for por HTTPS |
| `APP_ORIGIN` | O endereço de acesso, como `https://mimic.exemplo.com`. Obrigatório com HTTPS e para conectar o Claude ou o ChatGPT |

> **Guarde uma cópia da `SECRET_KEY` fora do servidor.** Se ela se perder ou mudar, as senhas salvas não abrem mais.

## 7. Serviço

```bash
cat > /etc/systemd/system/mimic.service <<'EOF'
[Unit]
Description=Mimic Backup Systems
After=network-online.target postgresql.service
Wants=network-online.target

[Service]
User=mimic
Group=mimic
WorkingDirectory=/opt/mimic/app
EnvironmentFile=/etc/mimic.env
ExecStart=/opt/mimic/app/mimic_bin
Restart=always
RestartSec=5
NoNewPrivileges=true

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now mimic
curl http://127.0.0.1:3000/health
```

As tabelas são criadas na primeira vez que o Mimic sobe. Se algo der errado, veja `journalctl -u mimic -n 50`.

## 8. NGINX

```bash
cat > /etc/nginx/sites-available/mimic.conf <<'EOF'
server {
    listen 80;
    server_name mimic.exemplo.com;

    client_max_body_size 25m;

    location / {
        proxy_pass http://127.0.0.1:3000;
        proxy_http_version 1.1;
        proxy_buffering off;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
EOF

ln -s /etc/nginx/sites-available/mimic.conf /etc/nginx/sites-enabled/
rm -f /etc/nginx/sites-enabled/default
nginx -t && systemctl reload nginx
```

Troque `mimic.exemplo.com` pelo seu domínio ou pelo IP do servidor. O Mimic escuta na porta 3000 em todas as interfaces: bloqueie essa porta no firewall e deixe o acesso só pelo NGINX.

## 9. Primeiro acesso

Abra `http://mimic.exemplo.com`. A tela de configuração inicial confere o ambiente e cria o administrador. Depois:

1. Em **Configurações**, cadastre uma credencial SSH e uma rotina de backup.
2. Em **Equipamentos**, clique em **Novo equipamento** para cadastrar por SSH, enviar arquivos ou importar um CSV.
3. Faça o primeiro backup à mão e confira o resultado.
4. Abra o **Mapa da rede** e desenhe as ligações e os caminhos principais.

## 10. HTTPS e conexão com o Claude ou o ChatGPT

O Mimic guarda o acesso aos seus equipamentos. **Deixe as telas só na rede interna ou na VPN.**

Para a IA consultar a rede de qualquer lugar, os servidores do Claude ou do ChatGPT precisam alcançar o Mimic por HTTPS, mas só nestes endereços:

- `/mcp`
- `/oauth/register`, `/oauth/token` e `/oauth/revoke`
- `/.well-known/oauth-*`

1. Coloque um certificado válido, por exemplo com o Certbot.
2. Em `/etc/mimic.env`, use `COOKIE_SECURE=true` e `APP_ORIGIN=https://mimic.exemplo.com`, e rode `systemctl restart mimic`.
3. No NGINX, dentro do `server` com HTTPS, restrinja as telas à sua rede e libere só os endereços da IA:

```nginx
    # Telas: só a rede interna e a VPN. Troque pelas suas faixas.
    location / {
        allow 192.168.0.0/16;
        allow 10.0.0.0/8;
        deny all;

        proxy_pass http://127.0.0.1:3000;
        proxy_http_version 1.1;
        proxy_buffering off;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }

    # Só o que a IA usa.
    location ~ ^/(mcp|oauth/(register|token|revoke)|\.well-known/oauth-.*)$ {
        proxy_pass http://127.0.0.1:3000;
        proxy_http_version 1.1;
        proxy_buffering off;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
```

4. No Mimic, abra **Configurações → Conexões de IA** e siga o passo a passo. Cada pessoa conecta a própria conta, uma única vez, a partir da rede interna ou da VPN.

## Atualizar

Faça uma cópia antes:

```bash
su - postgres -c 'pg_dump -Fc mimic_db' > /root/mimic-$(date +%F).dump
cp /etc/mimic.env /root/mimic.env.bak
```

Depois baixe, compile e reinicie:

```bash
su - mimic -c 'cd ~/app && git pull --ff-only'
su - mimic -c 'cd ~/app/frontend && npm ci && npm run build'
su - mimic -c 'cd ~/app && CGO_ENABLED=0 go build -o mimic_bin ./cmd/mimic'
systemctl restart mimic
```

### Instalações da versão 0.8 ou anterior

- O Mimic agora usa o PostgreSQL 19. Instale-o com o passo 1, exporte com `pg_dump` do banco antigo e restaure no novo com `pg_restore --no-owner --role=mimic -d mimic_db`. Só remova o PostgreSQL antigo depois de conferir os dados.
- A compilação das telas passou a ser necessária.
- **Mantenha a mesma `SECRET_KEY`.** Com outra chave, as senhas já salvas não abrem.

O script `scripts/upgrade-postgres.sh` serve só para instalações com Docker.
