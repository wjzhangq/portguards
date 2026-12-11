<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { api, errMsg } from '@/api'
import { fmtTime } from '@/format'
import type { Approval, ClientView } from '@/types'
import { approvalText, syncText, syncType } from './labels'
import { changeApproval, type ApprovalAction } from './approval'
import { clientSupportsUpgrade, upgradeBlockReason } from './upgrade'
import { nicSearchText } from './nics'
import ClientName from './ClientName.vue'
import NicList from './NicList.vue'
import UpgradeDialog from './UpgradeDialog.vue'

const router = useRouter()
const clients = ref<ClientView[]>([])
const loading = ref(false)
const keyword = ref('')
const tab = ref<Approval>('approved')
const upgradeOpen = ref(false)
const upgradeClient = ref<ClientView | null>(null)
const tabs: Approval[] = ['pending', 'approved', 'rejected']
let tabChosen = false

const counts = computed(() => {
  const n: Record<Approval, number> = { pending: 0, approved: 0, rejected: 0 }
  for (const c of clients.value) n[c.approval]++
  return n
})

const filtered = computed(() => {
  const k = keyword.value.trim().toLowerCase()
  return clients.value.filter(
    (c) =>
      c.approval === tab.value &&
      (!k ||
        [c.client_id, c.mac, c.client_ip, c.hostname, c.remark, c.machine_id, nicSearchText(c.interfaces)].some(
          (v) => (v ?? '').toLowerCase().includes(k),
        )),
  )
})

function load() {
  loading.value = true
  api
    .get<ClientView[] | null>('/clients')
    .then((r) => {
      clients.value = r ?? []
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
          <el-input v-model="keyword" placeholder="搜索 MAC / IP / 主机名 / 别名 / 网卡" clearable style="width: 280px" />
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
      <el-table v-loading="loading" :data="filtered" row-key="client_id" style="width: 100%" @row-dblclick="open">
        <el-table-column label="客户端" min-width="260">
          <template #default="{ row }: { row: ClientView }">
            <ClientName stacked :hostname="row.hostname" :remark="row.remark" />
            <div class="pg-mono pg-muted" style="font-size: 12px">{{ row.mac || '-' }} · {{ row.client_ip }}</div>
            <NicList :interfaces="row.interfaces" />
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
  </div>
</template>

<style scoped>
.pg-tab-badge :deep(.el-badge__content) {
  top: 8px;
}
</style>
