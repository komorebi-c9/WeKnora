import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import test from 'node:test'
import { compileScript, parse } from '@vue/compiler-sfc'
import ts from 'typescript'
import * as vue from 'vue'
import * as integration from './mcpServerIntegration'

const filename = new URL('./McpServerIntegrationSettings.vue', import.meta.url)
const { descriptor } = parse(readFileSync(filename, 'utf8'))
const script = compileScript(descriptor, { id: 'mcp-server-settings-test' }).content
  .replace(/__expose\([^;]*\);/g, '')
  .replace('return __returned__', '__expose(__returned__); return __returned__')
const compiled = ts.transpileModule(script, {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
}).outputText

const flush = async () => {
  await new Promise<void>(resolve => setImmediate(resolve))
  await vue.nextTick()
}

async function fixture(admin = true) {
  const calls = { knowledgeBases: 0, sharedKnowledgeBases: 0, agents: 0, deletes: 0 }
  const messages: string[] = []
  const saved: any[] = []
  const resources = vue.reactive({
    rawKnowledgeBases: [] as { id: string; name: string }[],
    agents: [] as { id: string; name: string }[],
    async ensureKnowledgeBases() {
      calls.knowledgeBases++
      resources.rawKnowledgeBases = [{ id: 'own-kb', name: 'Own knowledge base' }]
    },
    async ensureAgents() {
      calls.agents++
      resources.agents = [{ id: 'agent', name: 'Default agent' }]
    },
  })
  const organization = vue.reactive({
    error: null,
    sharedKnowledgeBases: [] as { knowledge_base: { id: string; name: string } }[],
    async fetchSharedKnowledgeBases() {
      calls.sharedKnowledgeBases++
      organization.sharedKnowledgeBases = [
        { knowledge_base: { id: 'shared-kb', name: 'Shared knowledge base' } },
      ]
    },
  })
  const endpoint = {
    id: 'endpoint', name: 'Docs', description: '', enabled: true, path: '/mcp/endpoint',
    knowledge_base_ids: ['shared-kb'], tools: ['ask'], default_agent_id: 'agent',
    rate_limit_per_minute: 60,
  }
  const dependencies: Record<string, unknown> = {
    vue,
    'vue-i18n': { useI18n: () => ({ t: (key: string) => key }) },
    'tdesign-vue-next': { MessagePlugin: {
      error: assert.fail,
      warning: (message: string) => messages.push(message),
      success: () => {},
    } },
    '@/stores/auth': { useAuthStore: () => ({ hasRole: () => admin }) },
    '@/utils/clipboard': { copyWithToast: assert.fail },
    '@/composables/useApiBaseUrlDisplay': { useApiBaseUrlDisplay: () => ({ apiBaseUrlDisplay: vue.ref('https://example.com') }) },
    '@/components/settings/SettingDrawer.vue': { default: {} },
    '@/stores/chatResources': { useChatResourcesStore: () => resources },
    '@/stores/organization': { useOrganizationStore: () => organization },
    '@/api/mcp-endpoint': {
      listMcpEndpoints: async () => ({ data: [endpoint] }),
      deleteMcpEndpoint: async () => {
        calls.deletes++
        return {}
      },
      updateMcpEndpoint: async (_id: string, payload: unknown) => {
        saved.push(payload)
        return { data: endpoint }
      },
      getMcpEndpointToolCatalog: async () => ({ data: {
        groups: ['retrieve', 'chat'],
        tools: [
          { name: 'search_knowledge', group: 'retrieve', destructive: false },
          { name: 'ask', group: 'chat', destructive: false },
        ],
        default_tools: ['search_knowledge', 'ask'],
      } }),
    },
    './mcpServerIntegration': integration,
  }
  const exports: any = {}
  runInNewContext(compiled, {
    exports,
    require(name: string) {
      assert.ok(name in dependencies, `Unexpected dependency: ${name}`)
      return dependencies[name]
    },
  })
  const component = exports.default
  component.render = () => null
  const renderer = vue.createRenderer<any, any>({
    createElement: () => ({}), createText: () => ({}), createComment: () => ({}),
    insert() {}, remove() {}, setElementText() {}, setText() {}, patchProp() {},
    parentNode: () => null, nextSibling: () => null,
  })
  const app = renderer.createApp(component)
  const state: any = app.mount({})
  await flush()
  return { state, endpoint, calls, messages, saved, close: () => app.unmount() }
}

test('connection settings -> configuration loads named own/shared KBs and agents', async t => {
  const f = await fixture()
  t.after(f.close)
  f.state.handleMenuClick({ value: 'connect' }, f.endpoint)
  assert.equal(f.state.wizardStep, 1)
  assert.deepEqual(f.calls, { knowledgeBases: 0, sharedKnowledgeBases: 0, agents: 0, deletes: 0 })

  // Both the Back button and the configuration step use this handler.
  f.state.goToWizardStep(0)
  assert.equal(f.state.wizardStep, 0)
  assert.equal(f.state.kbLoading, true)
  await flush()

  assert.deepEqual(f.calls, { knowledgeBases: 1, sharedKnowledgeBases: 1, agents: 1, deletes: 0 })
  assert.deepEqual(Array.from(f.state.kbOptions, (option: unknown) => ({ ...option as object })), [
    { value: 'own-kb', label: 'Own knowledge base' },
    { value: 'shared-kb', label: 'Shared knowledge base' },
  ])
  assert.equal(f.state.agentOptions[0].label, 'Default agent')
  assert.deepEqual([...f.state.form.knowledge_base_ids], ['shared-kb'])
  assert.equal(f.state.kbLoading, false)

  f.state.goToWizardStep(0)
  await flush()
  assert.deepEqual(f.calls, { knowledgeBases: 1, sharedKnowledgeBases: 1, agents: 1, deletes: 0 },
    'clicking the active configuration step must not reload options')
})

for (const mode of ['create', 'edit'] as const) {
  test(`direct ${mode} still loads configuration options`, async t => {
    const f = await fixture()
    t.after(f.close)
    if (mode === 'create') f.state.openCreate()
    else f.state.openEdit(f.endpoint)
    await flush()
    assert.equal(f.state.wizardStep, 0)
    assert.deepEqual(f.calls, { knowledgeBases: 1, sharedKnowledgeBases: 1, agents: 1, deletes: 0 })
    assert.equal(f.state.kbOptions.length, 2)
    assert.deepEqual([...f.state.form.knowledge_base_ids], mode === 'create' ? [] : ['shared-kb'])
  })
}

test('the connection step offers the HTTP snippets and no STDIO fallback', async t => {
  const f = await fixture()
  t.after(f.close)
  f.state.openEdit(f.endpoint, 1, 'mcp_fixture_token')
  await flush()

  assert.deepEqual(
    [...f.state.connectSnippets.map((snippet: { key: string }) => snippet.key)],
    ['http', 'vscode', 'claudeCode'],
  )
  assert.match(f.state.connectSnippets[0].text, /"lolr-docs"/)
})

test('the ask tool stays hidden, unticked and out of the payload', async t => {
  const f = await fixture()
  t.after(f.close)
  f.state.openCreate()
  await flush()

  assert.deepEqual(f.state.groupedTools.map((group: { group: string }) => group.group), ['retrieve'])
  assert.equal(f.state.toolSelections.ask, undefined)
  assert.deepEqual([...f.state.selectedToolNames], ['search_knowledge'])
  assert.equal(f.state.askSelected, false)

  const payload = f.state.buildPayload()
  assert.deepEqual([...payload.tools], ['search_knowledge'])
  assert.equal(payload.default_agent_id, '')
})

test('an endpoint carrying ask no longer selects it when edited', async t => {
  const f = await fixture()
  t.after(f.close)
  f.state.openEdit(f.endpoint)
  await flush()

  assert.equal(f.state.toolSelections.ask, undefined)
  assert.deepEqual([...f.state.buildPayload().tools], [])
})

test('shared endpoints connect at /mcp with a bearer Orion key and hide token rotation', async t => {
  const f = await fixture()
  t.after(f.close)
  Object.assign(f.endpoint, { shared: true, path: '/mcp', tenant_id: 42 })
  f.state.openEdit(f.endpoint, 1)
  await flush()

  assert.equal(f.state.endpointUrl(f.endpoint), 'https://example.com/mcp')
  assert.deepEqual(
    [...f.state.connectSnippets.map((snippet: { key: string }) => snippet.key)],
    ['http', 'vscode', 'claudeCode'],
  )
  const headers = JSON.parse(f.state.connectSnippets[0].text).mcpServers['lolr-docs'].headers
  assert.deepEqual({ ...headers }, { Authorization: 'Bearer <YOUR_ORION_API_KEY>' })
  assert.deepEqual(
    [...f.state.menuOptions(f.endpoint).map((option: { value: string }) => option.value)],
    ['connect', 'toggle'],
  )
})

test('the shared endpoint cannot be deleted from the page', async t => {
  const f = await fixture()
  t.after(f.close)
  Object.assign(f.endpoint, { shared: true, path: '/mcp' })
  await f.state.removeEndpoint(f.endpoint)

  assert.equal(f.calls.deletes, 0, 'the delete API must not be called for the shared row')
  assert.deepEqual(f.messages, ['integrations.mcpserver.sharedDeleteBlocked'])
})

test('the shared endpoint can still change its exposed tools', async t => {
  const f = await fixture()
  t.after(f.close)
  Object.assign(f.endpoint, { shared: true, path: '/mcp' })
  f.state.openEdit(f.endpoint)
  await flush()

  f.state.setToolSelected('search_knowledge', true)
  await f.state.saveForm()
  await flush()

  assert.equal(f.saved.length, 1, 'saving a shared endpoint must reach the update API')
  assert.deepEqual([...f.saved[0].tools], ['search_knowledge'])
  assert.equal('shared' in f.saved[0], false)
})

test('the shared row is system-provisioned, so payloads never carry a shared flag', async t => {
  const f = await fixture()
  t.after(f.close)
  Object.assign(f.endpoint, { shared: true, path: '/mcp', tenant_id: 42 })
  f.state.openEdit(f.endpoint)
  await flush()

  // The row can only be edited (name, scope, tools, enabled); whether it is
  // shared is decided by the backend and never sent by the UI.
  assert.equal('shared' in f.state.buildPayload(), false)
  assert.equal(f.state.buildPayload().name, 'Docs')

  f.state.openCreate()
  await flush()
  assert.equal('shared' in f.state.buildPayload(), false)
})

test('non-admins only get the connection view, never the configuration form', async t => {
  const f = await fixture(false)
  t.after(f.close)

  f.state.openEdit(f.endpoint)
  await flush()

  assert.equal(f.state.wizardStep, 1, 'the card must open the connection step for members')
  assert.equal(f.state.drawerTitle, 'integrations.mcpserver.sectionConnect')
  assert.equal(f.state.isAdmin, false)

  // Even an explicit jump back to the configuration step is refused.
  f.state.goToWizardStep(0)
  assert.equal(f.state.wizardStep, 1)
  assert.deepEqual(f.calls, { knowledgeBases: 0, sharedKnowledgeBases: 0, agents: 0, deletes: 0 },
    'members must not trigger the admin-only option loaders')

  // The connection snippets are still available.
  assert.deepEqual(
    [...f.state.connectSnippets.map((snippet: { key: string }) => snippet.key)],
    ['http', 'vscode', 'claudeCode'],
  )
})

test('returning from connection settings preserves unsaved configuration', async t => {
  const f = await fixture()
  t.after(f.close)
  f.state.openEdit(f.endpoint)
  await flush()
  f.state.form.name = 'Edited name'
  f.state.form.knowledge_base_ids = ['own-kb', 'shared-kb']
  f.state.form.default_agent_id = ''

  f.state.goToWizardStep(1)
  f.state.goToWizardStep(0)
  await flush()

  assert.equal(f.state.form.name, 'Edited name')
  assert.deepEqual([...f.state.form.knowledge_base_ids], ['own-kb', 'shared-kb'])
  assert.equal(f.state.form.default_agent_id, '')
  assert.deepEqual([...f.endpoint.knowledge_base_ids], ['shared-kb'])
  assert.deepEqual(f.calls, { knowledgeBases: 2, sharedKnowledgeBases: 2, agents: 2, deletes: 0 },
    'returning to configuration must reload options even after an earlier load')
})
