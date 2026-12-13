<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { api, errMsg } from '@/api'
import { fmtTime } from '@/format'
import type { EgressEventRow, EgressEventsPage, EgressKind } from '@/types'

const props = defineProps<{ clientId: string; approved: boolean; disabled: boolean }>()

const rows = ref<EgressEventRow[]>([])
const loading = ref(false)
const dropped = ref(0)
const droppedAt = ref<string | null>(null)
const q = reactive({
  kind: '' as '' | EgressKind,
  dst: '',
  range: null as [Date, Date] | null,
})
const page = reactive({ current: 1, size: 50, total: 0 })

const kindText: Record<EgressKind, string> = {
  ssh_brute_force: 'SSH 爆破',
  long_conn: '长连接',
}

function load() {
  loading.value = true
  api
    .get<EgressEventsPage>(`/clients/${encodeURIComponent(props.clientId)}/egress-events`, {
      kind: q.kind,
      dst: q.dst.trim(),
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
    })
    .catch((e) => ElMessage.error(errMsg(e)))
    .finally(() => (loading.value = false))
}

function search() {
  page.current = 1
  load()
}

function fmtDuration(secs: number): string {
  const h = Math.floor(secs / 3600)
  const m = Math.floor((secs % 3600) / 60)
  const s = secs % 60
  if (h > 0 && m > 0) return `${h}小时${m}分`
  if (h > 0) return `${h}小时`
  if (m > 0 && s > 0) return `${m}分${s}秒`
  if (m > 0) return `${m}分`
  return `${s}秒`
}

function detail(row: EgressEventRow): string {
  if (row.kind === 'ssh_brute_force') return `窗口内 ${row.count} 次`
  return fmtDuration(row.duration)
}

onMounted(load)
</script>

<template>
  <div>
    <el-alert
      v-if="!approved"
      type="info"
      :closable="false"
      title="客户端未批准时不会上报对外异常告警。批准后从下一次统计周期开始上报，断线期间未发出的告警会在重连后补发。"
      style="margin-bottom: 12px"
    />
    <el-alert
      v-if="disabled"
      type="warning"
      :closable="false"
      title="客户端未开启对外异常告警。需要本地 egress.enabled 为 true，并且 conntrack 事件订阅成功。"
      style="margin-bottom: 12px"
    />
    <el-alert
      v-if="dropped > 0"
      type="warning"
      :closable="false"
      :title="`最近一个上报周期有 ${dropped} 条告警因本地日志已满被淘汰（${fmtTime(droppedAt)}）`"
      style="margin-bottom: 12px"
    />
    <p class="pg-muted pg-egress-note">只记录告警，不阻断出站流量。客户端重启后未上报的告警会丢失，序号也会从 1 重新开始。</p>
    <div class="pg-egress-bar">
      <el-select v-model="q.kind" placeholder="全部类型" clearable style="width: 150px">
        <el-option label="SSH 爆破" value="ssh_brute_force" />
        <el-option label="长连接" value="long_conn" />
      </el-select>
      <el-input v-model="q.dst" placeholder="目的 IP" clearable style="width: 160px" @keyup.enter="search" />
      <el-date-picker
        v-model="q.range"
        type="datetimerange"
        start-placeholder="开始时间"
        end-placeholder="结束时间"
        style="max-width: 360px"
      />
      <el-button type="primary" @click="search">查询</el-button>
    </div>
    <el-table v-loading="loading" :data="rows" size="small" empty-text="暂无对外告警">
      <el-table-column label="告警时间" width="170">
        <template #default="{ row }: { row: EgressEventRow }">{{ fmtTime(row.ts) }}</template>
      </el-table-column>
      <el-table-column label="类型" width="110">
        <template #default="{ row }: { row: EgressEventRow }">{{ kindText[row.kind] ?? row.kind }}</template>
      </el-table-column>
      <el-table-column label="目的地址" min-width="140">
        <template #default="{ row }: { row: EgressEventRow }"><span class="pg-mono">{{ row.dst }}</span></template>
      </el-table-column>
      <el-table-column label="端口" width="80" prop="dport" />
      <el-table-column label="详情" min-width="140">
        <template #default="{ row }: { row: EgressEventRow }">{{ detail(row) }}</template>
      </el-table-column>
      <el-table-column label="序号" width="80" prop="seq" />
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
.pg-egress-note {
  margin: 0 0 12px;
}
.pg-egress-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 12px;
}
</style>
