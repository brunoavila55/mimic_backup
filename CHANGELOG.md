# Changelog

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
