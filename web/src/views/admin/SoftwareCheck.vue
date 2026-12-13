<script setup lang="ts">
import { ref } from 'vue'
import { ElMessage } from 'element-plus'
import { api, errMsg } from '@/api'
import { fmtTime } from '@/format'
import type { ProcFindReport, ProcHit, ProcMachine, ProcNameResult } from '@/types'
import ClientName from './ClientName.vue'

const presets = ['R7 Agent', 'Sentinel One']
const names = ref<string[]>([])
const draft = ref('')
const loading = ref(false)
const report = ref<ProcFindReport | null>(null)

function byteLen(s: string): number {
  return new TextEncoder().encode(s).length
}

function selected(name: string): boolean {
  return names.value.includes(name)
}

function toggle(name: string) {
  if (selected(name)) {
    remove(name)
    return
  }
  add(name)
}

function add(name: string) {
  const n = name.trim()
  if (!n || names.value.includes(n)) {
    draft.value = ''
    return
  }
  if (byteLen(n) > 64 || n.includes('/') || n.includes('\0')) {
    ElMessage.warning('进程名须为 1～64 字节，且不能含 /')
    return
  }
  if (names.value.length >= 64) {
    ElMessage.warning('一次最多检查 64 个名字')
    return
  }
  names.value.push(n)
  draft.value = ''
}

function remove(name: string) {
  names.value = names.value.filter((n) => n !== name)
}

function check() {
  loading.value = true
  api
    .post<ProcFindReport>('/proc-find', { names: names.value })
    .then((r) => {
      report.value = r
    })
    .catch((e) => ElMessage.error(errMsg(e)))
    .finally(() => {
      loading.value = false
    })
}

function resultOf(m: ProcMachine, name: string): ProcNameResult | undefined {
  return m.results?.find((r) => r.name === name)
}

function statusText(m: ProcMachine): string {
  if (m.status === 'ok') return '已检查'
  if (m.status === 'offline') return '离线'
  if (m.status === 'unsupported') return '不支持'
  if (m.error === 'timeout') return '超时'
  return '失败'
}

function statusType(m: ProcMachine): 'success' | 'info' | 'warning' | 'danger' {
  if (m.status === 'ok') return 'success'
  if (m.status === 'offline') return 'info'
  if (m.status === 'unsupported' || m.error === 'timeout') return 'warning'
  return 'danger'
}

function installedText(m: ProcMachine, name: string): string {
  if (m.status !== 'ok') return '—'
  return resultOf(m, name)?.installed === 'yes' ? '有' : '未知'
}

function runningText(m: ProcMachine, name: string): string {
  if (m.status !== 'ok') return '—'
  return resultOf(m, name)?.running ? '在运行' : '未运行'
}

function uptimeText(m: ProcMachine, name: string): string {
  if (m.status !== 'ok') return '—'
  const secs = resultOf(m, name)?.uptime_secs
  if (secs == null) return '—'
  return fmtDuration(secs)
}

function fmtDuration(secs: number): string {
  const d = Math.floor(secs / 86400)
  const h = Math.floor((secs % 86400) / 3600)
  const m = Math.floor((secs % 3600) / 60)
  if (d > 0) return h > 0 ? `${d}天${h}小时` : `${d}天`
  if (h > 0) return m > 0 ? `${h}小时${m}分` : `${h}小时`
  if (m > 0) return `${m}分`
  return `${secs}秒`
}

function procsOf(m: ProcMachine, name: string): ProcHit[] {
  return resultOf(m, name)?.procs ?? []
}

function truncated(m: ProcMachine, name: string): boolean {
  return !!resultOf(m, name)?.truncated
}

function clientHref(id: string): string {
  return '/admin/clients/' + encodeURIComponent(id)
}
</script>

<template>
  <div class="pg-page">
    <el-card shadow="never">
      <div class="pg-toolbar">
        <h2>安全软件</h2>
        <el-button type="primary" :disabled="names.length === 0" :loading="loading" @click="check">检查</el-button>
      </div>
      <p class="pg-muted pg-note">
        检查所有已批准的机器。名字精确匹配正在运行进程的 comm，或命令行第一个参数的文件名，区分大小写，不能含 /。没找到进程时无法判断软件是否已安装。
      </p>
      <div class="pg-presets">
        <el-button v-for="name in presets" :key="name" :type="selected(name) ? 'primary' : 'default'" @click="toggle(name)">
          {{ name }}
        </el-button>
      </div>
      <div class="pg-add">
        <el-input v-model="draft" placeholder="输入进程名后添加" clearable @keyup.enter="add(draft)" />
        <el-button :disabled="!draft.trim()" @click="add(draft)">添加</el-button>
      </div>
      <div v-if="names.length" class="pg-picked">
        <el-tag v-for="name in names" :key="name" closable @close="remove(name)">{{ name }}</el-tag>
      </div>
    </el-card>

    <el-card v-for="name in report?.names ?? []" :key="name" shadow="never" class="pg-result">
      <h3>{{ name }}</h3>
      <p v-if="!(report?.machines ?? []).length" class="pg-muted">没有已批准的机器。</p>
      <el-table v-else :data="report?.machines ?? []" row-key="client_id" style="width: 100%">
        <el-table-column label="机器" min-width="220">
          <template #default="{ row }: { row: ProcMachine }">
            <router-link :to="clientHref(row.client_id)">
              <ClientName :hostname="row.hostname" :remark="row.remark" />
            </router-link>
            <div class="pg-mono pg-muted">{{ row.client_ip }}</div>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="110">
          <template #default="{ row }: { row: ProcMachine }">
            <el-tag size="small" :type="statusType(row)" effect="plain">{{ statusText(row) }}</el-tag>
            <div v-if="row.status === 'error' && row.error && row.error !== 'timeout'" class="pg-muted">{{ row.error }}</div>
          </template>
        </el-table-column>
        <el-table-column label="有没有软件" width="120">
          <template #default="{ row }: { row: ProcMachine }">{{ installedText(row, name) }}</template>
        </el-table-column>
        <el-table-column label="有没有运行" width="120">
          <template #default="{ row }: { row: ProcMachine }">{{ runningText(row, name) }}</template>
        </el-table-column>
        <el-table-column label="运行时间" width="140">
          <template #default="{ row }: { row: ProcMachine }">
            <div>{{ uptimeText(row, name) }}</div>
            <div v-if="resultOf(row, name)?.start_time" class="pg-muted">{{ fmtTime(resultOf(row, name)?.start_time) }}</div>
          </template>
        </el-table-column>
        <el-table-column label="进程" min-width="280">
          <template #default="{ row }: { row: ProcMachine }">
            <span v-if="row.status !== 'ok'" class="pg-muted">—</span>
            <template v-else>
              <el-tag v-if="truncated(row, name)" size="small" type="warning">结果已截断</el-tag>
              <div v-for="p in procsOf(row, name)" :key="p.pid + p.start_time" class="pg-proc">
                <span class="pg-mono">{{ p.pid }}</span>
                {{ p.name || '-' }}
                <span class="pg-muted">{{ fmtTime(p.start_time) }}</span>
                <div v-if="p.cmdline" class="pg-mono pg-muted">{{ p.cmdline }}</div>
              </div>
              <span v-if="!procsOf(row, name).length" class="pg-muted">—</span>
            </template>
          </template>
        </el-table-column>
      </el-table>
    </el-card>
  </div>
</template>

<style scoped>
.pg-note {
  margin-top: 0;
}
.pg-presets,
.pg-add,
.pg-picked {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 12px;
}
.pg-add .el-input {
  width: 280px;
}
.pg-result {
  margin-top: 16px;
}
.pg-result h3 {
  margin: 0 0 12px;
  font-size: 16px;
}
.pg-proc {
  margin-top: 4px;
}
</style>
