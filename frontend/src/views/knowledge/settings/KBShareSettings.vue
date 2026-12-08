<template>
  <div class="share-to-space-panel">
    <div class="share-panel-header">
      <div class="share-panel-header-row">
        <div class="share-panel-titlewrap">
          <h2 class="share-panel-title">{{ $t('knowledgeEditor.share.user.title') }}</h2>
          <t-popup placement="bottom-start" trigger="hover" overlay-class-name="wk-popover share-hint-popup-overlay"
            :overlay-inner-style="shareHintPopupInnerStyle">
            <button type="button" class="share-hint-trigger-btn" :aria-label="$t('knowledgeEditor.share.user.hintTitle')"
              :title="$t('knowledgeEditor.share.user.hintTitle')">
              <t-icon name="info-circle" size="16px" />
            </button>
            <template #content>
              <div class="share-hint-popover">
                <p class="share-hint-title">{{ $t('knowledgeEditor.share.user.hintTitle') }}</p>
                <p class="share-hint-desc">{{ $t('knowledgeEditor.share.user.tip1') }}</p>
                <p class="share-hint-desc">{{ $t('knowledgeEditor.share.user.tip2') }}</p>
              </div>
            </template>
          </t-popup>
        </div>
      </div>
      <p class="share-panel-desc">{{ $t('knowledgeEditor.share.user.description') }}</p>
      <p class="share-panel-desc">
        {{ $t(kbGrantPolicy === 'public'
          ? 'knowledgeEditor.share.user.policyPublicTip'
          : 'knowledgeEditor.share.user.policyStrictTip') }}
      </p>
    </div>

    <div class="share-panel-list-wrap">
      <div class="share-panel-list-header">
        <div class="share-panel-titlewrap">
          <span class="share-panel-list-title">{{ $t('knowledgeEditor.share.user.sharedTo') }}</span>
          <span class="share-panel-count-badge">{{ filteredGrants.length }}</span>
        </div>
        <div class="share-panel-actions">
          <div class="share-panel-search">
            <t-input v-model="searchQuery" size="small" :placeholder="$t('knowledgeEditor.share.user.searchPlaceholder')"
              clearable>
              <template #prefix-icon>
                <t-icon name="search" />
              </template>
            </t-input>
          </div>
          <t-popup v-if="canShare" v-model="addPopupVisible" trigger="click" placement="bottom-end" destroy-on-close
            overlay-class-name="share-add-popup-overlay">
            <t-button theme="primary" variant="outline" shape="square" size="small" class="share-panel-add-btn"
              :title="$t('knowledgeEditor.share.user.addShare')" :aria-label="$t('knowledgeEditor.share.user.addShare')">
              <template #icon><t-icon name="add" /></template>
            </t-button>
            <template #content>
              <div class="share-add-popup-inner" @click.stop>
                <div class="member-invite-popup-title">{{ $t('knowledgeEditor.share.user.addShare') }}</div>
                <div class="org-upgrade-fields">
                  <div class="org-upgrade-field">
                    <label class="org-upgrade-field-label">{{ $t('knowledgeEditor.share.user.selectUser') }}</label>
                    <t-select v-model="selectedUserId" size="medium" filterable :loading="loadingMembers"
                      :placeholder="$t('knowledgeEditor.share.user.selectUser')">
                      <t-option v-for="member in availableMembers" :key="member.user_id" :value="member.user_id"
                        :label="memberLabel(member)" />
                    </t-select>
                  </div>
                  <div class="org-upgrade-field org-upgrade-field--last">
                    <label class="org-upgrade-field-label">{{ $t('organization.share.permission') }}</label>
                    <t-select v-model="selectedPermission" size="medium">
                      <t-option value="viewer" :label="$t('knowledgeEditor.share.user.permissionReadonly')" />
                      <t-option value="editor" :label="$t('knowledgeEditor.share.user.permissionEditable')" />
                      <t-option value="owner" :label="$t('knowledgeEditor.share.user.permissionOwner')" />
                    </t-select>
                  </div>
                </div>
                <div class="invite-popup-footer">
                  <t-button variant="outline" :disabled="submitting" @click="addPopupVisible = false">
                    {{ $t('common.cancel') }}
                  </t-button>
                  <t-button theme="primary" :loading="submitting" :disabled="!selectedUserId" @click="handleGrant">
                    {{ $t('knowledgeEditor.share.user.addShare') }}
                  </t-button>
                </div>
              </div>
            </template>
          </t-popup>
        </div>
      </div>

      <div v-if="loadingGrants && grants.length === 0" class="share-panel-loading">
        <t-loading size="small" />
        <span>{{ $t('organization.share.loading') }}</span>
      </div>
      <div v-else-if="filteredGrants.length === 0" class="share-panel-empty">
        <t-empty :description="searchQuery.trim()
          ? $t('organization.share.emptySearch', { q: searchQuery })
          : $t('knowledgeEditor.share.user.noGrants')" />
      </div>
      <div v-else class="share-panel-table-shell">
        <t-table row-key="id" :data="filteredGrants" :columns="grantColumns" size="medium" hover stripe
          :loading="loadingGrants">
          <template #member="{ row }">
            <div class="share-space-cell">
              <span class="share-space-name">
                <span class="share-space-name-text">{{ memberLabel(row) }}</span>
              </span>
              <span v-if="row.granted_by_username" class="share-space-meta">
                {{ $t('knowledgeEditor.share.user.grantedBy') }} {{ row.granted_by_username }}
              </span>
            </div>
          </template>
          <template #permission="{ row }">
            <div class="share-permission-cell">
              <t-select v-if="canShare" :value="row.role" size="small" class="share-permission-select"
                @change="(val: string) => handleUpdatePermission(row, val as KBUserRole)">
                <t-option value="viewer" :label="$t('knowledgeEditor.share.user.permissionReadonly')" />
                <t-option value="editor" :label="$t('knowledgeEditor.share.user.permissionEditable')" />
                <t-option value="owner" :label="$t('knowledgeEditor.share.user.permissionOwner')" />
              </t-select>
              <t-tag v-else size="small" :theme="row.role === 'owner' ? 'warning' : 'default'" variant="light">
                {{ permissionLabel(row.role) }}
              </t-tag>
            </div>
          </template>
          <template #created_at="{ row }">{{ formatShareDate(row.created_at) }}</template>
          <template #actions="{ row }">
            <div v-if="canShare" class="share-table-actions">
              <t-popconfirm :content="$t('knowledgeEditor.share.user.revokeConfirm', { name: memberLabel(row) })"
                :confirm-btn="{ content: $t('common.confirm'), theme: 'danger' }"
                :cancel-btn="{ content: $t('common.cancel') }" placement="left" @confirm="handleRevoke(row)">
                <t-tooltip :content="$t('organization.share.unshareAction')" placement="top">
                  <t-button theme="danger" shape="square" variant="text" size="small" @click.stop>
                    <template #icon><t-icon name="delete" /></template>
                  </t-button>
                </t-tooltip>
              </t-popconfirm>
            </div>
          </template>
        </t-table>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { MessagePlugin } from 'tdesign-vue-next'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { getAuthConfig } from '@/api/auth'
import {
  createKBUserGrant,
  deleteKBUserGrant,
  listKBUserGrants,
  updateKBUserGrant,
  type KBUserGrant,
  type KBUserRole,
} from '@/api/knowledge-base/userGrants'
import { fetchAllTenantMembers, type TenantMember } from '@/api/tenant/members'

const { t } = useI18n()
const authStore = useAuthStore()

interface Props {
  kbId: string
  canShare?: boolean
}

const props = withDefaults(defineProps<Props>(), {
  canShare: false,
})

const shareHintPopupInnerStyle = {
  boxSizing: 'border-box' as const,
  padding: '0',
  width: 'min(400px, calc(100vw - 24px))',
  maxWidth: 'min(400px, calc(100vw - 24px))',
  maxHeight: 'min(280px, 65vh)',
  overflow: 'hidden',
}

const loadingMembers = ref(false)
const loadingGrants = ref(false)
const submitting = ref(false)
const addPopupVisible = ref(false)
const searchQuery = ref('')
const selectedUserId = ref('')
const selectedPermission = ref<KBUserRole>('viewer')
const grants = ref<KBUserGrant[]>([])
const members = ref<TenantMember[]>([])
const kbGrantPolicy = ref<'strict' | 'public'>('public')

// Under the public policy an explicit grant is what narrows visibility, so the
// current user stays selectable: granting self as owner makes the KB private.
const availableMembers = computed(() => {
  const granted = new Set(grants.value.map(item => item.user_id))
  return members.value.filter(member => member.status === 'active' && !granted.has(member.user_id))
})

const filteredGrants = computed(() => {
  const query = searchQuery.value.trim().toLowerCase()
  if (!query) return grants.value
  return grants.value.filter(grant => memberLabel(grant).toLowerCase().includes(query))
})

const grantColumns = computed(() => {
  const cols = [
    { colKey: 'member', title: t('knowledgeEditor.share.user.columns.member'), ellipsis: true, minWidth: 180 },
    { colKey: 'permission', title: t('organization.share.columns.permission'), width: 132 },
    { colKey: 'created_at', title: t('organization.share.columns.sharedAt'), width: 154 },
  ]
  if (props.canShare) {
    cols.push({ colKey: 'actions', title: t('organization.share.columns.operations'), width: 72, align: 'left' } as typeof cols[number])
  }
  return cols
})

function memberLabel(member: Pick<KBUserGrant, 'username' | 'email' | 'user_id'> | TenantMember) {
  return member.username || member.email || member.user_id
}

function permissionLabel(role: KBUserRole) {
  if (role === 'owner') return t('knowledgeEditor.share.user.permissionOwner')
  if (role === 'editor') return t('knowledgeEditor.share.user.permissionEditable')
  return t('knowledgeEditor.share.user.permissionReadonly')
}

function formatShareDate(dateStr?: string) {
  if (!dateStr) return '—'
  const date = new Date(dateStr)
  if (Number.isNaN(date.getTime())) return dateStr
  return date.toLocaleDateString(undefined, { year: 'numeric', month: '2-digit', day: '2-digit' })
}

async function loadMembers() {
  const tenantId = Number(authStore.currentTenantId || 0)
  if (!tenantId) return
  loadingMembers.value = true
  try {
    members.value = (await fetchAllTenantMembers(tenantId)).filter(member => member.status === 'active')
  } finally {
    loadingMembers.value = false
  }
}

async function loadPolicy() {
  const config = await getAuthConfig()
  kbGrantPolicy.value = config.kb_grant_policy === 'strict' ? 'strict' : 'public'
}

async function loadGrants() {
  if (!props.kbId) return
  loadingGrants.value = true
  try {
    const result = await listKBUserGrants(props.kbId)
    grants.value = result.success && Array.isArray(result.data) ? result.data : []
  } finally {
    loadingGrants.value = false
  }
}

async function handleGrant() {
  if (!selectedUserId.value) return
  submitting.value = true
  try {
    const result = await createKBUserGrant(props.kbId, {
      user_id: selectedUserId.value,
      role: selectedPermission.value,
    })
    if (result.success) {
      MessagePlugin.success(t('knowledgeEditor.share.user.shareSuccess'))
      selectedUserId.value = ''
      selectedPermission.value = 'viewer'
      addPopupVisible.value = false
      await Promise.all([loadGrants(), loadMembers()])
    } else {
      MessagePlugin.error(result.message || t('knowledgeEditor.share.user.shareFailed'))
    }
  } finally {
    submitting.value = false
  }
}

async function handleUpdatePermission(grant: KBUserGrant, role: KBUserRole) {
  if (grant.role === role) return
  const result = await updateKBUserGrant(props.kbId, grant.id, { role })
  if (result.success) {
    MessagePlugin.success(t('organization.roleUpdated'))
    await loadGrants()
  } else {
    MessagePlugin.error(result.message || t('organization.roleUpdateFailed'))
  }
}

async function handleRevoke(grant: KBUserGrant) {
  const result = await deleteKBUserGrant(props.kbId, grant.id)
  if (result.success) {
    MessagePlugin.success(t('knowledgeEditor.share.user.revokeSuccess'))
    await Promise.all([loadGrants(), loadMembers()])
  } else {
    MessagePlugin.error(result.message || t('knowledgeEditor.share.user.revokeFailed'))
  }
}

watch(() => props.kbId, async (newKbId) => {
  if (newKbId) {
    await Promise.all([loadMembers(), loadGrants(), loadPolicy()])
  }
}, { immediate: true })
</script>

<style scoped lang="less">
@import '@/components/share-to-space-panel.less';
</style>

<style lang="less">
@import '@/components/share-to-space-panel.overlay.less';
</style>
