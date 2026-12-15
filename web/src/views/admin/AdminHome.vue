<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { api, errMsg } from '@/api'
import { fmtTime } from '@/format'
import type { Approval, ClientView, TagGroup } from '@/types'
import { approvalText, syncText, syncType } from './labels'
import { changeApproval, type ApprovalAction } from './approval'
import { clientSupportsUpgrade, upgradeBlockReason } from './upgrade'
import { nicSearchText } from './nics'
import { matchesTags, tagSearchText, unsetCount, valueCount, type TagPick } from './tagFilter'
import ClientName from './ClientName.vue'
import NicList from './NicList.vue'
import UpgradeDialog from './UpgradeDialog.vue'
import TagManager from './TagManager.vue'

const router = useRouter()
const clients = ref<ClientView[]>([])
const groups = ref<TagGroup[]>([])
const loading = ref(false)
const keyword = ref('')
const tab = ref<Approval>('approved')
const tagFilter = ref<Record<number, TagPick>>({})
const tagMgr = ref(false)
const upgradeOpen = ref(false)
const upgradeClient = ref<ClientView | null>(null)
const tabs: Approval[] = ['pending', 'approved', 'rejected']
let tabChosen = false

const counts = computed(() => {
  const n: Record<Approval, number> = { pending: 0, approved: 0, rejected: 0 }
  for (const c of clients.value) n[c.approval]++
  return n
})

const tabRows = computed(() => clients.value.filter((c) => c.approval === tab.value))

const filtered = computed(() => {
  const k = keyword.value.trim().toLowerCase()
  return tabRows.value.filter((c) => matchesTags(c, tagFilter.value) && (!k || searchHit(c, k)))
})

function searchHit(c: ClientView, k: string): boolean {
  const fields = [c.client_id, c.mac, c.client_ip, c.hostname, c.remark, c.machine_id, nicSearchText(c.interfaces), tagSearchText(c)]
  return fields.some((v) => (v ?? '').toLowerCase().includes(k))
}

function clearGroup(id: number) {
  const next = { ...tagFilter.value }
  delete next[id]
  tagFilter.value = next
}

function pickTag(id: number, value: TagPick, on: boolean) {
  if (!on) {
    clearGroup(id)
    return
  }
  tagFilter.value = { ...tagFilter.value, [id]: value }
}

function load() {
  loading.value = true
  Promise.all([api.get<ClientView[] | null>('/clients'), api.get<TagGroup[] | null>('/tag-groups')])
    .then(([list, gs]) => {
      clients.value = list ?? []
      groups.value = gs ?? []
      // open on the pending tab the first time there is something to review
      if (!tabChosen && counts.value.pending > 0) tab.value = 'pending'
      tabChosen = true
    })
    .catch((e) => ElMessage.error(errMsg(e)))
    .finally(() => (loading.value = false))
}

function act(c: ClientView, action: ApprovalAction) {
  changeApproval(c, action).then((ok) => ok && load())
}

function open(c: ClientView) {
  router.push('/admin/clients/' + encodeURIComponent(c.client_id))
}

function openUpgrade(c: ClientView) {
  upgradeClient.value = c
  upgradeOpen.value = true
}

function dupNames(c: ClientView): string {
  return (c.suspected_duplicates ?? [])
    .map((id) => clients.value.find((x) => x.client_id === id)?.client_ip ?? id)
    .join(', ')
}

onMounted(load)
</script>

<template>
  <div class="pg-page">
    <el-card shadow="never">
      <div class="pg-toolbar">
        <h2>客户端列表</h2>
        <div style="display: flex; gap: 8px">
          <el-input v-model="keyword" placeholder="搜索 MAC / IP / 主机名 / 别名 / 网卡 / 标签" clearable style="width: 320px" />
          <el-button @click="tagMgr = true">标签</el-button>
          <el-button :loading="loading" @click="load">刷新</el-button>
        </div>
      </div>
      <el-tabs v-model="tab">
        <el-tab-pane v-for="a in tabs" :key="a" :name="a">
          <template #label>
            <el-badge v-if="a === 'pending' && counts.pending > 0" :value="counts.pending" type="warning" class="pg-tab-badge">
              {{ approvalText[a] }}
            </el-badge>
            <span v-else>{{ approvalText[a] }}（{{ counts[a] }}）</span>
          </template>
        </el-tab-pane>
      </el-tabs>
      <div v-if="groups.length" class="pg-tag-filters">
        <div v-for="g in groups" :key="g.id" class="pg-tag-row">
          <span class="pg-tag-label">{{ g.name }}</span>
          <el-check-tag :checked="tagFilter[g.id] == null" @change="clearGroup(g.id)">全部 {{ tabRows.length }}</el-check-tag>
          <el-check-tag
            v-for="v in g.values ?? []"
            :key="v.id"
            :checked="tagFilter[g.id] === v.id"
            @change="(on: boolean) => pickTag(g.id, v.id, on)"
          >
            {{ v.name }} {{ valueCount(tabRows, g.id, v.id) }}
          </el-check-tag>
          <el-check-tag :checked="tagFilter[g.id] === 'none'" @change="(on: boolean) => pickTag(g.id, 'none', on)">
            未设置 {{ unsetCount(tabRows, g.id) }}
          </el-check-tag>
        </div>
      </div>
      <el-table v-loading="loading" :data="filtered" row-key="client_id" style="width: 100%" @row-dblclick="open">
        <el-table-column label="客户端" min-width="260">
          <template #default="{ row }: { row: ClientView }">
            <ClientName stacked :hostname="row.hostname" :remark="row.remark" />
            <div class="pg-mono pg-muted" style="font-size: 12px">{{ row.mac || '-' }} · {{ row.client_ip }}</div>
            <NicList :interfaces="row.interfaces" />
          </template>
        </el-table-column>
        <el-table-column label="标签" min-width="180">
          <template #default="{ row }: { row: ClientView }">
            <el-tag v-for="t in row.tags ?? []" :key="t.value_id" size="small" class="pg-client-tag">
              {{ t.group }}:{{ t.value }}
            </el-tag>
            <span v-if="!row.tags?.length" class="pg-muted">-</span>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="200">
          <template #default="{ row }: { row: ClientView }">
            <el-tag size="small" :type="row.online ? 'success' : 'info'" effect="plain">
              {{ row.online ? '在线' : '离线' }}
            </el-tag>
            <el-tag v-if="row.approval === 'approved'" size="small" :type="syncType[row.sync_state]" style="margin-left: 4px">
              {{ syncText[row.sync_state] }}
            </el-tag>
            <el-tag v-if="row.alert" size="small" type="danger" style="margin-left: 4px">告警</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="机器" min-width="220">
          <template #default="{ row }: { row: ClientView }">
            <div class="pg-mono pg-muted" style="font-size: 12px">{{ row.machine_id }}</div>
            <el-tooltip v-if="row.suspected_duplicates?.length" :content="'同 machine_id：' + dupNames(row)">
              <el-tag size="small" type="warning" effect="plain">疑似同一台机器</el-tag>
            </el-tooltip>
          </template>
        </el-table-column>
        <el-table-column label="首次连接" width="170">
          <template #default="{ row }: { row: ClientView }">{{ fmtTime(row.created_at) }}</template>
        </el-table-column>
        <el-table-column label="版本" width="120">
          <template #default="{ row }: { row: ClientView }">
            <div>{{ row.agent_version || '-' }}</div>
            <div class="pg-mono pg-muted" style="font-size: 12px">{{ row.arch || '-' }}</div>
          </template>
        </el-table-column>
        <el-table-column label="最后在线" width="170">
          <template #default="{ row }: { row: ClientView }">{{ fmtTime(row.last_seen_at) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="210" fixed="right">
          <template #default="{ row }: { row: ClientView }">
            <el-button link type="primary" @click="open(row)">详情</el-button>
            <el-tooltip
              v-if="row.approval === 'approved'"
              :disabled="clientSupportsUpgrade(row.arch, row.capabilities)"
              :content="upgradeBlockReason(row.arch, row.capabilities)"
            >
              <span>
                <el-button
                  link
                  type="primary"
                  :disabled="!clientSupportsUpgrade(row.arch, row.capabilities)"
                  @click="openUpgrade(row)"
                >
                  升级
                </el-button>
              </span>
            </el-tooltip>
            <template v-if="row.approval === 'pending'">
              <el-button link type="success" @click="act(row, 'approve')">批准</el-button>
              <el-button link type="danger" @click="act(row, 'reject')">拒绝</el-button>
            </template>
            <el-button v-else-if="row.approval === 'rejected'" link type="success" @click="act(row, 'approve')">
              重新批准
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>
    <UpgradeDialog v-model="upgradeOpen" :client="upgradeClient" />
    <TagManager v-model="tagMgr" @changed="load" />
  </div>
</template>

<style scoped>
.pg-tab-badge :deep(.el-badge__content) {
  top: 8px;
}
.pg-tag-filters {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-bottom: 12px;
}
.pg-tag-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}
.pg-tag-label {
  min-width: 4em;
  color: var(--el-text-color-secondary);
}
.pg-client-tag {
  margin: 0 4px 4px 0;
}
</style>
