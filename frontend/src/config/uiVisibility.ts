/**
 * 交付时的界面裁剪开关（纯展示开关，不改后端鉴权，不能当作权限使用）。
 *
 * 所有"隐藏某个入口"的配置都能在这一屏里找到落点：
 *
 *   ① 设置抽屉的菜单项
 *      → ./settingsAccess.ts 的 HIDDEN_SETTINGS_NAV_KEYS（本文件已 re-export）
 *      → 可填分组 key 隐藏整组，或分区 key 隐藏组内单项；对照表见该文件注释
 *
 *   ② 头像下拉菜单 / 左下角状态区
 *      → ../components/UserMenu.vue 的 HIDDEN_USER_MENU_ITEMS
 *      → 可用 key：identity（身份行）、tenant（空间面板）、notify（通知铃铛）、
 *        help（帮助与文档）、github（GitHub）、logout（退出登录）
 *
 *   ③ 左侧栏入口
 *      → 本文件的 HIDDEN_SIDEBAR_ITEMS / HIDDEN_SIDEBAR_MENU_PATHS
 *      → 整个左侧栏面板：→ 本文件的 HIDDEN_SIDEBAR_PANEL
 *
 *   ④ 共享空间设置弹窗的分区菜单
 *      → 本文件的 HIDDEN_ORG_SETTINGS_SECTIONS
 *
 *   ⑤ 解析引擎设置的引擎卡片
 *      → 本文件的 HIDDEN_PARSER_ENGINE_NAMES
 *
 *   ⑥ 知识库配置分区（知识库设置 / 新建知识库 / 上传确认）
 *      → 本文件的 HIDDEN_KB_CONFIG_SECTION_KEYS
 *      → 支持 graph（知识图谱配置）
 *
 *   ⑦ 新手引导步骤
 *      → 本文件的 HIDDEN_GUIDE_STEPS
 *      → 整个全局新手引导：→ 本文件的 HIDDEN_NEW_USER_GUIDE
 *
 *   ⑧ 知识库信息卡的行
 *      → 本文件的 HIDDEN_KB_INFO_ROWS
 *      → 支持 source（来源）
 *
 * 往对应集合里加 key 即隐藏，删掉即恢复。
 */

export { HIDDEN_SETTINGS_NAV_KEYS } from './settingsAccess.ts'

/** 左侧栏可隐藏的入口。 */
export const HIDDEN_SIDEBAR_ITEM_KEYS = ['search', 'assistant', 'sessions-empty-state'] as const

export type HiddenSidebarItemKey = (typeof HIDDEN_SIDEBAR_ITEM_KEYS)[number]

/**
 * 左侧栏要隐藏的入口：
 *   'search'               → 左上角搜索按钮、侧栏折叠后的搜索图标项，以及 ⌘K / Ctrl+K、"/" 快捷键
 *   'assistant'            → 左上角的 LoLR Knowledge 助手入口
 *   'sessions-empty-state' → 会话列表为空时的「暂无对话」占位文案
 *
 * 深链 `?cmdk=` 不受影响（只藏入口，不封锁入口链接）。
 */
export const HIDDEN_SIDEBAR_ITEMS = new Set<HiddenSidebarItemKey>([
  'search',
  'assistant',
  'sessions-empty-state',
])

/**
 * 左侧栏的菜单项（按 path 匹配，定义见 ../stores/menu.ts 的 menuArr）。
 * 加进来即从侧栏移除，删掉即恢复；路由不受影响，直接访问地址仍可打开。
 *
 *   creatChat        新对话
 *   knowledge-bases  知识库
 *   artifacts        产物（仅当沙箱能力可用时出现）
 *   agents           智能体
 *   automations      自动化
 *   toolbox          工具箱
 *   organizations    共享空间（仅 admin/owner 可见）
 *   settings         系统设置
 *   logout           退出登录
 *
 * 当前隐藏：产物、智能体、工具箱（沿用既有默认），以及新对话、自动化。
 */
export const HIDDEN_SIDEBAR_MENU_PATHS = new Set<string>([
  'artifacts',
  'agents',
  'toolbox',
  'creatChat',
  'automations',
  'organizations',
])

/**
 * 共享空间设置弹窗里可隐藏的分区（定义见
 * ../views/organization/OrganizationSettingsModal.vue 的 navItems / navGroups）。
 * 加进来即从弹窗左侧菜单移除，删掉即恢复；分区内容仍保留在模板里，
 * 只是入口不渲染（弹窗每次打开都重置回 basic，不存在深链直入被藏分区）。
 *
 *   sharedAgents → 共享智能体
 */
export const HIDDEN_ORG_SETTINGS_SECTION_KEYS = ['sharedAgents'] as const

export type HiddenOrgSettingsSectionKey = (typeof HIDDEN_ORG_SETTINGS_SECTION_KEYS)[number]

export const HIDDEN_ORG_SETTINGS_SECTIONS = new Set<HiddenOrgSettingsSectionKey>([
  'sharedAgents',
])

/**
 * 解析引擎设置（../views/settings/ParserEngineSettings.vue）里要隐藏的引擎卡片。
 * 引擎名取自后端引擎注册表（internal/infrastructure/docparser/engines.go）。
 * 加进来即不渲染该卡片，删掉即恢复；后端接口与知识库解析规则不受影响。
 *
 *   weknoracloud → LoLR Knowledge Cloud（云端文档解析，需 APPID/APPSECRET）
 */
export const HIDDEN_PARSER_ENGINE_NAMES = new Set<string>(['weknoracloud'])

/**
 * 知识库配置分区里可隐藏的项（同时作用于知识库编辑器与上传确认弹窗）：
 *
 *   graph      → 知识图谱配置
 *   datasource → 数据源管理
 */
export const KB_CONFIG_SECTION_KEYS = ['graph', 'datasource'] as const

export type KBConfigSectionKey = (typeof KB_CONFIG_SECTION_KEYS)[number]

/** 当前隐藏：知识图谱配置、数据源管理。删掉对应 key 即可恢复。 */
export const HIDDEN_KB_CONFIG_SECTION_KEYS = new Set<KBConfigSectionKey>(['graph', 'datasource'])

/**
 * 空间「成员管理」页（../views/settings/TenantMembers.vue）可隐藏的操作按钮。
 * 加进来即从页头移除，删掉即恢复；纯展示开关，不改后端鉴权。
 *
 *   invite     → 邀请成员（邮箱邀请）
 *   share-link → 生成共享链接
 */
export const HIDDEN_TENANT_MEMBER_ACTION_KEYS = ['invite', 'share-link'] as const

export type HiddenTenantMemberActionKey = (typeof HIDDEN_TENANT_MEMBER_ACTION_KEYS)[number]

export const HIDDEN_TENANT_MEMBER_ACTIONS = new Set<HiddenTenantMemberActionKey>([
  'invite',
  'share-link',
])

/**
 * 新手引导（../components/NewUserGuide.vue 的 steps）里要跳过的步骤。
 * 加进来即从引导中移除，删掉即恢复；步骤总数与进度点同步减少。
 *
 *   assistant → 「认识 LoLR Knowledge 助手」
 *               （助手入口已随 HIDDEN_SIDEBAR_ITEMS 隐藏，引导里也不再介绍它）
 *   agents    → 「打造专属智能体」
 *               （左侧栏已随 HIDDEN_SIDEBAR_MENU_PATHS 隐藏「智能体」）
 *   chat      → 「发起智能对话」
 *               （左侧栏已随 HIDDEN_SIDEBAR_MENU_PATHS 隐藏「新对话」）
 *
 * 当前全局新手引导已随 HIDDEN_NEW_USER_GUIDE 整体关闭、组件不再挂载，
 * 这组步骤开关保留原值，便于将来恢复引导时继续沿用。
 */
export const HIDDEN_GUIDE_STEP_KEYS = ['assistant', 'agents', 'chat'] as const

export type HiddenGuideStepKey = (typeof HIDDEN_GUIDE_STEP_KEYS)[number]

/** 当前跳过：助手介绍、智能体、智能对话。删掉对应 key 即可恢复。 */
export const HIDDEN_GUIDE_STEPS = new Set<HiddenGuideStepKey>(['assistant', 'agents', 'chat'])

/**
 * 知识库信息卡（../components/KBInfoPopover.vue 的「访问」分区）里要隐藏的行。
 * 加进来即不渲染该行，删掉即恢复；只影响展示，不改后端权限。
 *
 *   source → 「来源：智能体可访问（通过共享智能体可见）」
 */
export const HIDDEN_KB_INFO_ROW_KEYS = ['source'] as const

export type HiddenKBInfoRowKey = (typeof HIDDEN_KB_INFO_ROW_KEYS)[number]

/** 当前隐藏：来源行。删掉 'source' 即可恢复。 */
export const HIDDEN_KB_INFO_ROWS = new Set<HiddenKBInfoRowKey>(['source'])

/**
 * 知识库「活动记录」标题行右侧的助手动作按钮
 * （../views/knowledge/settings/KnowledgeBaseActivitySettings.vue）。
 * true 即不渲染，改回 false 即恢复；只影响展示，助手面板与接口不受影响。
 */
export const HIDDEN_ACTIVITY_ASSISTANT_ACTION = true

/**
 * 文件详情抽屉（../components/doc-content.vue）标题栏右侧的助手动作按钮
 * （位于下载、处理链路按钮之后）。
 * true 即不渲染，改回 false 即恢复；只影响展示，助手面板与接口不受影响。
 */
export const HIDDEN_FILE_DETAIL_ASSISTANT_ACTION = true

/**
 * 知识库文件列表批量操作栏（../views/knowledge/KnowledgeBase.vue）里的
 * 「处理所选」助手动作按钮。
 * true 即不渲染，改回 false 即恢复；只影响展示，助手面板与接口不受影响。
 */
export const HIDDEN_BATCH_ASSISTANT_ACTION = true

/**
 * 知识库「存储引擎」设置里的「管理存储实例」跳转链接
 * （../views/knowledge/settings/KBStorageSettings.vue）。
 * true 即不渲染，改回 false 即恢复；纯展示开关，存储实例列表接口不受影响。
 */
export const HIDDEN_KB_STORAGE_MANAGE_INSTANCES = true

/**
 * 知识库「向量存储」分区（../views/knowledge/settings/KBVectorStoreSettings.vue）
 * 里的「前往向量存储设置」跳转链接。
 * true 即只隐藏该链接，向量存储菜单与配置内容照常显示；改回 false 即恢复。
 * 纯展示开关，全局向量存储设置页与接口不受影响。
 */
export const HIDDEN_KB_VECTOR_STORE_GO_SETTINGS = true

/**
 * 系统设置 → 用户列表标题区的「创建用户」按钮
 * （../views/system/UserManagement.vue）。
 * true 即不渲染按钮与弹窗，改回 false 即恢复；纯展示开关，创建用户接口不受影响。
 */
export const HIDDEN_SYSTEM_CREATE_USER = true

/**
 * 系统设置（../views/system/SystemSettings.vue）里隐藏的配置行。
 * key 取自 system_settings 注册表；加进来即从对应分区渲染中过滤，删掉即恢复。
 * 纯展示开关：后端仍保留这些设置项，环境变量与已有值照常生效。
 */
export const HIDDEN_SYSTEM_SETTING_KEYS = new Set<string>([
  'tenant.auto_create_api_key',
  'tenant.auto_accept_invitation',
  'sandbox.docker_enabled',
])

/**
 * 系统设置（../views/system/SystemSettings.vue）的「其他配置」页签。
 * true 即不渲染该页签，且 ?panel=other 深链不会进入；改回 false 即恢复。
 * 纯展示开关：未归入预定义分区的设置项仍会由后端返回。
 */
export const HIDDEN_SYSTEM_OTHER_SETTINGS_TAB = true

/**
 * 系统设置（../views/system/SystemSettings.vue）里隐藏的页签。
 * 可填 tenant（空间默认值）、runtime（运行与并发）、other（其他配置）；
 * 加进来即不渲染该页签，且 ?panel= 深链不会进入；删掉即恢复。
 * 纯展示开关：这些分区的配置项仍会由后端返回。
 */
export const HIDDEN_SYSTEM_SECTION_TABS = new Set<string>(['tenant', 'runtime'])

/**
 * 系统设置（../views/system/SystemSettings.vue）标题旁的「配置来源与优先级」
 * 提示图标及其浮层说明。
 * true 即不渲染图标与浮层文本，改回 false 即恢复；只影响展示，配置优先级行为不变。
 */
export const HIDDEN_SYSTEM_PRIORITY_HINT = true

/**
 * 整个左侧栏面板（../components/menu.vue）。
 * true 即不渲染侧栏，内容区占满整窗；改回 false 即恢复。
 * 纯展示开关，路由与后端权限不受影响。
 *
 * 侧栏内的空间切换器（TenantSelector）与会话历史列表随侧栏一并消失；
 * 「全部设置」入口已迁移到知识库列表页搜索框后。
 */
export const HIDDEN_SIDEBAR_PANEL = true

/**
 * 全局新手引导（../components/NewUserGuide.vue）。
 * true 即完全不挂载该组件：首次进入不再自动播放，
 * 用户头像下拉里的「重新打开引导」与命令面板的「新手引导」项也一并失效。
 * 纯展示开关。
 *
 * 注意：情境引导（ContextualGuide 等）由 isGlobalUserGuideDone() 门控，
 * 该函数在本开关为 true 时短路返回 true，情境引导仍会正常显示。
 */
export const HIDDEN_NEW_USER_GUIDE = true

/**
 * 资源列表页筛选栏里的「本空间」scope（../components/ResourceListToolbar.vue 的
 * mine 项，即 listSpaceSidebar.workspace）。
 * true 即不渲染该筛选项，只留 全部 / 收藏 / 最近；改回 false 即恢复。
 * 纯展示开关，不改后端接口。
 *
 * 该 scope 的内容（我创建的资源）在「全部」里已经包含
 * （见 KnowledgeBaseList 的 mergeAllScopeKnowledgeBases），
 * 因此隐藏它不会让任何资源从列表中消失。
 *
 * 注意：mine 曾是 contributor 及以上角色的默认 scope
 * （KnowledgeBaseList.vue / AgentList.vue 的 defaultScope），
 * 调用方需同步把默认值改为 'all'，否则会出现"没有任何高亮筛选项"的悬空状态。
 */
export const HIDDEN_RESOURCE_SCOPE_MINE = true

/**
 * 知识库列表页（../views/knowledge/KnowledgeBaseList.vue）头部的大标题：
 * 「知识库」文字 + 其前面的知识库图标（ResourceIcon type="knowledge"）。
 * true 即整个头部行不渲染，避免留下空占位；改回 false 即恢复。
 * 副标题已按交付要求删除，排序 / 新建知识库 / 全部设置已移到搜索框后。
 * 纯展示开关。
 *
 * 只影响列表页顶部这一处；空状态里同款图标的图标按钮不受影响。
 */
export const HIDDEN_KB_LIST_TITLE = true
