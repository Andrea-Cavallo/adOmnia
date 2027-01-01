/** Agent CLIs that speak ACP natively; keep in sync with internal/acpagents.Specs (ids are event prefixes). */
export const ACP_AGENTS = [
  { id: 'opencode', label: 'OpenCode', install: 'npm install -g opencode-ai', login: 'opencode auth login' },
  { id: 'vibe', label: 'Mistral Vibe', install: 'uv tool install mistral-vibe', login: 'vibe' },
  { id: 'gemini', label: 'Gemini CLI', install: 'npm install -g @google/gemini-cli', login: 'gemini' },
  { id: 'qwen', label: 'Qwen Code', install: 'npm install -g @qwen-code/qwen-code', login: 'qwen' },
  { id: 'goose', label: 'Goose', install: 'see block.github.io/goose', login: 'goose configure' },
  { id: 'kimi', label: 'Kimi CLI', install: 'uv tool install kimi-cli', login: 'kimi   # then /login' },
  { id: 'codex', label: 'Codex', install: 'npm install -g @zed-industries/codex-acp', login: 'codex login   # or set OPENAI_API_KEY' },
  { id: 'hermes', label: 'Hermes Agent', install: "pip install 'hermes-agent[acp]'", login: 'hermes setup' },
] as const

export type AcpAgentId = (typeof ACP_AGENTS)[number]['id']

const ACP_IDS = new Set<string>(ACP_AGENTS.map((agent) => agent.id))
export const isAcpAgent = (id: string | null): id is AcpAgentId => id !== null && ACP_IDS.has(id)
