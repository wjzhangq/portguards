<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { api, errMsg } from '@/api'
import type { Mode, PortExec, PortRow, PortsResult } from '@/types'
import { runCmd, type CmdArgs } from './command'
import { execText, execType, modes, modeText } from './labels'
import PortRules from './PortRules.vue'
import ProcList from './ProcList.vue'

const props = defineProps<{ clientId: string }>()
const emit = defineEmits<{ changed: [] }>()

const rows = ref<PortRow[]>([])
const execution = ref<PortExec[]>([])
const publicExec = ref<PortExec | null>(null)
const source = ref<'live' | 'server'>('server')
const procsTruncated = ref(false)
const loading = ref(false)
const busyPort = ref<number | null>(null)
const addForm = reactive<{ port: number | undefined; mode: Mode }>({ port: undefined, mode: 'monitor' })

function load() {
  loading.value = true
  api
    .get<PortsResult>(`/clients/${encodeURIComponent(props.clientId)}/ports`)
    .then((r) => {
      rows.value = (r.ports ?? []).slice().sort((a, b) => a.port - b.port)
      execution.value = r.execution ?? []
      publicExec.value = r.public_execution ?? null
      source.value = r.source
      procsTruncated.value = !!r.procs_truncated
    })
    .catch((e) => ElMessage.error(errMsg(e)))
    .finally(() => (loading.value = false))
}

function send(port: number, cmd: string, args: CmdArgs) {
  busyPort.value = port
  runCmd(props.clientId, cmd, { port, ...args }).then((ok) => {
    busyPort.value = null
    if (ok) emit('changed')
    load()
  })
}

const setMode = (r: PortRow, mode: Mode) => send(r.port, 'set_mode', { mode })
const setMacOnly = (r: PortRow, on: boolean) => send(r.port, 'set_mac_only', { on })
const setSampling = (r: PortRow, on: boolean) => send(r.port, on ? 'sample_enable' : 'sample_disable', {})
const setRate = (r: PortRow, rate: number) => send(r.port, 'sample_rate', { rate })
const clearSamples = (r: PortRow) => send(r.port, 'sample_clear', {})

function addPort() {
  const p = addForm.port
  if (!p || p < 1 || p > 65535) {
    ElMessage.warning('端口必须在 1-65535')
    return
  }
  send(p, 'set_mode', { mode: addForm.mode })
  addForm.port = undefined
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

function proto(r: PortRow): string {
  const p = [r.tcp ? 'TCP' : '', r.udp ? 'UDP' : ''].filter(Boolean)
  return p.length ? p.join('/') : '-'
}

defineExpose({ load })
onMounted(load)
</script>

<template>
  <div>
    <div class="pg-port-bar">
      <span class="pg-muted">
        数据来源：{{ source === 'live' ? '客户端实时上报' : '服务端策略（客户端离线）' }}
        <span v-if="execSummary()"> · {{ execSummary() }}</span>
        <el-tag v-if="procsTruncated" size="small" type="warning" style="margin-left: 8px">进程列表已截断</el-tag>
      </span>
      <div style="display: flex; gap: 8px">
        <el-input-number v-model="addForm.port" :min="1" :max="65535" placeholder="端口" controls-position="right" />
        <el-select v-model="addForm.mode" style="width: 200px">
          <el-option v-for="m in modes" :key="m" :label="modeText[m]" :value="m" />
        </el-select>
        <el-button type="primary" @click="addPort">配置端口</el-button>
        <el-button :loading="loading" @click="load">刷新</el-button>
      </div>
    </div>
    <el-table v-loading="loading" :data="rows" row-key="port" size="small" empty-text="暂无端口">
      <el-table-column type="expand">
        <template #default="{ row }: { row: PortRow }">
          <PortRules :client-id="clientId" :port="row.port" :mode="row.mode" @changed="load(); emit('changed')" />
        </template>
      </el-table-column>
      <el-table-column label="端口" width="110">
        <template #default="{ row }: { row: PortRow }">
          <span class="pg-mono">{{ row.port }}</span>
          <el-tag v-if="row.protected" size="small" type="info" style="margin-left: 4px">受保护</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="协议" width="90">
        <template #default="{ row }: { row: PortRow }">{{ proto(row) }}</template>
      </el-table-column>
      <el-table-column label="监听" width="70">
        <template #default="{ row }: { row: PortRow }">
          {{ row.open === true ? '是' : row.open === false ? '否' : '-' }}
        </template>
      </el-table-column>
      <el-table-column label="进程" min-width="220">
        <template #default="{ row }: { row: PortRow }">
          <ProcList :procs="row.procs" />
        </template>
      </el-table-column>
      <el-table-column label="模式" width="210">
        <template #default="{ row }: { row: PortRow }">
          <el-select
            :model-value="row.mode"
            size="small"
            :disabled="busyPort === row.port"
            @update:model-value="(m: Mode) => setMode(row, m)"
          >
            <el-option
              v-for="m in modes"
              :key="m"
              :label="modeText[m]"
              :value="m"
              :disabled="m === 'deny' && row.protected"
            />
          </el-select>
          <span v-if="!row.configured" class="pg-muted" style="margin-left: 4px">默认</span>
        </template>
      </el-table-column>
      <el-table-column label="执行" width="110">
        <template #default="{ row }: { row: PortRow }">
          <el-tooltip v-if="row.exec" :content="row.exec_detail || execText[row.exec]" placement="top" :disabled="!row.exec_detail">
            <el-tag size="small" :type="execType[row.exec]">{{ execText[row.exec] }}</el-tag>
          </el-tooltip>
          <span v-else class="pg-muted">-</span>
        </template>
      </el-table-column>
      <el-table-column label="仅 MAC" width="80">
        <template #default="{ row }: { row: PortRow }">
          <el-switch
            v-if="row.mode === 'deny'"
            :model-value="row.mac_only"
            size="small"
            :disabled="busyPort === row.port"
            @change="(v: string | number | boolean) => setMacOnly(row, !!v)"
          />
          <span v-else class="pg-muted">-</span>
        </template>
      </el-table-column>
      <el-table-column label="名单" width="150">
        <template #default="{ row }: { row: PortRow }">
          <div class="pg-lists">
            <span v-if="row.mode === 'deny'">白 {{ row.whitelist }}</span>
            <span v-else-if="row.mode === 'monitor'">黑 {{ row.blacklist }}</span>
            <span v-else class="pg-muted">-</span>
            <el-tooltip content="公共名单对所有端口生效" placement="top">
              <span v-if="row.public_whitelist || row.public_blacklist" class="pg-muted pg-public">
                公共 白 {{ row.public_whitelist }} / 黑 {{ row.public_blacklist }}
              </span>
            </el-tooltip>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="采样" min-width="240">
        <template #default="{ row }: { row: PortRow }">
          <div v-if="row.mode === 'monitor'" class="pg-sampling">
            <el-switch
              :model-value="!!row.sampling?.enabled"
              size="small"
              :disabled="busyPort === row.port"
              @change="(v: string | number | boolean) => setSampling(row, !!v)"
            />
            <el-input-number
              :model-value="row.sampling?.rate ?? 0"
              :min="0"
              size="small"
              controls-position="right"
              style="width: 100px"
              title="采样率"
              @change="(v: number | undefined) => v !== undefined && setRate(row, v)"
            />
            <el-button link size="small" @click="clearSamples(row)">清空</el-button>
          </div>
          <span v-else class="pg-muted">-</span>
        </template>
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
.pg-sampling {
  display: flex;
  align-items: center;
  gap: 8px;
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
</style>
