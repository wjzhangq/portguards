<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { api, errMsg } from '@/api'
import { fmtTime } from '@/format'
import type { ClientView, EgressEventRow, EgressEventsPage, EgressKind, EgressProc, EgressSummary, LongConnGroup } from '@/types'
import { clientLabel } from './clientLabel'

const props = withDefaults(defineProps<{ clientId?: string; approved?: boolean; disabled?: boolean }>(), {
  clientId: '',
  approved: true,
  disabled: false,
})

const events = ref<EgressEventRow[]>([])
const groups = ref<LongConnGroup[]>([])
const machines = ref<ClientView[]>([])
const loading = ref(false)
const dropped = ref(0)
const droppedAt = ref<string | null>(null)
const summary = ref<EgressSummary | null>(null)
const machineId = ref('')
const q = reactive({
  kind: '' as '' | EgressKind,
  dst: '',
  range: null as [Date, Date] | null,
})
const appliedKind = ref<'' | EgressKind>('')
const longPage = reactive({ current: 1, size: 50, total: 0 })
const sshPage = reactive({ current: 1, size: 50, total: 0 })

const showMachine = computed(() => !props.clientId)
const showLong = computed(() => appliedKind.value !== 'ssh_brute_force')
const showSsh = computed(() => appliedKind.value !== 'long_conn')
const showBoth = computed(() => showLong.value && showSsh.value)

function path() {
  if (!props.clientId) return '/egress-events'
  return `/clients/${encodeURIComponent(props.clientId)}/egress-events`
}

function clientHref(id: string) {
  return '/admin/clients/' + encodeURIComponent(id) + '?tab=egress'
}

function query(kind: string, page: { current: number; size: number }) {
  return {
    kind,
    client_id: props.clientId ? undefined : machineId.value,
    dst: q.dst.trim(),
    from: q.range?.[0].toISOString(),
    to: q.range?.[1].toISOString(),
    limit: page.size,
    offset: (page.current - 1) * page.size,
  }
}

function noteDropped(r: EgressEventsPage) {
  if (!props.clientId) return
  dropped.value = r.dropped
  droppedAt.value = r.dropped_at
  if (r.summary !== undefined) summary.value = r.summary
}

function loadLong() {
  return api.get<EgressEventsPage>(path(), query('long_conn', longPage)).then((r) => {
    groups.value = r.groups ?? []
    longPage.total = r.total
    noteDropped(r)
  })
}

function loadSsh() {
  return api.get<EgressEventsPage>(path(), query('ssh_brute_force', sshPage)).then((r) => {
    events.value = r.events ?? []
    sshPage.total = r.total
    noteDropped(r)
  })
}

function load() {
  loading.value = true
  const jobs: Promise<void>[] = []
  if (showLong.value) jobs.push(loadLong())
  if (showSsh.value) jobs.push(loadSsh())
  Promise.all(jobs)
    .catch((e) => ElMessage.error(errMsg(e)))
    .finally(() => (loading.value = false))
}

function search() {
  appliedKind.value = q.kind
  longPage.current = 1
  sshPage.current = 1
  load()
}

function firstLong() {
  longPage.current = 1
  load()
}

function firstSsh() {
  sshPage.current = 1
  load()
}

function loadMachines() {
  if (props.clientId) return
  api
    .get<ClientView[] | null>('/clients')
    .then((r) => (machines.value = r ?? []))
    .catch((e) => ElMessage.error(errMsg(e)))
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

function procTip(p: EgressProc): string {
  return p.cmdline || p.name
}

function detail(row: EgressEventRow): string {
  if (row.kind === 'ssh_brute_force') return `窗口内 ${row.count} 次`
  return fmtDuration(row.duration)
}

onMounted(() => {
  loadMachines()
  load()
})
</script>

<template>
  <div v-loading="loading">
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
      v-if="clientId && summary"
      type="info"
      :closable="false"
      :title="`最近 ${summary.interval_secs} 秒出站：新建 TCP ${summary.new_tcp}，新建 UDP ${summary.new_udp}，当前已建立 ${summary.established}（${fmtTime(summary.reported_at)}）`"
      style="margin-bottom: 12px"
    />
    <el-table
      v-if="clientId && summary?.by_dport?.length"
      :data="summary.by_dport"
      size="small"
      style="margin-bottom: 12px"
    >
      <el-table-column label="目的端口" prop="dport" width="100" />
      <el-table-column label="新建 TCP" prop="new_tcp" width="100" />
      <el-table-column label="新建 UDP" prop="new_udp" width="100" />
      <el-table-column label="已建立" prop="established" width="100" />
    </el-table>
    <el-alert
      v-if="clientId && dropped > 0"
      type="warning"
      :closable="false"
      :title="`最近一个上报周期有 ${dropped} 条告警因本地日志已满被淘汰（${fmtTime(droppedAt)}）`"
      style="margin-bottom: 12px"
    />
    <p class="pg-muted pg-egress-note">只记录告警，不阻断出站流量。长连接按同一台机器的同一目的 IP 和端口合并，时长相加。客户端重启后未上报的告警会丢失。</p>
    <div class="pg-egress-bar">
      <el-select v-if="showMachine" v-model="machineId" placeholder="全部机器" clearable filterable style="width: 200px">
        <el-option v-for="c in machines" :key="c.client_id" :label="clientLabel(c)" :value="c.client_id" />
      </el-select>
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

    <section v-if="showLong">
      <h3 v-if="showBoth" class="pg-egress-heading">长连接</h3>
      <el-table :data="groups" size="small" empty-text="暂无长连接">
        <el-table-column label="最近告警" width="170">
          <template #default="{ row }: { row: LongConnGroup }">{{ fmtTime(row.ts) }}</template>
        </el-table-column>
        <el-table-column v-if="showMachine" label="机器" min-width="180">
          <template #default="{ row }: { row: LongConnGroup }">
            <router-link :to="clientHref(row.client_id)">{{ clientLabel(row) }}</router-link>
            <div class="pg-mono pg-muted">{{ row.client_ip || '-' }}</div>
          </template>
        </el-table-column>
        <el-table-column label="目的地址" min-width="140">
          <template #default="{ row }: { row: LongConnGroup }"><span class="pg-mono">{{ row.dst }}</span></template>
        </el-table-column>
        <el-table-column label="端口" width="80" prop="dport" />
        <el-table-column label="发起进程" min-width="160">
          <template #default="{ row }: { row: LongConnGroup }">
            <span v-if="!row.procs?.length" class="pg-muted">—</span>
            <div v-else class="pg-initiators">
              <div v-for="(p, i) in row.procs" :key="i" class="pg-initiator">
                <el-tooltip :content="procTip(p)" placement="top">
                  <span class="pg-mono">{{ p.name }} ({{ p.pid }})</span>
                </el-tooltip>
                <el-tag v-if="p.container" size="small">{{ p.container }}</el-tag>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="累积时长" min-width="120">
          <template #default="{ row }: { row: LongConnGroup }">{{ fmtDuration(row.duration) }}</template>
        </el-table-column>
        <el-table-column label="次数" width="80" prop="count" />
      </el-table>
      <el-pagination
        v-model:current-page="longPage.current"
        v-model:page-size="longPage.size"
        :total="longPage.total"
        :page-sizes="[50, 100, 200]"
        layout="total, sizes, prev, pager, next"
        style="margin-top: 12px; justify-content: flex-end"
        @current-change="load"
        @size-change="firstLong"
      />
    </section>

    <section v-if="showSsh" :class="{ 'pg-egress-ssh': showBoth }">
      <h3 v-if="showBoth" class="pg-egress-heading">SSH 爆破</h3>
      <el-table :data="events" size="small" empty-text="暂无 SSH 爆破">
        <el-table-column label="告警时间" width="170">
          <template #default="{ row }: { row: EgressEventRow }">{{ fmtTime(row.ts) }}</template>
        </el-table-column>
        <el-table-column v-if="showMachine" label="机器" min-width="180">
          <template #default="{ row }: { row: EgressEventRow }">
            <router-link v-if="row.client_id" :to="clientHref(row.client_id)">{{ clientLabel(row) }}</router-link>
            <div class="pg-mono pg-muted">{{ row.client_ip || '-' }}</div>
          </template>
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
        v-model:current-page="sshPage.current"
        v-model:page-size="sshPage.size"
        :total="sshPage.total"
        :page-sizes="[50, 100, 200]"
        layout="total, sizes, prev, pager, next"
        style="margin-top: 12px; justify-content: flex-end"
        @current-change="load"
        @size-change="firstSsh"
      />
    </section>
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
.pg-egress-heading {
  margin: 0 0 8px;
  font-size: 14px;
  font-weight: 600;
}
.pg-egress-ssh {
  margin-top: 20px;
}
.pg-initiator {
  display: flex;
  align-items: center;
  gap: 6px;
}
</style>
