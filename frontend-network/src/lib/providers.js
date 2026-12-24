// The AI services a person can connect. `web` ones log in through /autorizar; Claude Code uses a fixed token.
export const PROVIDERS = {
  claude: {
    label: 'Claude',
    href: 'https://claude.ai/customize/connectors',
    open: 'Abrir os conectores do Claude',
    steps: ['Clique em Adicionar e depois em Adicionar conector personalizado.', 'Dê o nome Mimic e cole o endereço.', 'Adicione e clique em Conectar.'],
    phone: 'Abra o aplicativo do Claude com a mesma conta. Na conversa, confira se o Mimic está ligado nos conectores.',
    note: 'Em conta Team ou Enterprise, o dono da organização precisa adicionar o conector antes.',
  },
  chatgpt: {
    label: 'ChatGPT',
    href: 'https://chatgpt.com/plugins',
    open: 'Abrir os plugins do ChatGPT',
    steps: ['Clique no botão de mais e em Add custom MCP server.', 'Dê o nome Mimic e cole o endereço em Server URL.', 'Em autenticação, escolha OAuth. Não preencha Client ID nem Client Secret.', 'Aceite o aviso, clique em Create as a plugin e instale o plugin.'],
    phone: 'Abra chatgpt.com no navegador do celular com a mesma conta. Na conversa, digite @ e escolha Mimic.',
    note: 'O seu plano ou o administrador da conta pode bloquear servidores MCP personalizados.',
  },
  gemini: {
    label: 'Gemini',
    href: 'https://gemini.google.com',
    open: 'Abrir o Gemini',
    steps: ['No computador, abra Configurações e depois Apps conectados.', 'Em Apps personalizados, clique em Adicionar.', 'Cole o endereço e clique em Avançar. Não preencha as credenciais avançadas.'],
    phone: 'Abra o aplicativo do Gemini com a mesma conta e cite o Mimic no pedido.',
    warning: 'O Google só promete esta opção para contas pessoais, nos Estados Unidos, em inglês e com o histórico ligado. Se ela não aparecer na sua conta, use o Claude ou o ChatGPT.',
  },
  code: { label: 'Claude Code' },
}

export const providerLabel = (p) => PROVIDERS[p]?.label ?? 'Token fixo'
