/**
 * Pure helpers for the "WeKnora as MCP server" integration page. Kept free
 * of Vue so the snippet builders can be unit-tested with node:test.
 */

export const MCP_TOKEN_PLACEHOLDER = '<YOUR_TOKEN>'

/**
 * Shared endpoints are authenticated per user: the client sends the caller's
 * own Orion API key (an `sk-...` key) instead of an endpoint token. It travels
 * as a standard `Authorization: Bearer` header, so every MCP client's built-in
 * bearer support works without a custom NS-SK header. The placeholder is
 * deliberately distinct from MCP_TOKEN_PLACEHOLDER so a copied snippet never
 * looks like it accepts a WeKnora endpoint token.
 */
export const MCP_ORION_SK_PLACEHOLDER = '<YOUR_ORION_API_KEY>'

/**
 * Derive the public MCP URL from the displayed API base (".../api/v1") and
 * the endpoint path ("/mcp/<id>") returned by the backend.
 */
export function buildMcpEndpointUrl(apiBaseUrl: string, endpointPath: string): string {
  const base = (apiBaseUrl || '').trim().replace(/\/+$/, '').replace(/\/api\/v1$/, '')
  const path = endpointPath.startsWith('/') ? endpointPath : `/${endpointPath}`
  return `${base}${path}`
}

/**
 * Prefix every generated mcpServers key, so a client that already has other
 * servers never sees this endpoint's slug collide with one of them.
 */
export const MCP_SERVER_KEY_PREFIX = 'lolr'

/**
 * Sanitize an endpoint name into an mcpServers key. Names that leave no
 * ASCII characters (e.g. Chinese) fall back to the endpoint id so two such
 * endpoints never collide in the client configuration.
 */
export function mcpServerKey(name: string, id = ''): string {
  const slug = (name || '')
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
  if (slug) return `${MCP_SERVER_KEY_PREFIX}-${slug}`
  const idSlug = (id || '').replace(/[^a-z0-9]/gi, '').slice(0, 8).toLowerCase()
  return idSlug ? `${MCP_SERVER_KEY_PREFIX}-${idSlug}` : MCP_SERVER_KEY_PREFIX
}

/** Cursor-compatible JSON for a native Streamable HTTP connection. Other clients use their own setup format. */
export function buildHttpClientSnippet(name: string, url: string, token: string, id = ''): string {
  return JSON.stringify(
    {
      mcpServers: {
        [mcpServerKey(name, id)]: {
          url,
          headers: { Authorization: `Bearer ${token || MCP_TOKEN_PLACEHOLDER}` },
        },
      },
    },
    null,
    2,
  )
}

/** Ready-to-copy workspace .vscode/mcp.json for a native HTTP connection. */
export function buildVsCodeClientSnippet(name: string, url: string, token: string, id = ''): string {
  return JSON.stringify(
    {
      servers: {
        [mcpServerKey(name, id)]: {
          type: 'http',
          url,
          headers: { Authorization: `Bearer ${token || MCP_TOKEN_PLACEHOLDER}` },
        },
      },
    },
    null,
    2,
  )
}

/** One-liner for Claude Code. */
export function buildClaudeCodeCommand(name: string, url: string, token: string, id = ''): string {
  const auth = `Authorization: Bearer ${token || MCP_TOKEN_PLACEHOLDER}`
  return `claude mcp add --transport http ${mcpServerKey(name, id)} ${url} --header "${auth}"`
}

/** Fallback when native HTTP/Bearer setup is unavailable, including Claude Desktop without Request headers. */
export function buildStdioBridgeSnippet(name: string, url: string, token: string, id = ''): string {
  return JSON.stringify(
    {
      mcpServers: {
        [mcpServerKey(name, id)]: {
          command: 'npx',
          args: ['-y', 'mcp-remote@0.15.1', url, '--header', 'Authorization:${WEKNORA_MCP_AUTH}'],
          env: { WEKNORA_MCP_AUTH: `Bearer ${token || MCP_TOKEN_PLACEHOLDER}` },
        },
      },
    },
    null,
    2,
  )
}

function orionCredentialHeaders(): Record<string, string> {
  return { Authorization: `Bearer ${MCP_ORION_SK_PLACEHOLDER}` }
}

/** Cursor-compatible JSON for the tenant-wide shared endpoint (Orion bearer key). */
export function buildSharedHttpClientSnippet(name: string, url: string, id = ''): string {
  return JSON.stringify(
    {
      mcpServers: {
        [mcpServerKey(name, id)]: {
          url,
          headers: orionCredentialHeaders(),
        },
      },
    },
    null,
    2,
  )
}

/** Ready-to-copy workspace .vscode/mcp.json for the shared endpoint. */
export function buildSharedVsCodeClientSnippet(name: string, url: string, id = ''): string {
  return JSON.stringify(
    {
      servers: {
        [mcpServerKey(name, id)]: {
          type: 'http',
          url,
          headers: orionCredentialHeaders(),
        },
      },
    },
    null,
    2,
  )
}

/** Claude Code one-liner for the shared endpoint (Orion bearer key). */
export function buildSharedClaudeCodeCommand(name: string, url: string, id = ''): string {
  const auth = `Authorization: Bearer ${MCP_ORION_SK_PLACEHOLDER}`
  return `claude mcp add --transport http ${mcpServerKey(name, id)} ${url} --header "${auth}"`
}

export interface ToolCatalogEntry {
  name: string
  group: string
  destructive: boolean
}

export interface GroupedTools<T extends ToolCatalogEntry> {
  group: string
  tools: T[]
}

/** Group catalog entries in the backend's group order, dropping empty groups. */
export function groupTools<T extends ToolCatalogEntry>(groups: string[], tools: T[]): GroupedTools<T>[] {
  const known = new Set(groups)
  const order = [...groups, ...tools.map((t) => t.group).filter((g) => !known.has(g))]
  const out: GroupedTools<T>[] = []
  for (const group of Array.from(new Set(order))) {
    const members = tools.filter((t) => t.group === group)
    if (members.length > 0) out.push({ group, tools: members })
  }
  return out
}

/** Summarize a knowledge-base scope for the card: empty means "all". */
export function summarizeScope(ids: string[] | null | undefined, names: Record<string, string>): string[] {
  return (ids || []).map((id) => names[id] || id)
}
