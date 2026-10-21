<p align="center">
  <img src="docs/assets/mimic-logo.png" alt="Mimic — Backup Systems" width="460">
</p>

<h1 align="center">Mimic Backup Systems</h1>

<p align="center">
  Backup de configurações de rede, com histórico e visibilidade sobre cada mudança.
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/licen%C3%A7a-AGPL--3.0-605a8a" alt="Licença: AGPL-3.0"></a>
  <img src="https://img.shields.io/badge/Go-1.25-00ADD8?logo=go&amp;logoColor=white" alt="Go 1.25">
  <img src="https://img.shields.io/badge/PostgreSQL-15-4169E1?logo=postgresql&amp;logoColor=white" alt="PostgreSQL 15">
  <a href="https://github.com/brunoavila55/mimic_backup/releases"><img src="https://img.shields.io/badge/releases-ver%20vers%C3%B5es-80c451" alt="Ver releases"></a>
</p>

<p align="center">
  <a href="#instalação-com-docker">Instalação</a> ·
  <a href="#primeiros-passos">Primeiros passos</a> ·
  <a href="#equipamentos-suportados">Equipamentos</a> ·
  <a href="#contribuindo">Contribuir</a>
</p>

---

O **Mimic** centraliza e automatiza o backup das configurações de switches, roteadores, OLTs e firewalls acessíveis por SSH. Em vez de coletar arquivos manualmente e descobrir mudanças apenas quando algo falha, você acompanha o inventário, as execuções e o histórico de cada equipamento em uma interface web.

Desenvolvido para equipes de redes, provedores e administradores de infraestrutura que precisam saber **o que mudou, quando mudou e quais equipamentos precisam de atenção**. Você hospeda o Mimic na sua própria infraestrutura.

## O que está incluído na primeira release

| Recurso | O que você pode fazer |
| --- | --- |
| **Backups por SSH** | Executar coletas manuais ou automáticas com comandos específicos por fabricante. |
| **Agendamento** | Definir horários por equipamento ou reutilizar rotinas de backup. |
| **Histórico e comparação** | Consultar versões e visualizar linhas adicionadas e removidas. |
| **Inventário centralizado** | Organizar equipamentos por fabricante, grupo e tags, com importação e exportação CSV. |
| **Dashboard operacional** | Acompanhar falhas, equipamentos sem backup recente, próximas execuções e mudanças de configuração. |
| **Credenciais reutilizáveis** | Compartilhar credenciais SSH entre equipamentos, com criptografia AES-GCM em repouso. |
| **Exportação SFTP** | Sincronizar backups com um destino externo. |
| **Alertas** | Configurar notificações de mudança, falha e recuperação via Webhook ou Telegram. |
| **Controle de acesso** | Distribuir permissões entre administradores, operadores, auditores e usuários de consulta. |
| **Auditoria** | Consultar registros de atividades e eventos operacionais. |

### Como funciona

1. Você cadastra o equipamento, a credencial SSH e a rotina de backup.
2. O Mimic conecta por SSH e coleta a configuração com o driver do fabricante.
3. A saída é normalizada e comparada à última versão usando SHA-256.
4. Quando a configuração muda, uma nova versão é salva no PostgreSQL e fica disponível para comparação.
5. Conforme as regras configuradas, o sistema envia alertas e exporta os backups por SFTP.

O backup é uma captura textual da configuração. A aplicação não executa restauração automática nos equipamentos; a reaplicação deve seguir o procedimento do fabricante.

## Equipamentos suportados

A release inclui os seguintes drivers:

| Fabricante | Comando de coleta |
| --- | --- |
| **Cisco** | `show running-config` |
| **MikroTik / RouterOS** | `/export` |
| **Huawei** | `display current-configuration` |
| **Juniper / Junos** | `show configuration | no-more` |

O equipamento deve aceitar conexões SSH e a conta utilizada precisa ter permissão para executar o comando de coleta. A compatibilidade depende do modelo e da versão do sistema operacional; valide a coleta no seu ambiente antes de expandir o inventário.

## Instalação com Docker

### Requisitos

- Git, Docker e Docker Compose disponíveis no servidor.
- Acesso de rede do servidor Mimic aos equipamentos por SSH.
- Acesso ao destino SFTP e aos serviços de alerta, caso utilize essas integrações.

O Compose inicia a aplicação e o PostgreSQL, com volumes persistentes para os dados e uploads. A imagem compila o backend e o frontend durante o build.

### 1. Baixe o projeto

```bash
git clone https://github.com/brunoavila55/mimic_backup.git
cd mimic_backup
cp .env.example .env
```

### 2. Configure o ambiente

Edite o arquivo `.env` e preencha os dois valores obrigatórios:

| Variável | Uso | Padrão |
| --- | --- | --- |
| `POSTGRES_PASSWORD` | Senha forte e exclusiva para o PostgreSQL. | Obrigatória |
| `SECRET_KEY` | Chave com pelo menos 32 caracteres aleatórios para criptografar credenciais. | Obrigatória |
| `EXTERNAL_PORT` | Porta de acesso à aplicação no servidor. | `3000` |
| `TZ` | Fuso horário da aplicação e do banco. | `America/Sao_Paulo` |
| `COOKIE_SECURE` | Defina como `true` ao servir a aplicação por HTTPS. | `false` |
| `APP_ORIGIN` | URL pública completa, como `https://mimic.exemplo.com`, ao usar proxy reverso. | Vazia |

Para gerar um valor aleatório, execute `openssl rand -hex 32`. Execute novamente para gerar o outro segredo e copie cada resultado para o campo correspondente no `.env`.

> Guarde uma cópia segura da `SECRET_KEY`. Alterar ou perder essa chave impede a leitura das credenciais SSH, SFTP e de alertas já criptografadas.

### 3. Inicie a aplicação

```bash
docker compose up --build -d
docker compose ps
```

Acesse **[http://localhost:3000](http://localhost:3000)**, ou utilize o endereço do servidor e a porta configurada. Para acompanhar a inicialização:

```bash
docker compose logs -f app
```

O endpoint `/health` é usado pelos healthchecks do container. Consulte também o [guia de instalação com Docker](DOCKER.md).

## Primeiros passos

1. **Crie o administrador.** No primeiro acesso, conclua o assistente de configuração para verificar o ambiente e criar a primeira conta.
2. **Cadastre uma credencial SSH.** Ela poderá ser reutilizada por vários equipamentos.
3. **Defina uma rotina.** Escolha a frequência e o horário das coletas.
4. **Adicione os equipamentos.** Informe endereço, porta SSH, fabricante, credencial e agendamento. Para cadastros em lote, use a importação CSV.
5. **Execute o primeiro backup manual.** Confira a conexão e o conteúdo coletado antes de depender da rotina automática.
6. **Configure as integrações.** Adicione o destino SFTP e as regras de alerta conforme a sua operação.

### Perfis de acesso

| Perfil | Permissões principais |
| --- | --- |
| **Administrator** | Administração completa, incluindo usuários e configurações do sistema. |
| **Operator** | Gestão de equipamentos e operações, execução e exportação de backups. |
| **Auditor** | Consulta e acesso aos registros de auditoria. |
| **Viewer** | Acesso de consulta, sem alterações operacionais. |

## Operação e persistência

- **HTTPS:** ao publicar a interface, configure HTTPS no proxy reverso, `COOKIE_SECURE=true` e `APP_ORIGIN` com a URL de acesso.
- **Dados:** preserve os volumes `mimic_pgdata` e `mimic_uploads`. O primeiro contém o banco de dados; o segundo, os uploads da aplicação.
- **Cópias de segurança:** mantenha backups do PostgreSQL, dos uploads e da chave de criptografia. A exportação SFTP das configurações dos equipamentos não substitui a cópia do banco da aplicação.
- **Atualizações:** faça uma cópia dos dados antes de atualizar. O Mimic aplica migrações de esquema na inicialização.

## Desenvolvimento local

O projeto utiliza **Go 1.25**, **Fiber v2**, **PostgreSQL**, **React 19** e **Vite**. Para trabalhar no frontend, utilize **Node.js 24+** e npm.

Com um PostgreSQL disponível e um banco criado, configure o backend no terminal:

```bash
export DATABASE_URL='host=localhost user=mimic password=SUA_SENHA dbname=mimic_db port=5432 sslmode=disable'
export SECRET_KEY="$(openssl rand -hex 32)"
export PORT=3000
export TZ=America/Sao_Paulo
go run ./cmd/mimic
```

No ambiente local, mantenha a mesma `SECRET_KEY` entre execuções para continuar acessando as credenciais salvas. O comando acima gera uma chave para iniciar o ambiente pela primeira vez. Os arquivos de templates e assets são carregados a partir da raiz do repositório.

Em outro terminal, inicie o frontend:

```bash
cd frontend
npm ci
npm run dev
```

O Vite atende em **[http://localhost:5173](http://localhost:5173)** e encaminha as chamadas ao backend na porta 3000. Conclua o assistente inicial pelo backend em [http://localhost:3000](http://localhost:3000) antes de usar o frontend em desenvolvimento.

Para servir o frontend compilado diretamente pelo Go, execute `npm run build` dentro de `frontend/` e inicie o backend com `SPA_ENABLED=true`. A imagem Docker já habilita esse modo. Alguns formulários ainda utilizam os templates Go durante a migração da interface.

### Verificações

Na raiz do repositório:

```bash
go test ./...
```

Dentro de `frontend/`:

```bash
npm run lint
npm test
npm run build
```

## Contribuindo

Relatos de bugs, melhorias na documentação e novos drivers são bem-vindos.

- [Abra uma issue](https://github.com/brunoavila55/mimic_backup/issues) descrevendo o problema, a versão utilizada e os passos para reproduzir. Para problemas de coleta, informe também fabricante, modelo e versão do equipamento, removendo informações sensíveis.
- Para contribuir com código, abra um pull request com uma descrição da mudança e das verificações realizadas.
- Para adicionar um fabricante, implemente a interface `Driver` em [`internal/services/ssh/vendors/`](internal/services/ssh/vendors/) e registre o driver. Inclua os comandos de preparação, coleta e normalização necessários.

## Licença

Distribuído sob a **GNU Affero General Public License v3.0 (AGPL-3.0)**. Consulte o arquivo [LICENSE](LICENSE) para os termos completos.
