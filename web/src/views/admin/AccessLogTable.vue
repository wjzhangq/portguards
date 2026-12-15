<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { api, errMsg } from '@/api'
import { fmtTime } from '@/format'
import type { AccessEventRow, AccessEventsPage, AccessKind, SamplingHealth } from '@/types'

const props = defineProps<{ clientId: string; approved: boolean; disabled: boolean }>()

const rows = ref<AccessEventRow[]>([])
const loading = ref(false)
const dropped = ref(0)
const droppedAt = ref<string | null>(null)
const health = ref<SamplingHealth | null>(null)
const q = reactive({
  kind: '' as '' | AccessKind,
  ip: '',
  port: '',
  range: null as [Date, Date] | null,
})
const page = reactive({ current: 1, size: 50, total: 0 })

const kindText: Record<AccessKind, string> = {
  blacklist_drop: '黑名单丢弃',
  whitelist_miss: '白名单未命中',
  whitelist_accept: '白名单放行',
}

function load() {
  loading.value = true
  const port = q.port.trim()
  api
    .get<AccessEventsPage>(`/clients/${encodeURIComponent(props.clientId)}/access-events`, {
      kind: q.kind,
      ip: q.ip.trim(),
      port: port === '' ? undefined : port,
      from: q.range?.[0].toISOString(),
      to: q.range?.[1].toISOString(),
      limit: page.size,
      offset: (page.current - 1) * page.size,
    })
    .then((r) => {
      rows.value = r.events ?? []
      page.total = r.total
      dropped.value = r.dropped
      droppedAt.value = r.dropped_at
      health.value = r.sampling_health
    })
    .catch((e) => ElMessage.error(errMsg(e)))
    .finally(() => (loading.value = false))
}

function search() {
  page.current = 1
  load()
}

onMounted(load)
</script>

<template>
  <div>
    <el-alert
      v-if="!approved"
      type="info"
      :closable="false"
      title="客户端未批准时不会上报访问事件。批准后从下一次统计周期开始上报，断线期间的事件不会补传。"
      style="margin-bottom: 12px"
    />
    <el-alert
      v-if="disabled"
      type="warning"
      :closable="false"
      title="客户端未开启访问事件上报。需要 NFLOG 可用、sample.access_rate 大于 0，并且配置了远程服务器。"
      style="margin-bottom: 12px"
    />
    <el-alert
      v-if="health"
      :type="health.available && health.overruns === 0 ? 'info' : 'warning'"
      :closable="false"
      :title="`NFLOG ${health.available ? '可用' : '不可用'} · 组 ${health.nflog_group ?? '-'} · 访问采样 ${health.access_rate}/s · 访问事件${health.access_events_enabled ? '开启' : '关闭'} · 本周期 overrun ${health.overruns}（${fmtTime(health.reported_at)}）`"
      style="margin-bottom: 12px"
    />
    <el-alert
      v-if="dropped > 0"
      type="warning"
      :closable="false"
      :title="`最近一个上报周期有 ${dropped} 次采样无法归因（例如 NFLOG 缓冲区溢出）。来源表满时按最久未见淘汰，不计入这个数（${fmtTime(droppedAt)}）`"
      style="margin-bottom: 12px"
    />
    <p class="pg-muted pg-access-note">采样次数是内核限速后的计数，不是连接总数。客户端重启或断线期间的访问不会补传。</p>
    <div class="pg-access-bar">
      <el-select v-model="q.kind" placeholder="全部类型" clearable style="width: 150px">
        <el-option label="黑名单丢弃" value="blacklist_drop" />
        <el-option label="白名单未命中" value="whitelist_miss" />
        <el-option label="白名单放行" value="whitelist_accept" />
      </el-select>
      <el-input v-model="q.port" placeholder="端口" clearable style="width: 100px" @keyup.enter="search" />
      <el-input v-model="q.ip" placeholder="来源 IP" clearable style="width: 160px" @keyup.enter="search" />
      <el-date-picker
        v-model="q.range"
        type="datetimerange"
        start-placeholder="开始时间"
        end-placeholder="结束时间"
        style="max-width: 360px"
      />
      <el-button type="primary" @click="search">查询</el-button>
    </div>
    <el-table v-loading="loading" :data="rows" size="small" empty-text="暂无访问事件">
      <el-table-column label="最后出现" width="170">
        <template #default="{ row }: { row: AccessEventRow }">{{ fmtTime(row.last_seen) }}</template>
      </el-table-column>
      <el-table-column label="端口" width="80" prop="port" />
      <el-table-column label="类型" width="120">
        <template #default="{ row }: { row: AccessEventRow }">{{ kindText[row.kind] ?? row.kind }}</template>
      </el-table-column>
      <el-table-column label="来源 IP" min-width="140">
        <template #default="{ row }: { row: AccessEventRow }"><span class="pg-mono">{{ row.ip }}</span></template>
      </el-table-column>
      <el-table-column label="MAC" min-width="150">
        <template #default="{ row }: { row: AccessEventRow }"><span class="pg-mono">{{ row.mac || '-' }}</span></template>
      </el-table-column>
      <el-table-column label="采样次数" width="100" prop="samples" />
      <el-table-column label="采样速率" width="100">
        <template #default="{ row }: { row: AccessEventRow }">{{ row.sample_rate }}/s</template>
      </el-table-column>
      <el-table-column label="首次出现" width="170">
        <template #default="{ row }: { row: AccessEventRow }">{{ fmtTime(row.first_seen) }}</template>
      </el-table-column>
    </el-table>
    <el-pagination
      v-model:current-page="page.current"
      v-model:page-size="page.size"
      :total="page.total"
      :page-sizes="[50, 100, 200]"
      layout="total, sizes, prev, pager, next"
      style="margin-top: 12px; justify-content: flex-end"
      @current-change="load"
      @size-change="search"
    />
  </div>
</template>

<style scoped>
.pg-access-note {
  margin: 0 0 12px;
}
.pg-access-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 12px;
}
</style>
