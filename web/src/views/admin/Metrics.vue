<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { api, errMsg } from '@/api'
import { fmtBytesLong, fmtPct, fmtRate, fmtTime } from '@/format'
import type { MetricsDetail, MetricsGPU, MetricsRow } from '@/types'
import { clientLabel } from './clientLabel'

const rows = ref<MetricsRow[]>([])
const loading = ref(false)
const saving = ref('')
const querying = ref('')
const drawer = ref(false)
const detailLoading = ref(false)
const current = ref<MetricsRow | null>(null)
const detail = ref<MetricsDetail | null>(null)

const intervals = [
  { secs: 0, label: '关闭' },
  { secs: 300, label: '5 分钟' },
  { secs: 3600, label: '1 小时' },
]

function fmtLoad(row: MetricsRow): string {
  if (row.load1 == null || row.load5 == null || row.load15 == null) return '—'
  return `${row.load1.toFixed(2)} / ${row.load5.toFixed(2)} / ${row.load15.toFixed(2)}`
}

function gpuPct(g: MetricsGPU): string {
  if (g.mem_total_bytes <= 0) return '—'
  return fmtPct(g.mem_used_bytes / g.mem_total_bytes)
}

function fmtWatts(v: number | null): string {
  if (v == null || !Number.isFinite(v)) return '—'
  return `${v.toFixed(1)} W`
}

function patchRow(row: MetricsRow, d: MetricsDetail) {
  row.collected_at = d.collected_at
  row.load1 = d.load1
  row.load5 = d.load5
  row.load15 = d.load15
  row.mem_usage = d.mem_usage
  row.gpu_usage = d.gpu_usage
  row.disk_usage = d.disk_usage
  row.rx_bytes_today = d.rx_bytes_today
  row.tx_bytes_today = d.tx_bytes_today
}

function load() {
  loading.value = true
  api
    .get<MetricsRow[] | null>('/metrics')
    .then((r) => (rows.value = r ?? []))
    .catch((e) => ElMessage.error(errMsg(e)))
    .finally(() => (loading.value = false))
}

function openRow(row: MetricsRow) {
  current.value = row
  detail.value = null
  drawer.value = true
  if (!row.collected_at) return
  detailLoading.value = true
  api
    .get<MetricsDetail>('/clients/' + encodeURIComponent(row.client_id) + '/metrics')
    .then((d) => {
      if (current.value?.client_id === row.client_id) detail.value = d
    })
    .catch((e) => ElMessage.error(errMsg(e)))
    .finally(() => (detailLoading.value = false))
}

function onInterval(row: MetricsRow, secs: number) {
  const next = Number(secs)
  if (!Number.isFinite(next)) return
  const prev = row.interval_secs
  row.interval_secs = next
  saving.value = row.client_id
  api
    .put<{ offline: boolean }>('/clients/' + encodeURIComponent(row.client_id) + '/metrics/interval', { secs: next })
    .then((r) => ElMessage.success(r.offline ? '已保存，客户端下次连接后生效' : '汇报间隔已更新'))
    .catch((e) => {
      row.interval_secs = prev
      ElMessage.error(errMsg(e))
    })
    .finally(() => {
      if (saving.value === row.client_id) saving.value = ''
    })
}

function collect(row: MetricsRow) {
  querying.value = row.client_id
  api
    .post<MetricsDetail>('/clients/' + encodeURIComponent(row.client_id) + '/metrics/query')
    .then((d) => {
      patchRow(row, d)
      if (current.value?.client_id === row.client_id) detail.value = d
      ElMessage.success('已采集')
    })
    .catch((e) => ElMessage.error(errMsg(e)))
    .finally(() => {
      if (querying.value === row.client_id) querying.value = ''
    })
}

onMounted(load)
</script>

<template>
  <div class="pg-page pg-metrics">
    <div class="pg-toolbar">
      <h2>监控</h2>
      <el-button :loading="loading" @click="load">刷新</el-button>
    </div>
    <p class="pg-muted pg-metrics-note">磁盘百分比按文件系统合计，显存按各卡合计。当日流量用客户端本地时区。</p>
    <el-table v-loading="loading" :data="rows" size="small" empty-text="还没有已批准的客户端" @row-click="openRow">
      <el-table-column label="机器" min-width="180">
        <template #default="{ row }: { row: MetricsRow }">
          <div>{{ clientLabel(row) }}</div>
          <div class="pg-mono pg-muted">{{ row.client_ip || row.mac }}</div>
        </template>
      </el-table-column>
      <el-table-column label="负载 1 / 5 / 15" min-width="150">
        <template #default="{ row }: { row: MetricsRow }">{{ fmtLoad(row) }}</template>
      </el-table-column>
      <el-table-column label="内存" width="90">
        <template #default="{ row }: { row: MetricsRow }">{{ fmtPct(row.mem_usage) }}</template>
      </el-table-column>
      <el-table-column label="显存" width="90">
        <template #default="{ row }: { row: MetricsRow }">{{ fmtPct(row.gpu_usage) }}</template>
      </el-table-column>
      <el-table-column label="磁盘" width="90">
        <template #default="{ row }: { row: MetricsRow }">{{ fmtPct(row.disk_usage) }}</template>
      </el-table-column>
      <el-table-column label="当日入流量" min-width="110">
        <template #default="{ row }: { row: MetricsRow }">{{ fmtBytesLong(row.rx_bytes_today) }}</template>
      </el-table-column>
      <el-table-column label="当日出流量" min-width="110">
        <template #default="{ row }: { row: MetricsRow }">{{ fmtBytesLong(row.tx_bytes_today) }}</template>
      </el-table-column>
      <el-table-column label="采样时间" min-width="160">
        <template #default="{ row }: { row: MetricsRow }">{{ fmtTime(row.collected_at) }}</template>
      </el-table-column>
      <el-table-column label="汇报间隔" width="130">
        <template #default="{ row }: { row: MetricsRow }">
          <div @click.stop>
            <el-select
              :model-value="row.interval_secs"
              size="small"
              style="width: 108px"
              :disabled="!row.supports_interval || saving === row.client_id"
              @change="(v: number) => onInterval(row, v)"
            >
              <el-option v-for="opt in intervals" :key="opt.secs" :label="opt.label" :value="opt.secs" />
            </el-select>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="操作" width="110">
        <template #default="{ row }: { row: MetricsRow }">
          <div @click.stop>
            <el-button
              link
              type="primary"
              :disabled="!row.online || !row.supports_metrics"
              :loading="querying === row.client_id"
              @click="collect(row)"
            >
              立即采集
            </el-button>
          </div>
        </template>
      </el-table-column>
    </el-table>

    <el-drawer v-model="drawer" :title="current ? clientLabel(current) : '监控'" size="640px">
      <div v-loading="detailLoading">
        <p v-if="current && !current.collected_at && !detail" class="pg-muted">还没有采样。在线时可点「立即采集」。</p>
        <template v-if="detail">
          <p class="pg-muted">采样 {{ fmtTime(detail.collected_at) }}<span v-if="detail.boot_id"> · {{ detail.boot_id }}</span></p>
          <el-descriptions :column="1" border size="small">
            <el-descriptions-item label="负载 1 / 5 / 15">
              {{ detail.load1.toFixed(2) }} / {{ detail.load5.toFixed(2) }} / {{ detail.load15.toFixed(2) }}
            </el-descriptions-item>
            <el-descriptions-item label="CPU 使用率">{{ fmtPct(detail.cpu_usage) }}</el-descriptions-item>
            <el-descriptions-item label="内存">
              {{ fmtPct(detail.mem_usage) }} · 可用 {{ fmtBytesLong(detail.mem_available_bytes) }} / {{ fmtBytesLong(detail.mem_total_bytes) }}
            </el-descriptions-item>
            <el-descriptions-item label="Swap">
              空闲 {{ fmtBytesLong(detail.swap_free_bytes) }} / {{ fmtBytesLong(detail.swap_total_bytes) }}
            </el-descriptions-item>
            <el-descriptions-item label="物理盘">{{ fmtBytesLong(detail.disk_hardware_bytes) }}</el-descriptions-item>
            <el-descriptions-item label="文件系统">
              {{ fmtPct(detail.disk_usage) }} · 已用 {{ fmtBytesLong(detail.disk_used_bytes) }} / {{ fmtBytesLong(detail.disk_size_bytes) }}
              · 剩余 {{ fmtBytesLong(detail.disk_avail_bytes) }}
            </el-descriptions-item>
            <el-descriptions-item label="磁盘读写">{{ fmtRate(detail.disk_read_bps) }} / {{ fmtRate(detail.disk_write_bps) }}</el-descriptions-item>
            <el-descriptions-item label="网络累计">入 {{ fmtBytesLong(detail.rx_bytes) }} · 出 {{ fmtBytesLong(detail.tx_bytes) }}</el-descriptions-item>
            <el-descriptions-item label="网络速率">{{ fmtRate(detail.rx_bps) }} / {{ fmtRate(detail.tx_bps) }}</el-descriptions-item>
            <el-descriptions-item label="当日流量">
              入 {{ fmtBytesLong(detail.rx_bytes_today) }} · 出 {{ fmtBytesLong(detail.tx_bytes_today) }} · {{ detail.day }}
            </el-descriptions-item>
            <el-descriptions-item label="显存">{{ fmtPct(detail.gpu_usage) }}</el-descriptions-item>
          </el-descriptions>

          <section class="pg-section">
            <h3>文件系统</h3>
            <el-table :data="detail.filesystems" size="small" empty-text="无">
              <el-table-column prop="mount" label="挂载点" min-width="120" />
              <el-table-column prop="fstype" label="类型" width="80" />
              <el-table-column prop="dev" label="设备" width="80" />
              <el-table-column label="已用 / 容量" min-width="160">
                <template #default="{ row }">{{ fmtBytesLong(row.used_bytes) }} / {{ fmtBytesLong(row.size_bytes) }}</template>
              </el-table-column>
              <el-table-column label="剩余" min-width="90">
                <template #default="{ row }">{{ fmtBytesLong(row.avail_bytes) }}</template>
              </el-table-column>
            </el-table>
          </section>

          <section class="pg-section">
            <h3>物理盘</h3>
            <el-table :data="detail.block_devices" size="small" empty-text="无">
              <el-table-column prop="name" label="设备" />
              <el-table-column label="容量">
                <template #default="{ row }">{{ fmtBytesLong(row.size_bytes) }}</template>
              </el-table-column>
            </el-table>
          </section>

          <section class="pg-section">
            <h3>网卡</h3>
            <el-table :data="detail.nics" size="small" empty-text="无">
              <el-table-column prop="name" label="网卡" width="100" />
              <el-table-column label="累计入" min-width="100">
                <template #default="{ row }">{{ fmtBytesLong(row.rx_bytes) }}</template>
              </el-table-column>
              <el-table-column label="累计出" min-width="100">
                <template #default="{ row }">{{ fmtBytesLong(row.tx_bytes) }}</template>
              </el-table-column>
              <el-table-column label="速率" min-width="160">
                <template #default="{ row }">{{ fmtRate(row.rx_bps) }} / {{ fmtRate(row.tx_bps) }}</template>
              </el-table-column>
            </el-table>
          </section>

          <section class="pg-section">
            <h3>显卡</h3>
            <el-table :data="detail.gpus" size="small" empty-text="无 NVIDIA 显卡">
              <el-table-column prop="index" label="#" width="50" />
              <el-table-column prop="name" label="名称" min-width="140" />
              <el-table-column label="显存" min-width="150">
                <template #default="{ row }: { row: MetricsGPU }">
                  {{ gpuPct(row) }} · {{ fmtBytesLong(row.mem_used_bytes) }} / {{ fmtBytesLong(row.mem_total_bytes) }}
                </template>
              </el-table-column>
              <el-table-column label="功耗" min-width="120">
                <template #default="{ row }: { row: MetricsGPU }">{{ fmtWatts(row.power_watts) }} / {{ fmtWatts(row.power_limit_watts) }}</template>
              </el-table-column>
            </el-table>
          </section>
        </template>
      </div>
    </el-drawer>
  </div>
</template>

<style scoped>
.pg-page.pg-metrics {
  max-width: 1440px;
}
.pg-metrics-note {
  margin: 0 0 12px;
}
.pg-section {
  margin-top: 16px;
}
.pg-section h3 {
  margin: 0 0 8px;
  font-size: 14px;
}
</style>
