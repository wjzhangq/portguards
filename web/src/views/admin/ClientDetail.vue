<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api, errMsg } from '@/api'
import { fmtTime } from '@/format'
import type { ClientView } from '@/types'
import { approvalText, approvalType, syncText, syncType } from './labels'
import { changeApproval, type ApprovalAction } from './approval'
import { clientLabel } from './clientLabel'
import { clientSupportsUpgrade, upgradeBlockReason } from './upgrade'
import ClientName from './ClientName.vue'
import NicList from './NicList.vue'
import TagAssign from './TagAssign.vue'
import UpgradeDialog from './UpgradeDialog.vue'
import PortTable from './PortTable.vue'
import PolicyEditor from './PolicyEditor.vue'
import StatsChart from './StatsChart.vue'
import SamplesTable from './SamplesTable.vue'
import SshLogTable from './SshLogTable.vue'
import AccessLogTable from './AccessLogTable.vue'
import EgressLogTable from './EgressLogTable.vue'

const route = useRoute()
const router = useRouter()
const id = computed(() => String(route.params.id))
const client = ref<ClientView | null>(null)
const loading = ref(false)
const tab = ref('ports')
const remark = ref('')
const editingRemark = ref(false)
const upgradeOpen = ref(false)

const base = () => `/clients/${encodeURIComponent(id.value)}`

function load() {
  loading.value = true
  api
    .get<ClientView>(base())
    .then((c) => {
      client.value = c
      remark.value = c.remark
      if (c.approval !== 'approved' && !guestTabs.includes(tab.value)) tab.value = 'ssh'
    })
    .catch((e) => ElMessage.error(errMsg(e)))
    .finally(() => (loading.value = false))
}

function patch(body: Record<string, unknown>, okMsg: string) {
  return api
    .patch<ClientView>(base(), body)
    .then(() => {
      ElMessage.success(okMsg)
      load()
    })
    .catch((e) => ElMessage.error(errMsg(e)))
}

function saveRemark() {
  if (new TextEncoder().encode(remark.value).length > 128) {
    ElMessage.warning('别名不能超过 128 字节')
    return
  }
  patch({ remark: remark.value }, '别名已保存').then(() => (editingRemark.value = false))
}

const setSelfService = (v: string | number | boolean) =>
  patch({ self_service: !!v }, v ? '已开启自助申请' : '已关闭自助申请')
const clearAlert = () => patch({ clear_alert: true }, '告警已清除')

function remove() {
  const c = client.value
  if (!c) return
  ElMessageBox.confirm(`确定删除客户端 ${clientLabel(c)} 的记录吗？此操作不可恢复。`, '删除客户端', {
    type: 'warning',
    confirmButtonText: '删除',
    cancelButtonText: '取消',
  })
    .then(() =>
      api.del(base()).then(() => {
        ElMessage.success('已删除')
        router.push('/admin')
      }),
    )
    .catch((e: unknown) => {
      if (e !== 'cancel' && e !== 'close') ElMessage.error(errMsg(e))
    })
}

function act(action: ApprovalAction) {
  const c = client.value
  if (c) changeApproval(c, action).then((ok) => ok && load())
}

const detailTabs = ['ports', 'policy', 'stats', 'samples', 'ssh', 'access', 'egress']
const guestTabs = ['ssh', 'access', 'egress']

function applyTab(isApproved: boolean) {
  const q = route.query.tab
  const open = isApproved ? detailTabs : guestTabs
  if (typeof q === 'string' && open.includes(q)) tab.value = q
  else if (!isApproved) tab.value = 'ssh'
}

const approved = computed(() => client.value?.approval === 'approved')
const canUpgrade = computed(() => {
  const c = client.value
  return !!c && c.approval === 'approved' && clientSupportsUpgrade(c.arch, c.capabilities)
})
const sshAuditUnavailable = computed(() => {
  const caps = client.value?.capabilities as Record<string, unknown> | null | undefined
  if (!caps || caps.ssh_audit !== false) return ''
  return typeof caps.ssh_audit_unavailable === 'string' ? caps.ssh_audit_unavailable : '未说明原因'
})
const accessEventsOff = computed(() => {
  const caps = client.value?.capabilities as Record<string, unknown> | null | undefined
  return !!caps && caps.access_events === false
})
const egressEventsOff = computed(() => {
  const caps = client.value?.capabilities as Record<string, unknown> | null | undefined
  return !!caps && caps.egress_events === false
})

const protectedPorts = computed(() => (client.value?.protected_ports ?? []).join(', ') || '-')
const warnings = computed(() => client.value?.live?.warnings ?? [])
const openCount = ref<number | null>(null)
const openCountLabel = computed(() => (openCount.value == null ? '—' : String(openCount.value)))

function setOpenCount(count: number | null) {
  openCount.value = count
}

watch(
  () => [route.query.tab, client.value?.approval] as const,
  () => {
    if (client.value) applyTab(client.value.approval === 'approved')
  },
)

onMounted(load)
</script>

<template>
  <div v-loading="loading" class="pg-page">
    <el-card v-if="client" shadow="never">
      <div class="pg-toolbar">
        <h2>
          <el-button link @click="router.push('/admin')">←</el-button>
          <ClientName :hostname="client.hostname" :remark="client.remark" />
          <span class="pg-mono pg-muted" style="margin-left: 8px; font-size: 14px">{{ client.mac }} · {{ client.client_ip }}</span>
        </h2>
        <div style="display: flex; gap: 8px; align-items: center">
          <el-tag :type="approvalType[client.approval]">{{ approvalText[client.approval] }}</el-tag>
          <el-tag :type="client.online ? 'success' : 'info'" effect="plain">{{ client.online ? '在线' : '离线' }}</el-tag>
          <el-tooltip v-if="approved" :content="`revision ${client.revision} / applied ${client.applied_revision}`">
            <el-tag :type="syncType[client.sync_state]">{{ syncText[client.sync_state] }}</el-tag>
          </el-tooltip>
          <template v-if="client.approval === 'pending'">
            <el-button type="success" @click="act('approve')">批准</el-button>
            <el-button type="danger" plain @click="act('reject')">拒绝</el-button>
          </template>
          <template v-else-if="client.approval === 'approved'">
            <el-tooltip :disabled="canUpgrade" :content="upgradeBlockReason(client.arch, client.capabilities)">
              <span>
                <el-button type="primary" :disabled="!canUpgrade" @click="upgradeOpen = true">升级</el-button>
              </span>
            </el-tooltip>
            <el-button type="warning" plain @click="act('revoke')">撤销批准</el-button>
            <el-button type="danger" plain @click="act('reject')">拒绝</el-button>
          </template>
          <el-button v-else type="success" plain @click="act('approve')">重新批准</el-button>
          <el-button :loading="loading" @click="load">刷新</el-button>
          <el-tooltip :disabled="!client.online" content="只能删除离线客户端">
            <el-button type="danger" plain :disabled="client.online" @click="remove">删除</el-button>
          </el-tooltip>
        </div>
      </div>
      <el-alert v-if="client.alert" type="error" :closable="false" show-icon style="margin-bottom: 12px">
        <template #title>
          {{ client.alert }}
          <el-button link type="primary" @click="clearAlert">清除告警</el-button>
        </template>
      </el-alert>
      <el-alert v-if="client.sync_error" type="warning" :closable="false" :title="`同步失败：${client.sync_error}`" style="margin-bottom: 12px" />
      <el-alert v-for="w in warnings" :key="w" type="warning" :closable="false" :title="w" style="margin-bottom: 8px" />
      <el-alert
        v-if="client.suspected_duplicates?.length"
        type="warning"
        :closable="false"
        :title="`疑似同一台机器（相同 machine_id）：${client.suspected_duplicates.join(', ')}`"
        style="margin-bottom: 12px"
      />
      <el-descriptions :column="3" border size="small">
        <el-descriptions-item label="客户端 ID"><span class="pg-mono">{{ client.client_id }}</span></el-descriptions-item>
        <el-descriptions-item label="MAC"><span class="pg-mono">{{ client.mac || '-' }}</span></el-descriptions-item>
        <el-descriptions-item label="IP"><span class="pg-mono">{{ client.client_ip || '-' }}</span></el-descriptions-item>
        <el-descriptions-item label="machine_id"><span class="pg-mono">{{ client.machine_id }}</span></el-descriptions-item>
        <el-descriptions-item label="审批人">{{ client.approved_by || '-' }}</el-descriptions-item>
        <el-descriptions-item label="审批时间">{{ fmtTime(client.approved_at) }}</el-descriptions-item>
        <el-descriptions-item label="版本">{{ client.agent_version || '-' }}</el-descriptions-item>
        <el-descriptions-item label="架构">{{ client.arch || '-' }}</el-descriptions-item>
        <el-descriptions-item label="内核">{{ client.kernel || '-' }}</el-descriptions-item>
        <el-descriptions-item label="连接地址">{{ client.remote_addr || '-' }}</el-descriptions-item>
        <el-descriptions-item label="受保护端口">{{ protectedPorts }}</el-descriptions-item>
        <el-descriptions-item v-if="approved" label="开放端口">{{ openCountLabel }}</el-descriptions-item>
        <el-descriptions-item label="首次连接">{{ fmtTime(client.created_at) }}</el-descriptions-item>
        <el-descriptions-item label="最后在线">
          {{ fmtTime(client.last_seen_at) }}
          <span v-if="!client.online && client.offline_reason" class="pg-muted">（{{ client.offline_reason }}）</span>
        </el-descriptions-item>
        <el-descriptions-item label="自助申请">
          <el-switch :model-value="client.self_service" @change="setSelfService" />
        </el-descriptions-item>
        <el-descriptions-item label="网卡" :span="3">
          <NicList :interfaces="client.interfaces" detailed />
        </el-descriptions-item>
        <el-descriptions-item label="检测到的网关" :span="3">
          <span v-if="client.gateway_macs?.length" class="pg-mono">{{ client.gateway_macs.join(', ') }}</span>
          <span v-else class="pg-muted">未检测到</span>
        </el-descriptions-item>
        <el-descriptions-item label="Docker 网段" :span="3">
          <span v-if="client.docker_nets?.length" class="pg-mono">{{ client.docker_nets.join(', ') }}</span>
          <span v-else class="pg-muted">未检测到</span>
        </el-descriptions-item>
        <el-descriptions-item label="标签" :span="3">
          <TagAssign :client-id="client.client_id" :tags="client.tags" @saved="load" />
        </el-descriptions-item>
        <el-descriptions-item label="别名" :span="2">
          <template v-if="editingRemark">
            <el-input v-model="remark" size="small" style="width: 260px" @keyup.enter="saveRemark" />
            <el-button link type="primary" @click="saveRemark">保存</el-button>
            <el-button link @click="editingRemark = false; remark = client.remark">取消</el-button>
          </template>
          <template v-else>
            {{ client.remark || '-' }}
            <el-button link type="primary" @click="editingRemark = true">编辑</el-button>
          </template>
        </el-descriptions-item>
      </el-descriptions>
      <el-tabs v-model="tab" style="margin-top: 16px">
        <el-tab-pane v-if="approved" label="端口" name="ports" lazy>
          <PortTable :client-id="client.client_id" @changed="load" @loaded="setOpenCount" />
        </el-tab-pane>
        <el-tab-pane v-if="approved" label="策略" name="policy" lazy>
          <PolicyEditor :client-id="client.client_id" :policy="client.policy" @saved="load" />
        </el-tab-pane>
        <el-tab-pane v-if="approved" label="统计" name="stats" lazy>
          <StatsChart :client-id="client.client_id" />
        </el-tab-pane>
        <el-tab-pane v-if="approved" label="采样" name="samples" lazy>
          <SamplesTable :client-id="client.client_id" :online="client.online" />
        </el-tab-pane>
        <el-tab-pane label="SSH 登录" name="ssh" lazy>
          <SshLogTable
            :client-id="client.client_id"
            :approved="approved"
            :audit-unavailable="sshAuditUnavailable"
          />
        </el-tab-pane>
        <el-tab-pane label="访问事件" name="access" lazy>
          <AccessLogTable :client-id="client.client_id" :approved="approved" :disabled="accessEventsOff" />
        </el-tab-pane>
        <el-tab-pane label="对外告警" name="egress" lazy>
          <EgressLogTable :client-id="client.client_id" :approved="approved" :disabled="egressEventsOff" />
        </el-tab-pane>
      </el-tabs>
    </el-card>
    <UpgradeDialog v-model="upgradeOpen" :client="client" @upgraded="load" />
  </div>
</template>
