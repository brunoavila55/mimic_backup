# Changelog

## Não lançado

### Backups do UNM2000

- Em Configurações, UNM2000, ligue o servidor FTP que recebe os backups das OLTs FiberHome. Ele começa desligado, aceita só o IP do UNM2000, e quem entra só envia: não lista, não baixa e não apaga.
- Os arquivos ficam cifrados no servidor do Mimic. A tela mostra o que chegou, o que veio vazio, o que não mudou e o que parou no meio. Só administradores veem e baixam.
- Os antigos saem depois de 90 dias, contados do último recebido, e o total para em 20 GB. Os dois números podem ser mudados.
- A IA ainda não lê esses arquivos.
- No Docker, a porta do FTP só abre com o arquivo `docker-compose.ftp.yml`. O passo a passo está no README.

### Dados do Zabbix

- Em Configurações, Monitoramento, conecte um ou mais servidores Zabbix 6, 7 ou 8 com um token da API. O Mimic descobre a versão, só lê, e guarda o token criptografado.
- Encontrar equipamentos compara o IP e o nome com os hosts do Zabbix e liga todos de uma vez. Na ficha, a aba Monitoramento permite escolher a origem de cada equipamento: SNMP direto ou Zabbix.
- Os gráficos, as setas do mapa e da TV e a consulta das medidas pela IA funcionam igual nas duas origens. O histórico continua no Zabbix e é lido quando alguém abre o gráfico.
- Em Outros itens do Zabbix, procure e veja o gráfico de qualquer item do host, como rotas BGP ou sessões. A IA faz o mesmo com `consultar_medicoes`.

### Monitoramento por SNMP

- Na ficha do equipamento, a aba Monitoramento liga a leitura por SNMP. A cada minuto, o Mimic lê o tráfego e os erros das portas, o processador, a memória, a temperatura, a tensão, a luz das fibras e, nos rádios, o sinal, o ruído, o CCQ e as taxas. Cada marca informa o que tem.
- Há leitura própria para MikroTik, AirGrid e Rocket M5, Huawei, Cisco e Juniper. O Mimic reconhece a marca sozinho. Nas outras marcas, lê as portas.
- Os gráficos vão de 1 hora a 1 ano, marcam quando a configuração mudou e mostram o horário de pico. O histórico guarda 7 dias por minuto, 90 dias de 5 em 5 minutos e 2 anos por hora.
- Em Configurações, Monitoramento, um acesso com a comunidade (SNMP 1 e 2c) ou com usuário (SNMPv3) serve para vários equipamentos, e dá para ligar todos de uma vez. As senhas ficam criptografadas.
- No mapa desenhado, a ligação que tem a porta informada mostra setas indo e vindo, mais rápidas quanto maior o uso, e fica laranja a partir de 80% da capacidade. Em cada linha você escolhe se mostra o tráfego e os números. Vale também para a TV.
- O Claude e o ChatGPT consultam as medidas com `consultar_medicoes`.

### Topologia desenhada, ping e TV

- O Mapa da rede agora abre em Desenho: crie quantos mapas quiser, arraste os equipamentos e escolha entre 10 formas. Uma grade invisível alinha tudo, e as linhas são retas, com cantos de 90 graus. Organizar arruma o mapa de uma vez, e dá para desfazer. O mapa anterior continua em Automático, e as ligações e sugestões, em Lista.
- Pingar sempre, na ficha ou no mapa, mostra se o equipamento responde e em quantos ms. Ele só aparece como caído depois de 3 perdas seguidas. Quem está atrás dele e também parou aparece como afetado, e quem tem outro caminho vivo continua no ar.
- Nas regras de alerta há o evento "Equipamento que cai ou volta", desligado nas regras que já existem. Cada queda gera um aviso só, na origem, com os nomes de quem caiu junto. O equipamento em manutenção não avisa.
- Abrir na TV cria um endereço que mostra um mapa só, sem login, sem IP e sem porta. Dá para cancelar quando quiser.
- Procurar ligações lê a lista de vizinhos dos MikroTik do mapa. Quando os dois lados se enxergam, a ligação fica confirmada, com a data. Quando só um lado vê, vira sugestão. Porta com mais de um vizinho não vira ligação.
- O resumo do equipamento no MCP traz a situação do ping.

### Consulta livre

- Em um MikroTik com a consulta livre ligada, o Claude e o ChatGPT podem escrever comandos de consulta: `print` dos menus de estado, `monitor` com `once`, `ping` e `traceroute` com limite. O Mimic confere cada comando antes de entrar e recusa o que altera, reinicia, grava arquivo ou roda script.
- A consulta livre vem desligada. Ligue na ficha do equipamento, na aba IA. O Mimic testa o usuário e só liga se ele for de um grupo sem `write`, `policy` e `ftp`, como o grupo `read`. O teste se repete a cada visita.
- Tabelas grandes, como rotas, conexões e clientes, só com filtro ou contagem. A leitura para em 30 segundos ou 128 KB por comando.
- As senhas são mascaradas antes de a resposta sair. Menus que mostram senhas ficam de fora.
- O histórico mostra cada comando, quem pediu, quando e o que foi recusado.

### Casos

- Quando você pede para a IA investigar um problema, ela abre um caso em IA → Casos. Enquanto investiga, a tela mostra cada consulta feita nos equipamentos. No fim, ficam a causa provável, a prova, a correção sugerida, como desfazer e o que não deu para conferir.
- Só uma pessoa aplica a correção e encerra o caso. Em "Não era isso", escreva o que era: a IA lê e não repete a conclusão.
- O Claude e o ChatGPT consultam os casos anteriores quando um problema parecido aparece.
- As consultas são registradas pelo Mimic, não pela IA, então ela não consegue citar uma consulta que não fez. A resposta do equipamento não fica guardada, só o resumo.
- Caso com equipamento oculto da IA não aparece para ela.

### Telas novas

- Cores novas, com versão escura e clara. Troque no menu do seu usuário.
- A IA ganhou uma área própria, com achados, fila de leitura e conexões. A visão geral e a ficha têm um atalho que abre o seu Claude já com o problema escrito.
- A visão geral mostra quantos equipamentos estão em dia, com uma barra para cada um, e o que precisa de ação.
- A lista de equipamentos mostra a última mudança e tem filtros por situação, local e marca. Dá para marcar vários e fazer backup ou baixar de uma vez.
- Na ficha, marque duas versões para ver o que mudou entre elas.
- Novo equipamento e Editar são uma página só: SSH, arquivo, planilha CSV ou sem backup.
- A busca procura também dentro das configurações atuais, com as senhas ocultas.
- Comparar versões não exige mais ser Administrador. As senhas continuam ocultas, e mostrar é só para Administrador.
- Os endereços antigos levam às telas novas.

### Senhas dos backups

- O texto e as diferenças dos backups aparecem com as senhas ocultas para todos. Só Administrador tem "Mostrar senhas", e cada vez fica nos registros. Antes, até Visualizador via as senhas. Quem não é Administrador baixa o arquivo sem as senhas. O envio por SFTP continua completo.
- As configurações ficam criptografadas no banco com a `SECRET_KEY`. As antigas são criptografadas na primeira vez que esta versão inicia. **Antes de atualizar, guarde uma cópia do banco e da `SECRET_KEY`:** sem a chave os backups não abrem, e uma versão anterior do Mimic não lê o que já foi criptografado. Cópias antigas do banco continuam com o texto aberto.

### Busca e menu

- A busca encontra o equipamento pelo IP de coleta, inteiro ou em parte.
- As telas de cadastro têm Endereços IP no menu, como as outras.
- As instruções para a IA conectada dizem que é proibido reiniciar, desligar ou alterar equipamento.

### Diagnóstico pela IA

- Quando houver um problema, a IA conectada pode pedir com `diagnosticar_equipamento` o log e o estado de um MikroTik: recursos, saúde, portas e erros, sinal óptico, tráfego, vizinhos, ARP, OSPF, BGP, rota para um IP, ping e outros. O Mimic entra na hora, só quando pedido, e nada é guardado.
- As consultas são uma lista fixa, só de leitura. A IA escolhe da lista, mas não escreve comandos. Vale para equipamento com "Mostrar para a IA" e backup liberado, e para conexões de Administrador ou Operador com permissão de gravar.
- Senhas são mascaradas, linhas suspeitas são retidas e o nome usado em falha de login é ocultado, porque às vezes é a senha digitada no campo errado. Cada acesso fica no histórico.

### Mostrar para a IA

- Equipamento novo não aparece para nenhuma IA até alguém marcar "Mostrar para a IA": ao cadastrar, em Editar na ficha dele ou na coluna `ai_visible` do CSV. Sem marcar, como em roteador de cliente, o backup funciona igual, mas as Conexões de IA não veem o nome, os arquivos, as ligações nem os achados dele. Vale também para os criados ao enviar um arquivo.
- Os equipamentos que já existiam continuam visíveis. Desmarcar tira da fila o que já estava liberado. Ao marcar de novo, os arquivos esperam uma pessoa conferir as senhas.

### IA só pelas conexões

- O chat interno e a tela Configurações → LLM saíram. A IA do Mimic é a que você conecta: Claude ou ChatGPT. Ao atualizar, o endereço e a chave da LLM guardados são apagados do banco.
- A IA conectada ganhou três ferramentas: `consultar_portas` mostra as portas com comentário e IPs, `enderecos_livres` calcula sub-redes livres e `nomear_sub_rede` sugere o nome de uma sub-rede em uso. Nome escrito por uma pessoa nunca é trocado.
- Os nomes que a LLM já tinha sugerido continuam, marcados como sugestão da IA.

### Entrada

- Verificação em duas etapas, com o código de um aplicativo autenticador. Cada pessoa liga em Configurações → Meu perfil e recebe 8 códigos de recuperação. Um administrador pode desligar a de quem perdeu o celular.
- Cinco senhas erradas bloqueiam a conta por 15 minutos, só para o endereço de onde vieram: ninguém consegue trancar outra pessoa para fora. Atrás de proxy, informe a rede dele em `TRUSTED_PROXIES`; antes, todos dividiam o mesmo limite.
- Os registros de falha de login mostram o endereço de origem.

### Endereços IP

- A tela de uma rede mostra uma grade com um quadro por IP, com os livres em verde, como no phpIPAM. Clique num IP para copiar, reservar ou ver o equipamento que usa. Redes maiores que /22 aparecem em blocos, com quanto está livre em cada um. A lista abaixo traz os trechos livres entre os ocupados.
- Tela nova, Endereços IP: cadastre as redes da empresa e veja o que está em uso, onde está configurado e o que está livre. Os IPs são lidos dos backups: portas, rotas, pools e qualquer outra citação. Um bloco livre pode ser reservado.
- A busca de ligações do mapa também lê as portas direto dos backups liberados, sem esperar uma IA ler os arquivos.
- A busca aceita o nome do jeito que você lembrar e mostra os parecidos.

### FiberHome

- As senhas de PPPoE e de Wi-Fi dos clientes nas OLTs FiberHome são mascaradas. Arquivos já guardados são mascarados de novo ao iniciar. A marca é reconhecida nos arquivos enviados.

### Hillstone

- Backup por SSH de equipamentos Hillstone (StoneOS), como firewall e CGNAT. A marca é reconhecida nos arquivos enviados, e as senhas dela são mascaradas. A IA consegue registrar a VLAN das subinterfaces.

### Um app só

- Uma visão geral, uma lista de equipamentos, uma ficha por equipamento e uma tela de configurações. Antes, backups e rede tinham cada um a sua. Os endereços antigos levam aos novos.
- A ficha reúne coleta por SSH, histórico, inventário, ligações e achados. Nela dá para fazer backup agora, silenciar alertas, enviar por SFTP e apagar.
- "Novo equipamento" mostra num lugar só as formas de cadastrar: SSH, arquivo, só o nome ou CSV.
- Quem só consulta não vê mais botões que o servidor recusaria.

### Correções

- Um backup que falhou não aparece mais como se toda a configuração tivesse sido apagada, nem esconde as versões guardadas.
- Falhas não contam mais como "último backup". Na atualização, as datas antigas são corrigidas.
- Backup semanal no prazo e configuração sem mudança não aparecem mais como atrasados.
- Avisos com acento não saem mais embaralhados.
- O backup só termina quando o equipamento entrega a configuração inteira. Antes, um equipamento lento gerava um arquivo cortado marcado como sucesso.
- Texto de login, como a hora no Huawei, não gera mais versão nem alerta falso. Atualizar o Mimic não cria versão nova quando a configuração é a mesma.
- Quando o equipamento recusa o comando, o backup falha com uma explicação, em vez de guardar a mensagem de erro.
- Troca da chave SSH tem aviso próprio, e quem administra equipamentos pode aceitar a chave nova pela ficha.
- Mudar a agenda de um equipamento ou de uma rotina vale na hora.
- Grupos e etiquetas aceitam acentos.
- Sessão encerrada leva ao login em todas as telas.
- As atividades recentes só aparecem para quem pode ver os registros.
- Senhas com `;` ou aspas no meio e chaves de NTP, SNMPv3, HSRP e VRRP não aparecem mais em parte para a IA. Os arquivos já guardados são mascarados de novo ao iniciar.
- Configuração com acentos em Windows-1252 é salva. Quando não dá para salvar, o backup aparece como falha em vez de repetir a cada minuto.
- O registro do servidor não mostra mais o conteúdo das configurações.
- Equipamento, rotina e regra de alerta criados como desativados continuam desativados.
- A hora que o Cisco NX-OS escreve no começo da configuração não gera mais versão nem alerta falso.
- Falha na negociação do SSH não aparece mais como senha errada.
- O nome de um usuário apagado pode ser usado de novo.
- Alertas do Telegram com `_` no nome do equipamento são entregues.
- O arquivo enviado por SFTP tem o número do backup no nome, para um não substituir o outro. Mudar o SFTP durante um envio não desfaz mais a mudança.
- A senha dos usuários tem limite de 72 caracteres, e a tela explica.
- A credencial não pede mais a porta, que nunca foi usada. Vale a porta do equipamento.
- Os nomes de usuário não são mais enviados a um site externo de avatares, e HTMX e Alpine vêm do próprio Mimic.

## 0.10.0 — 2026-12-24

### Interface em português

- Todas as telas, formulários, mensagens de erro e alertas de Telegram e webhook agora são em português do Brasil, com datas no formato brasileiro.
- Nada muda no banco, na API nem nas colunas do CSV: só o texto da tela foi traduzido. Registros antigos continuam no idioma em que foram gravados.

### Documentação

- O tutorial de instalação sem Docker foi refeito para Go 1.27, Node.js 26 e PostgreSQL 19, com HTTPS, conexão com o Claude e o ChatGPT e atualização.

## 0.9.0 — 2026-12-24

### Mapa da rede e análise por IA

- Nova seção **Network** no menu: análise, mapa com ligações e caminhos, achados, equipamentos, conferência de senhas e conexões de IA.
- Os backups coletados entram no mapa sozinhos. Continua possível cadastrar equipamentos à mão e enviar ou colar configurações.
- Cada pessoa conecta a própria conta do Claude ou ChatGPT pela web, com o usuário do Mimic.
- Senhas, chaves e communities são mascaradas antes de a IA ler. O primeiro arquivo de cada marca espera uma pessoa liberar.
- Viewer e Auditor só consultam; Operator e Administrator também gravam. A IA segue o perfil de quem a conectou.
- Modelo, versão e número de série do MikroTik são guardados a cada backup.
- Tudo no mesmo app: um menu, um login e um projeto de telas. Os filtros de Nodes ficam lado a lado.

### Atualização

- **Banco no PostgreSQL 19.** Quem vem da 0.8 ou anterior deve rodar `sh scripts/upgrade-postgres.sh` depois do `git pull`. O volume antigo não é alterado nem apagado.
- A verificação de saúde do contêiner usa IPv4 e deixa de marcar o app como "unhealthy" sem motivo.
- Para conectar as IAs, defina `APP_ORIGIN` com o endereço HTTPS.

## 0.8.2 — 2026-10-21

### Segurança

- Validação e consulta parametrizada do ID ao silenciar alertas de um equipamento.
- Atualizações de perfil limitadas aos campos permitidos, com proteção contra gravações concorrentes que poderiam desfazer revogações de acesso.
- Revogação de sessões após alterações de senha e rotação do cookie nas alterações da própria conta.
- Limites de memória e trabalho para comparação de configurações; comparações grandes exibem os blocos alterados com aviso.
- Coleta SSH limitada a 4 MiB e menos de 20 mil quebras de linha, com prazo total de dois minutos; operações SFTP têm prazo total de um minuto.
- Erros de entrega de alertas não expõem URLs secretas ou tokens.
- Webhooks recusam redirecionamentos e validam o endereço efetivamente conectado para impedir acesso à rede privada.
- Testes de regressão para SQL injection, sessões, alterações concorrentes de contas, limites de saída, comparação e conexões remotas paradas.

### Interface e documentação

- Atualização visual do workspace, dashboard, inventário, configurações, login e assistente inicial.
- Melhorias de navegação, acessibilidade e uso em telas menores.
- Revisão do README e das orientações de design; inclusão da imagem da marca.

### Atualização

- Sessões anteriores à atualização serão encerradas; todos precisarão entrar novamente.
- O novo campo de versão de sessão é criado pela migração automática na inicialização.
- Destinos de webhook devem usar sua URL final e acesso direto; proxies definidos pelo ambiente não são usados para webhooks.
- Configurações antigas acima dos limites continuam armazenadas, mas a comparação pode ser omitida com aviso.
