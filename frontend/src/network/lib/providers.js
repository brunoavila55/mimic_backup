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
  code: { label: 'Claude Code' },
}

export const providerLabel = (p) => PROVIDERS[p]?.label ?? 'Token fixo'

/** Opens a new conversation with the text ready. The person still has to send it. */
export const claudeUrl = (text) => `https://claude.ai/new${text ? `?q=${encodeURIComponent(text)}` : ''}`
export const CHATGPT_URL = 'https://chatgpt.com/'
export const askAbout = (name, problem = '[o que está acontecendo e desde quando]') => `Use o Mimic e investigue o equipamento ${name}: ${problem}`
