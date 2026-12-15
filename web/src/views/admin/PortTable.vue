<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { api, errMsg } from '@/api'
import { fmtTime } from '@/format'
import type { Mode, PortExec, PortRow, PortsResult } from '@/types'
import { runCmd, type CmdArgs } from './command'
import { execText, execType, modes, modeText } from './labels'
import PortControls from './PortControls.vue'
import PortRules from './PortRules.vue'
import ProcList from './ProcList.vue'
import { procSummary } from './procs'

const props = defineProps<{ clientId: string }>()
const emit = defineEmits<{ changed: []; loaded: [count: number | null] }>()

const rows = ref<PortRow[]>([])
const execution = ref<PortExec[]>([])
const publicExec = ref<PortExec | null>(null)
const source = ref<'live' | 'server'>('server')
const openCount = ref<number | null>(null)
const procsTruncated = ref(false)
const loading = ref(false)
const busyPort = ref<number | null>(null)
const addForm = reactive<{ port: number | undefined; mode: Mode }>({ port: undefined, mode: 'monitor' })
const accessFilter = ref<'all' | 'allow' | 'deny'>('all')

const openLabel = computed(() => (openCount.value == null ? '—' : String(openCount.value)))
const shown = computed(() => {
  const sorted = rows.value.slice().sort(byAccess)
  if (accessFilter.value === 'all') return sorted
  return sorted.filter((row) => accessMark(row) === accessFilter.value)
})
const emptyText = computed(() => (rows.value.length > 0 && shown.value.length === 0 ? '没有符合的端口' : '暂无端口'))

function load() {
  loading.value = true
  api
    .get<PortsResult>(`/clients/${encodeURIComponent(props.clientId)}/ports`)
    .then((r) => {
      rows.value = r.ports ?? []
      execution.value = r.execution ?? []
      publicExec.value = r.public_execution ?? null
      source.value = r.source
      openCount.value = r.open_count
      procsTruncated.value = !!r.procs_truncated
      emit('loaded', r.open_count)
    })
    .catch((e) => ElMessage.error(errMsg(e)))
    .finally(() => (loading.value = false))
}

function accessMs(r: PortRow): number {
  const n = r.last_access ? Date.parse(r.last_access) : 0
  return Number.isNaN(n) ? 0 : n
}

function byAccess(a: PortRow, b: PortRow): number {
  const rank = (r: PortRow) => (r.open === true ? 0 : 1)
  return accessMs(b) - accessMs(a) || rank(a) - rank(b) || a.port - b.port
}

function accessMark(row: PortRow): 'allow' | 'deny' | '' {
  if (row.mode === 'deny') return 'deny'
  if (row.mode === 'allow' || row.mode === 'monitor') return 'allow'
  return ''
}

function send(port: number, cmd: string, args: CmdArgs) {
  busyPort.value = port
  runCmd(props.clientId, cmd, { port, ...args }).then((ok) => {
    busyPort.value = null
    if (ok) emit('changed')
    load()
  })
}

function addPort() {
  const p = addForm.port
  if (!p || p < 1 || p > 65535) {
    ElMessage.warning('端口必须在 1-65535')
    return
  }
  send(p, 'set_mode', { mode: addForm.mode })
  addForm.port = undefined
}

function reload() {
  emit('changed')
  load()
}

function execSummary(): string {
  const parts: string[] = []
  const n = (s: PortExec['status']) => execution.value.filter((e) => e.status === s).length
  if (n('applied')) parts.push(`${n('applied')} 已生效`)
  if (n('pending')) parts.push(`${n('pending')} 待执行`)
  if (n('diverged')) parts.push(`${n('diverged')} 不一致`)
  if (n('unknown')) parts.push(`${n('unknown')} 未确认`)
  if (publicExec.value && publicExec.value.status !== 'applied') {
    parts.push(`公共名单${execText[publicExec.value.status]}`)
  }
  return parts.join('，')
}

function procText(row: PortRow): string {
  return procSummary(row.procs) || '—'
}

function proto(r: PortRow): string {
  const p = [r.tcp ? 'TCP' : '', r.udp ? 'UDP' : ''].filter(Boolean)
  return p.length ? p.join('/') : '-'
}

function rowClass({ row }: { row: PortRow }): string {
  return row.open === false ? 'pg-port-closed' : ''
}

defineExpose({ load })
onMounted(load)
</script>

<template>
  <div>
    <div class="pg-port-bar">
      <span class="pg-muted">
        <strong class="pg-open-count">开放端口 {{ openLabel }}</strong>
        数据来源：{{ source === 'live' ? '客户端实时上报' : '服务端策略（客户端离线）' }}
        <span v-if="execSummary()"> · {{ execSummary() }}</span>
        <el-tag v-if="procsTruncated" size="small" type="warning" style="margin-left: 8px">进程列表已截断</el-tag>
      </span>
      <el-radio-group v-model="accessFilter">
        <el-radio-button value="all">全部</el-radio-button>
        <el-radio-button value="allow">allow</el-radio-button>
        <el-radio-button value="deny">deny</el-radio-button>
      </el-radio-group>
      <div style="display: flex; gap: 8px">
        <el-input-number v-model="addForm.port" :min="1" :max="65535" placeholder="端口" controls-position="right" />
        <el-select v-model="addForm.mode" style="width: 200px">
          <el-option v-for="m in modes" :key="m" :label="modeText[m]" :value="m" />
        </el-select>
        <el-button type="primary" :disabled="busyPort !== null" @click="addPort">配置端口</el-button>
        <el-button :loading="loading" @click="load">刷新</el-button>
      </div>
    </div>
    <el-table v-loading="loading" :data="shown" row-key="port" size="small" :empty-text="emptyText" :row-class-name="rowClass">
      <el-table-column type="expand">
        <template #default="{ row }: { row: PortRow }">
          <PortControls :client-id="clientId" :row="row" @changed="reload" />
          <div v-if="row.procs?.length" class="pg-expand-procs">
            <ProcList :procs="row.procs" />
          </div>
          <PortRules v-if="!row.gone && row.mode" :client-id="clientId" :port="row.port" :mode="row.mode" @changed="reload" />
        </template>
      </el-table-column>
      <el-table-column label="端口" width="200">
        <template #default="{ row }: { row: PortRow }">
          <span class="pg-mono">{{ row.port }}</span>
          <el-tag v-if="accessMark(row) === 'allow'" size="small" type="success" style="margin-left: 4px">allow</el-tag>
          <el-tag v-else-if="accessMark(row) === 'deny'" size="small" type="danger" style="margin-left: 4px">deny</el-tag>
          <el-tag v-if="row.protected" size="small" type="info" style="margin-left: 4px">受保护</el-tag>
        </template>
      </el-table-column>
      <el-table-column width="170">
        <template #header>
          <el-tooltip content="最近一次连接尝试，放行和拒绝都算。客户端上报时间和采样事件里较晚的那个优先；两边都没有时为空。放行模式下未被采样的普通访问，只有客户端自己记了时间才会出现。" placement="top">
            <span>最近访问</span>
          </el-tooltip>
        </template>
        <template #default="{ row }: { row: PortRow }">{{ fmtTime(row.last_access) }}</template>
      </el-table-column>
      <el-table-column label="协议" width="90">
        <template #default="{ row }: { row: PortRow }">{{ proto(row) }}</template>
      </el-table-column>
      <el-table-column width="180">
        <template #header>
          <el-tooltip content="当前入站连接快照。TCP 为已建立连接，UDP 为流数量，源为不重复的来源 IPv4。回环和本机到本机不计入。" placement="top">
            <span>当前连接</span>
          </el-tooltip>
        </template>
        <template #default="{ row }: { row: PortRow }">
          <span v-if="row.tcp_established == null && row.udp_flows == null">-</span>
          <span v-else>TCP {{ row.tcp_established ?? 0 }} / UDP {{ row.udp_flows ?? 0 }} / 源 {{ row.session_sources ?? 0 }}</span>
        </template>
      </el-table-column>
      <el-table-column label="监听" width="90">
        <template #default="{ row }: { row: PortRow }">
          <el-tag v-if="row.open === true" size="small" type="success">监听中</el-tag>
          <el-tag v-else-if="row.open === false" size="small" type="info">未监听</el-tag>
          <span v-else class="pg-muted">-</span>
        </template>
      </el-table-column>
      <el-table-column label="进程" min-width="180">
        <template #default="{ row }: { row: PortRow }">
          <span class="pg-proc-line" :class="row.procs?.length ? 'pg-mono' : 'pg-muted'" :title="procSummary(row.procs) || undefined">{{ procText(row) }}</span>
        </template>
      </el-table-column>
      <el-table-column label="模式" width="160">
        <template #default="{ row }: { row: PortRow }">
          <span v-if="row.mode">{{ modeText[row.mode] }}</span>
          <span v-else class="pg-muted">-</span>
          <span v-if="row.mode && !row.configured" class="pg-muted" style="margin-left: 4px">默认</span>
        </template>
      </el-table-column>
      <el-table-column label="执行" width="90">
        <template #default="{ row }: { row: PortRow }">
          <span v-if="row.exec" :title="row.exec_detail || undefined">
            <el-tag size="small" :type="execType[row.exec]">{{ execText[row.exec] }}</el-tag>
          </span>
          <span v-else class="pg-muted">-</span>
        </template>
      </el-table-column>
      <el-table-column label="名单" width="130">
        <template #default="{ row }: { row: PortRow }">
          <div class="pg-lists">
            <span v-if="row.mode === 'deny'">白 {{ row.whitelist }}</span>
            <span v-else-if="row.mode === 'monitor'">黑 {{ row.blacklist }}</span>
            <span v-else class="pg-muted">-</span>
            <span v-if="row.public_whitelist || row.public_blacklist" class="pg-muted pg-public" title="公共名单对所有端口生效">
              公共 白 {{ row.public_whitelist }} / 黑 {{ row.public_blacklist }}
            </span>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="开始监听" width="170">
        <template #default="{ row }: { row: PortRow }">{{ fmtTime(row.listen_since) }}</template>
      </el-table-column>
      <el-table-column label="下线时间" width="170">
        <template #default="{ row }: { row: PortRow }">{{ fmtTime(row.closed_at) }}</template>
      </el-table-column>
    </el-table>
  </div>
</template>

<style scoped>
.pg-port-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 12px;
  gap: 8px;
  flex-wrap: wrap;
}
.pg-open-count {
  margin-right: 8px;
  color: var(--el-text-color-primary);
}
.pg-lists {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.pg-public {
  font-size: 12px;
  width: fit-content;
}
.pg-proc-line {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.pg-expand-procs {
  margin-top: 8px;
}
:deep(.pg-port-closed) {
  --el-table-tr-bg-color: var(--el-fill-color);
}
:deep(.pg-port-closed td.el-table__cell) {
  color: var(--el-text-color-secondary);
}
</style>
