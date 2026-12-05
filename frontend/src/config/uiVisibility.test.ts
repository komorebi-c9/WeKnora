import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'

import { INTEGRATION_PREVIEW_ITEMS } from './integrations'
import { integrationSectionKey } from './settingsRoute'
import { HIDDEN_SETTINGS_NAV_KEYS, SETTINGS_NAV_GROUP_KEYS } from './settingsAccess'
import { HIDDEN_SIDEBAR_ITEM_KEYS, HIDDEN_SIDEBAR_ITEMS, HIDDEN_PARSER_ENGINE_NAMES, HIDDEN_KB_INFO_ROWS, HIDDEN_KB_CONFIG_SECTION_KEYS, HIDDEN_KB_STORAGE_MANAGE_INSTANCES, HIDDEN_SYSTEM_CREATE_USER, HIDDEN_SYSTEM_SETTING_KEYS, HIDDEN_SYSTEM_OTHER_SETTINGS_TAB, HIDDEN_SYSTEM_SECTION_TABS, HIDDEN_SYSTEM_PRIORITY_HINT } from './uiVisibility'

const settingsSource = readFileSync(
  new URL('../views/settings/Settings.vue', import.meta.url),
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
