import assert from 'node:assert/strict'
import test from 'node:test'
import {
  buildClaudeCodeCommand,
  buildHttpClientSnippet,
  buildSharedClaudeCodeCommand,
  buildSharedHttpClientSnippet,
  buildSharedVsCodeClientSnippet,
  buildVsCodeClientSnippet,
  buildMcpEndpointUrl,
  buildStdioBridgeSnippet,
  groupTools,
  mcpServerKey,
  MCP_ORION_SK_PLACEHOLDER,
  MCP_TOKEN_PLACEHOLDER,
} from './mcpServerIntegration'

test('buildMcpEndpointUrl strips the api prefix and joins the endpoint path', () => {
  assert.equal(buildMcpEndpointUrl('https://kb.example.com/api/v1', '/mcp/abc'), 'https://kb.example.com/mcp/abc')
  assert.equal(buildMcpEndpointUrl('https://kb.example.com/api/v1/', 'mcp/abc'), 'https://kb.example.com/mcp/abc')
  assert.equal(buildMcpEndpointUrl('http://localhost:8080', '/mcp/x'), 'http://localhost:8080/mcp/x')
})

test('mcpServerKey slugs the endpoint name', () => {
  assert.equal(mcpServerKey('Docs Bot!'), 'lolr-docs-bot')
  assert.equal(mcpServerKey('  '), 'lolr')
  assert.equal(mcpServerKey('产品知识库'), 'lolr')
  assert.equal(mcpServerKey('产品知识库', '3f9a2c1e-aaaa'), 'lolr-3f9a2c1e')
  assert.notEqual(mcpServerKey('知识库A', 'id-one'), mcpServerKey('知识库B', 'id-two'))
})

test('http snippet carries url and bearer header', () => {
  const parsed = JSON.parse(buildHttpClientSnippet('Docs', 'https://h/mcp/1', 'mcp_t'))
  assert.deepEqual(parsed, {
    mcpServers: { 'lolr-docs': { url: 'https://h/mcp/1', headers: { Authorization: 'Bearer mcp_t' } } },
  })
})

test('snippets fall back to a placeholder when no token is known', () => {
  assert.match(buildHttpClientSnippet('a', 'u', ''), new RegExp(MCP_TOKEN_PLACEHOLDER))
  assert.match(buildClaudeCodeCommand('a', 'u', ''), new RegExp(MCP_TOKEN_PLACEHOLDER))
  const bridge = JSON.parse(buildStdioBridgeSnippet('a', 'https://h/mcp/1', ''))
  assert.equal(bridge.mcpServers['lolr-a'].command, 'npx')
  assert.ok(bridge.mcpServers['lolr-a'].args.includes('https://h/mcp/1'))
})

test('claude code command uses the http transport', () => {
  assert.equal(
    buildClaudeCodeCommand('Docs', 'https://h/mcp/1', 'mcp_t'),
    'claude mcp add --transport http lolr-docs https://h/mcp/1 --header "Authorization: Bearer mcp_t"',
  )
})

test('shared snippets authenticate with the caller\'s Orion key as a bearer token', () => {
  const http = JSON.parse(buildSharedHttpClientSnippet('Docs', 'https://h/mcp'))
  assert.deepEqual(http, {
    mcpServers: {
      'lolr-docs': { url: 'https://h/mcp', headers: { Authorization: `Bearer ${MCP_ORION_SK_PLACEHOLDER}` } },
    },
  })

  const vscode = JSON.parse(buildSharedVsCodeClientSnippet('共用端點', 'https://h/mcp', 'tenant-42'))
  assert.deepEqual(vscode, {
    servers: {
      'lolr-tenant42': {
        type: 'http',
        url: 'https://h/mcp',
        headers: { Authorization: `Bearer ${MCP_ORION_SK_PLACEHOLDER}` },
      },
    },
  })

  assert.equal(
    buildSharedClaudeCodeCommand('Docs', 'https://h/mcp'),
    `claude mcp add --transport http lolr-docs https://h/mcp --header "Authorization: Bearer ${MCP_ORION_SK_PLACEHOLDER}"`,
  )
  assert.equal(buildSharedHttpClientSnippet('Docs', 'https://h/mcp').includes('NS-SK'), false)
})

test('groupTools keeps backend order and drops empty groups', () => {
  const grouped = groupTools(['retrieve', 'chat', 'wiki', 'ingest'], [
    { name: 'ask', group: 'chat', destructive: false },
    { name: 'search_knowledge', group: 'retrieve', destructive: false },
    { name: 'delete_document', group: 'ingest', destructive: true },
  ])
  assert.deepEqual(grouped.map((g) => g.group), ['retrieve', 'chat', 'ingest'])
  assert.deepEqual(grouped[0].tools.map((t) => t.name), ['search_knowledge'])
})


test('stdio fallback pins the bridge and passes the bearer value through its env', () => {
  const token = 'mcp_SYNTHETIC_TOKEN_001'
  const config = JSON.parse(buildStdioBridgeSnippet('Docs', 'https://h/mcp/1', token)).mcpServers['lolr-docs']
  assert.deepEqual(config.args, ['-y', 'mcp-remote@0.15.1', 'https://h/mcp/1', '--header', 'Authorization:${WEKNORA_MCP_AUTH}'])
  assert.deepEqual(config.env, { WEKNORA_MCP_AUTH: `Bearer ${token}` })
  assert.equal(JSON.stringify(config.args).includes(token), false)
})

test('stdio fallback keeps the placeholder in env when the one-time token is unavailable', () => {
  const config = JSON.parse(buildStdioBridgeSnippet('Docs', 'https://h/mcp/1', '')).mcpServers['lolr-docs']
  assert.deepEqual(config.env, { WEKNORA_MCP_AUTH: `Bearer ${MCP_TOKEN_PLACEHOLDER}` })
  assert.equal(config.args.includes('Authorization:${WEKNORA_MCP_AUTH}'), true)
  assert.equal(JSON.stringify(config.args).includes(MCP_TOKEN_PLACEHOLDER), false)
})


test('VS Code snippet is a ready workspace mcp.json with native HTTP and bearer auth', () => {
  const config = JSON.parse(buildVsCodeClientSnippet('Docs', 'https://h/mcp/1', 'mcp_fixture'))
  assert.deepEqual(config, {
    servers: { 'lolr-docs': { type: 'http', url: 'https://h/mcp/1', headers: { Authorization: 'Bearer mcp_fixture' } } },
  })
})

test('VS Code snippet uses the endpoint id and placeholder when name and token are unavailable', () => {
  const config = JSON.parse(buildVsCodeClientSnippet('知识库', 'https://h/mcp/2', '', 'id-two'))
  assert.deepEqual(config, {
    servers: { 'lolr-idtwo': { type: 'http', url: 'https://h/mcp/2', headers: { Authorization: `Bearer ${MCP_TOKEN_PLACEHOLDER}` } } },
  })
})
