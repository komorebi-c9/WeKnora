import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

import { INTEGRATION_PREVIEW_ITEMS } from './integrations'
import { integrationSectionKey } from './settingsRoute'
import { HIDDEN_SETTINGS_NAV_KEYS, SETTINGS_NAV_GROUP_KEYS } from './settingsAccess'
import { HIDDEN_SIDEBAR_ITEM_KEYS, HIDDEN_SIDEBAR_ITEMS, HIDDEN_PARSER_ENGINE_NAMES, HIDDEN_KB_INFO_ROWS, HIDDEN_KB_CONFIG_SECTION_KEYS, HIDDEN_KB_STORAGE_MANAGE_INSTANCES, HIDDEN_KB_VECTOR_STORE_GO_SETTINGS, HIDDEN_SYSTEM_CREATE_USER, HIDDEN_SYSTEM_SETTING_KEYS, HIDDEN_SYSTEM_OTHER_SETTINGS_TAB, HIDDEN_SYSTEM_SECTION_TABS, HIDDEN_SYSTEM_PRIORITY_HINT, HIDDEN_SIDEBAR_PANEL, HIDDEN_NEW_USER_GUIDE, HIDDEN_RESOURCE_SCOPE_MINE, HIDDEN_KB_LIST_TITLE } from './uiVisibility'

const settingsSource = readFileSync(
  new URL('../views/settings/Settings.vue', import.meta.url),
  'utf8',
)

const platformLayoutSource = readFileSync(
  new URL('../views/platform/index.vue', import.meta.url),
  'utf8',
)

const contextualGuidesSource = readFileSync(
  new URL('./contextualGuides.ts', import.meta.url),
  'utf8',
)

const commandPaletteCommandsSource = readFileSync(
  new URL('../components/GlobalCommandPalette/commands.ts', import.meta.url),
  'utf8',
)

const resourceListToolbarSource = readFileSync(
  new URL('../components/ResourceListToolbar.vue', import.meta.url),
  'utf8',
)

const kbListSource = readFileSync(
  new URL('../views/knowledge/KnowledgeBaseList.vue', import.meta.url),
  'utf8',
)

const agentListSource = readFileSync(
  new URL('../views/agent/AgentList.vue', import.meta.url),
  'utf8',
)

const parserEngineSettingsSource = readFileSync(
  new URL('../views/settings/ParserEngineSettings.vue', import.meta.url),
  'utf8',
)

const kbInfoPopoverSource = readFileSync(
  new URL('../components/KBInfoPopover.vue', import.meta.url),
  'utf8',
)

const kbEditorSource = readFileSync(
  new URL('../views/knowledge/KnowledgeBaseEditorModal.vue', import.meta.url),
  'utf8',
)

const kbStorageSettingsSource = readFileSync(
  new URL('../views/knowledge/settings/KBStorageSettings.vue', import.meta.url),
  'utf8',
)

const kbVectorStoreSettingsSource = readFileSync(
  new URL('../views/knowledge/settings/KBVectorStoreSettings.vue', import.meta.url),
  'utf8',
)

const userManagementSource = readFileSync(
  new URL('../views/system/UserManagement.vue', import.meta.url),
  'utf8',
)

const systemSettingsSource = readFileSync(
  new URL('../views/system/SystemSettings.vue', import.meta.url),
  'utf8',
)

// 组件里所有形如 key: 'xxx' 的字面量：既包含导航项，也包含分组 key。
// 取超集即可满足"隐藏 key 必须存在"的包含性断言。
const componentKeys = new Set(
  Array.from(settingsSource.matchAll(/key:\s*'([a-z0-9_-]+)'/g), (match) => match[1]!),
)

const integrationKeys = INTEGRATION_PREVIEW_ITEMS.map((item) => integrationSectionKey(item.key))

const knownSettingKeys = new Set<string>([...componentKeys, ...integrationKeys])

/** 与 Settings.vue 中 DEV 告警同口径：返回写错的隐藏 key。 */
function unknownHiddenKeys(hidden: Iterable<string>, known: Set<string> = knownSettingKeys) {
  return [...hidden].filter((key) => !known.has(key))
}

test('every hidden settings key maps to a real group or section', () => {
  assert.deepEqual(unknownHiddenKeys(HIDDEN_SETTINGS_NAV_KEYS), [])
})

test('the key check is not vacuous', () => {
  // 拼错/已废弃的 key 必须被判为未知，否则上面的断言等于没校验。
  assert.deepEqual(unknownHiddenKeys(['model_runtime']), ['model_runtime'])
  assert.deepEqual(unknownHiddenKeys(['skills', 'mcp']), ['skills', 'mcp'])
})

test('declared group keys match the groups declared in Settings.vue', () => {
  // 只截取 navGroups 这一段：段内的 key: 'xxx' 全部是分组 key，
  // 分区 key 是以字符串数组形式传给 pickItems 的，不会命中这个模式。
  const start = settingsSource.indexOf('const navGroups = computed')
  const end = settingsSource.indexOf('const handleNavClick')
  assert.ok(start > 0 && end > start, 'Settings.vue 结构变化，请同步本测试的切片边界')
  const declaredGroups = Array.from(
    settingsSource.slice(start, end).matchAll(/key:\s*'([a-z0-9_]+)'/g),
    (match) => match[1]!,
  )
  assert.deepEqual(
    [...SETTINGS_NAV_GROUP_KEYS].sort(),
    declaredGroups.sort(),
    'settingsAccess 与 Settings.vue 的分组 key 必须一致',
  )
  for (const group of SETTINGS_NAV_GROUP_KEYS) {
    assert.ok(componentKeys.has(group), `分组 key ${group} 未出现在 Settings.vue 中`)
  }
})

test('hidden sidebar keys are limited to the supported set', () => {
  for (const key of HIDDEN_SIDEBAR_ITEMS) {
    assert.ok(
      (HIDDEN_SIDEBAR_ITEM_KEYS as readonly string[]).includes(key),
      `未知的左侧栏隐藏 key: ${key}`,
    )
  }
})

test('hidden parser engine names are real engines and are filtered in the view', () => {
  // ENGINE_ORDER 列出了该页展示的全部引擎名，用它当"合法引擎名"的对照表，
  // 避免在这里再抄一份列表。
  const orderBlock = parserEngineSettingsSource.slice(
    parserEngineSettingsSource.indexOf('const ENGINE_ORDER'),
    parserEngineSettingsSource.indexOf('const sortedEngines'),
  )
  const knownEngines = new Set(
    Array.from(orderBlock.matchAll(/^\s{2}([a-z0-9_]+):/gm), (match) => match[1]!),
  )
  assert.ok(knownEngines.size > 0, 'ParserEngineSettings.vue 结构变化，请同步本测试的切片边界')

  for (const name of HIDDEN_PARSER_ENGINE_NAMES) {
    assert.ok(knownEngines.has(name), `未知的解析引擎隐藏 key: ${name}`)
  }

  // 只声明不接线等于没隐藏：确认渲染列表确实做了过滤。
  assert.match(
    parserEngineSettingsSource,
    /filter\(\s*e\s*=>\s*!HIDDEN_PARSER_ENGINE_NAMES\.has\(e\.Name\)\s*\)/,
    '解析引擎列表未按 HIDDEN_PARSER_ENGINE_NAMES 过滤',
  )
})

test('hidden KB info rows are wired in the info card', () => {
  assert.deepEqual([...HIDDEN_KB_INFO_ROWS], ['source'])
  // 只声明不接线等于没隐藏：确认来源行确实按开关收起。
  assert.match(
    kbInfoPopoverSource,
    /v-else-if="showSourceRow && effectiveKBPermission"/,
    '知识库信息卡的来源行未按 HIDDEN_KB_INFO_ROWS 过滤',
  )
})

test('the datasource menu and panel honor the hidden KB section switch', () => {
  assert.ok(HIDDEN_KB_CONFIG_SECTION_KEYS.has('datasource'))
  assert.ok(kbEditorSource.includes("!isKbSectionHidden('datasource')"), 'datasource 菜单未接入隐藏开关')
  assert.match(
    kbEditorSource,
    /currentSection === 'datasource' && !isKbSectionHidden\('datasource'\)/,
    'datasource 面板未接入隐藏开关',
  )
})

test('only the go-to vector store settings link is hidden', () => {
  assert.ok(
    !new Set<string>(HIDDEN_KB_CONFIG_SECTION_KEYS).has('vectorStore'),
    '不应隐藏向量存储菜单',
  )
  assert.ok(
    kbEditorSource.includes("{ key: 'vectorStore', icon: 'data-base'"),
    '向量存储菜单未保留',
  )
  assert.equal(HIDDEN_KB_VECTOR_STORE_GO_SETTINGS, true)
  assert.match(
    kbVectorStoreSettingsSource,
    /v-if="!HIDDEN_KB_VECTOR_STORE_GO_SETTINGS"[\s\S]*?goGlobalSettings/,
    '「前往向量存储设置」链接未按开关隐藏',
  )
})

test('the manage storage instances link is hidden', () => {
  assert.equal(HIDDEN_KB_STORAGE_MANAGE_INSTANCES, true)
  assert.match(
    kbStorageSettingsSource,
    /v-if="!HIDDEN_KB_STORAGE_MANAGE_INSTANCES"[^>]*>\{\{ \$t\('kbSettings\.storage\.manageInstances'\) \}\}/,
    '管理存储实例链接未按开关隐藏',
  )
})

test('the system settings create user button is hidden', () => {
  assert.equal(HIDDEN_SYSTEM_CREATE_USER, true)
  assert.match(
    userManagementSource,
    /<CreateUserDialog v-if="!HIDDEN_SYSTEM_CREATE_USER"/,
    '创建用户按钮未按开关隐藏',
  )
})

test('the hidden system setting rows are filtered from their sections', () => {
  assert.deepEqual([...HIDDEN_SYSTEM_SETTING_KEYS], [
    'tenant.auto_create_api_key',
    'tenant.auto_accept_invitation',
    'sandbox.docker_enabled',
  ])
  assert.match(
    systemSettingsSource,
    /\.filter\(\(item\) => !HIDDEN_SYSTEM_SETTING_KEYS\.has\(item\.key\)\)/,
    '空间默认值配置行未按 HIDDEN_SYSTEM_SETTING_KEYS 过滤',
  )
})

test('the system settings other tab is hidden', () => {
  assert.equal(HIDDEN_SYSTEM_OTHER_SETTINGS_TAB, true)
  assert.match(
    systemSettingsSource,
    /!HIDDEN_SYSTEM_OTHER_SETTINGS_TAB && unknownSettings\.value\.length > 0/,
    '其他配置页签未按开关隐藏',
  )
})

test('the tenant and runtime system settings tabs are hidden', () => {
  assert.deepEqual([...HIDDEN_SYSTEM_SECTION_TABS], ['tenant', 'runtime'])
  assert.match(
    systemSettingsSource,
    /\.filter\(\(tab\) => !HIDDEN_SYSTEM_SECTION_TABS\.has\(tab\.key\)\)/,
    '系统设置页签未按 HIDDEN_SYSTEM_SECTION_TABS 过滤',
  )
  assert.match(
    systemSettingsSource,
    /if \(HIDDEN_SYSTEM_SECTION_TABS\.has\(panel\)\) return/,
    '隐藏页签仍可被 ?panel= 深链打开',
  )
})

test('the system settings priority hint icon and popover are hidden', () => {
  assert.equal(HIDDEN_SYSTEM_PRIORITY_HINT, true)
  assert.match(
    systemSettingsSource,
    /<t-popup v-if="!HIDDEN_SYSTEM_PRIORITY_HINT"/,
    '配置来源与优先级提示未按开关隐藏',
  )
})

test('the whole sidebar panel is hidden', () => {
  assert.equal(HIDDEN_SIDEBAR_PANEL, true)
  assert.match(
    platformLayoutSource,
    /<Menu v-if="!HIDDEN_SIDEBAR_PANEL"/,
    '左侧栏未按开关条件挂载',
  )
})

test('the global new user guide is enabled and its wiring stays intact', () => {
  assert.equal(HIDDEN_NEW_USER_GUIDE, false)
  assert.match(
    platformLayoutSource,
    /<NewUserGuide v-if="!HIDDEN_NEW_USER_GUIDE"/,
    '全局新手引导未按开关条件挂载',
  )
  // 开关翻回 true 时组件不挂载，情境引导不能等它播完；
  // 该函数必须在开关为 true 时直接放行，否则情境引导永不显示。
  assert.match(
    contextualGuidesSource,
    /if \(HIDDEN_NEW_USER_GUIDE\) return true/,
    'isGlobalUserGuideDone 未在全局引导关闭时短路放行',
  )
  // 开关为 true 时监听 OPEN_NEW_USER_GUIDE_EVENT 的组件不挂载，
  // 命令面板需过滤该命令，避免点了没反应。
  assert.match(
    commandPaletteCommandsSource,
    /cmd\.id !== 'open-product-tour'/,
    '命令面板未过滤掉「新手引导」命令',
  )
})

test('the "本空间" resource scope is filtered out of the list toolbar', () => {
  assert.equal(HIDDEN_RESOURCE_SCOPE_MINE, true)
  assert.match(
    resourceListToolbarSource,
    /item\.value !== 'mine'/,
    '筛选栏未按开关过滤掉「本空间」',
  )
})

test('the default list scope falls back to "all" when the "本空间" scope is hidden', () => {
  // mine 是 contributor 及以上角色的默认 scope。筛选项被裁剪后若默认值仍是
  // mine，页面会停在 mine 视图上、却没有任何高亮的筛选项（无从切换）。
  assert.match(
    kbListSource,
    /HIDDEN_RESOURCE_SCOPE_MINE\s*\?\s*'all'/,
    '知识库页的默认 scope 未在开关打开时回落到 all',
  )
  assert.match(
    agentListSource,
    /HIDDEN_RESOURCE_SCOPE_MINE\s*\?\s*'all'/,
    '智能体页的默认 scope 未在开关打开时回落到 all',
  )
  // 旧书签/外链可能带 ?scope=mine，进入后必须归一到 all。
  assert.match(
    kbListSource,
    /HIDDEN_RESOURCE_SCOPE_MINE && val === 'mine'/,
    '知识库页未把旧链接的 scope=mine 归一到 all',
  )
  assert.match(
    agentListSource,
    /HIDDEN_RESOURCE_SCOPE_MINE && val === 'mine'/,
    '智能体页未把旧链接的 scope=mine 归一到 all',
  )
})

test('the knowledge base list big title is hidden without rendering the subtitle', () => {
  assert.equal(HIDDEN_KB_LIST_TITLE, true)
  assert.match(
    kbListSource,
    /<div v-if="!HIDDEN_KB_LIST_TITLE" class="header"/,
    '知识库列表页的大标题行未按开关隐藏',
  )
  assert.doesNotMatch(
    kbListSource,
    /class="header-subtitle"/,
    '知识库列表页的副标题未删除',
  )
  assert.doesNotMatch(
    kbListSource,
    /\$t\('knowledgeList\.subtitle'\)/,
    '知识库列表页仍在渲染副标题文案',
  )
})

test('the knowledge base list actions sit after the search box', () => {
  // ResourceListToolbar 的 actions 插槽必须紧跟搜索框，避免按钮回到标题行。
  const searchIndex = resourceListToolbarSource.indexOf('class="search-input"')
  const actionsSlotIndex = resourceListToolbarSource.indexOf('<slot name="actions" />')
  assert.ok(
    searchIndex >= 0 && actionsSlotIndex > searchIndex,
    'toolbar 的 actions 插槽未放在搜索框之后',
  )

  const toolbarStart = kbListSource.indexOf('<ResourceListToolbar')
  const toolbarEnd = kbListSource.indexOf('</ResourceListToolbar>', toolbarStart)
  assert.ok(toolbarStart >= 0 && toolbarEnd > toolbarStart, '知识库页未渲染 ResourceListToolbar')
  const toolbarBlock = kbListSource.slice(toolbarStart, toolbarEnd)
  assert.match(toolbarBlock, /<template #actions>/, '知识库页未使用 toolbar 的 actions 插槽')
  assert.doesNotMatch(kbListSource, /class="header-actions"/, '操作按钮组仍留在标题行')

  const sortIndex = toolbarBlock.indexOf('<ResourceSortControl')
  const createIndex = toolbarBlock.indexOf("$t('knowledgeList.create')")
  const settingsIndex = toolbarBlock.indexOf("$t('general.allSettings')")
  assert.ok(
    sortIndex >= 0 && createIndex > sortIndex && settingsIndex > createIndex,
    '排序 / 新建知识库 / 全部设置未按该顺序出现在搜索框后',
  )
})
