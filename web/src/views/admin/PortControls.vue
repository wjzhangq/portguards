<script setup lang="ts">
import { ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api, errMsg } from '@/api'
import type { Mode, PortRow } from '@/types'
import { runCmd, type CmdArgs } from './command'
import { modes, modeText } from './labels'

const props = defineProps<{ clientId: string; row: PortRow }>()
const emit = defineEmits<{ changed: [] }>()
const busy = ref(false)

function send(cmd: string, args: CmdArgs) {
  busy.value = true
  runCmd(props.clientId, cmd, { port: props.row.port, ...args })
    .finally(() => (busy.value = false))
    .then((ok) => {
      if (ok) emit('changed')
    })
}

const setMode = (mode: Mode) => send('set_mode', { mode })
const setMacOnly = (on: boolean) => send('set_mac_only', { on })
const setSampling = (on: boolean) => send(on ? 'sample_enable' : 'sample_disable', {})
const setRate = (rate: number) => send('sample_rate', { rate })
const clearSamples = () => send('sample_clear', {})

function remove() {
  const text = props.row.configured
    ? `删除端口 ${props.row.port} 的配置？它会回到默认模式，名单会被清空。`
    : `不再显示已下线的端口 ${props.row.port}？`
  ElMessageBox.confirm(text, '删除端口', { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' })
    .then(() => api.del(`/clients/${encodeURIComponent(props.clientId)}/ports/${props.row.port}`))
    .then(() => {
      ElMessage.success('已删除')
      emit('changed')
    })
    .catch((e: unknown) => {
      if (e !== 'cancel' && e !== 'close') ElMessage.error(errMsg(e))
    })
}
</script>

<template>
  <div class="pg-port-controls">
    <span class="pg-muted">模式</span>
    <el-select :model-value="row.mode || undefined" size="small" style="width: 200px" :disabled="busy || !row.mode" @update:model-value="(m: Mode) => setMode(m)">
      <el-option v-for="m in modes" :key="m" :label="modeText[m]" :value="m" :disabled="m === 'deny' && row.protected" />
    </el-select>
    <template v-if="row.mode === 'deny'">
      <span class="pg-muted">仅 MAC</span>
      <el-switch :model-value="row.mac_only" size="small" :disabled="busy" @change="(v: string | number | boolean) => setMacOnly(!!v)" />
    </template>
    <template v-if="row.mode === 'monitor'">
      <span class="pg-muted">采样</span>
      <el-switch :model-value="!!row.sampling?.enabled" size="small" :disabled="busy" @change="(v: string | number | boolean) => setSampling(!!v)" />
      <el-input-number
        :model-value="row.sampling?.rate ?? 0"
        :min="0"
        size="small"
        controls-position="right"
        style="width: 110px"
        title="采样率"
        @change="(v: number | undefined) => v !== undefined && setRate(v)"
      />
      <el-button link size="small" :disabled="busy" @click="clearSamples">清空采样</el-button>
    </template>
    <el-tooltip v-if="row.open === false" :disabled="!row.protected" content="受保护端口不能删除">
      <span>
        <el-button type="danger" plain size="small" :disabled="row.protected || busy" @click="remove">删除</el-button>
      </span>
    </el-tooltip>
  </div>
</template>

<style scoped>
.pg-port-controls {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  padding: 4px 24px 0;
}
</style>
