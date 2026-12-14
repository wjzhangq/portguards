<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import * as echarts from 'echarts/core'
import { LineChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { api, errMsg } from '@/api'
import type { StatsResult, StatsSeries } from '@/types'

echarts.use([LineChart, GridComponent, LegendComponent, TooltipComponent, CanvasRenderer])

const props = defineProps<{ clientId: string }>()

const ranges = [
  { label: '最近 1 小时', ms: 3600e3 },
  { label: '最近 24 小时', ms: 24 * 3600e3 },
  { label: '最近 7 天', ms: 7 * 24 * 3600e3 },
]
const allPorts = 0
const rangeMs = ref(ranges[1].ms)
const picked = ref(-1)
const series = ref<StatsSeries[]>([])
const loading = ref(false)
const root = ref<HTMLElement | null>(null)
const els = new Map<number, HTMLElement>()
const charts = new Map<number, echarts.ECharts>()
let observer: ResizeObserver | undefined

const shown = computed(() => {
  if (picked.value === allPorts) return series.value
  const hit = series.value.find((s) => s.port === picked.value)
  return hit ? [hit] : []
})

const charted = computed(() => shown.value.filter((s) => (s.points?.length ?? 0) > 0))
const quiet = computed(() => shown.value.filter((s) => (s.points?.length ?? 0) === 0))

function setEl(p: number, el: unknown) {
  if (el instanceof HTMLElement) els.set(p, el)
  else els.delete(p)
}

function disposeAll() {
  charts.forEach((c) => c.dispose())
  charts.clear()
}

function option(s: StatsSeries) {
  const pts = s.points ?? []
  const line = (name: string, pick: (i: number) => number) => ({
    name,
    type: 'line' as const,
    showSymbol: false,
    data: pts.map((p, i) => [p.ts, pick(i)]),
  })
  return {
    tooltip: { trigger: 'axis' },
    legend: { top: 0 },
    grid: { left: 50, right: 20, top: 30, bottom: 30 },
    xAxis: { type: 'time' },
    yAxis: { type: 'value', name: '次/秒' },
    series: [line('放行', (i) => pts[i].allowed), line('丢弃', (i) => pts[i].dropped), line('黑名单', (i) => pts[i].blacklisted)],
  }
}

function paint(reset = false) {
  if (reset) disposeAll()
  for (const [port, chart] of charts) {
    if (!charted.value.some((s) => s.port === port)) {
      chart.dispose()
      charts.delete(port)
    }
  }
  for (const s of charted.value) {
    const el = els.get(s.port)
    if (!el || el.clientWidth === 0) continue
    let chart = charts.get(s.port)
    if (!chart) {
      chart = echarts.init(el)
      charts.set(s.port, chart)
    }
    chart.setOption(option(s), true)
  }
}

function accessMs(s: StatsSeries): number {
  const n = s.last_access ? Date.parse(s.last_access) : 0
  return Number.isNaN(n) ? 0 : n
}

function byAccess(a: StatsSeries, b: StatsSeries): number {
  return accessMs(b) - accessMs(a) || a.port - b.port
}

function choosePort() {
  if (picked.value === allPorts) return
  if (!series.value.some((s) => s.port === picked.value)) picked.value = series.value[0]?.port ?? -1
}

function load() {
  loading.value = true
  const to = new Date()
  const from = new Date(to.getTime() - rangeMs.value)
  api
    .get<StatsResult>(`/clients/${encodeURIComponent(props.clientId)}/stats`, {
      from: from.toISOString(),
      to: to.toISOString(),
    })
    .then((r) => {
      series.value = (r.series ?? []).slice().sort(byAccess)
      choosePort()
      return nextTick().then(() => paint(true))
    })
    .catch((e) => ElMessage.error(errMsg(e)))
    .finally(() => (loading.value = false))
}

function redraw() {
  nextTick().then(() => paint(true))
}

function onResize() {
  const missing = charted.value.some((s) => !charts.has(s.port))
  if (missing) paint()
  else charts.forEach((c) => c.resize())
}

onMounted(() => {
  observer = new ResizeObserver(onResize)
  if (root.value) observer.observe(root.value)
  load()
})
onBeforeUnmount(() => {
  observer?.disconnect()
  disposeAll()
})
</script>

<template>
  <div ref="root" v-loading="loading">
    <div class="pg-stats-bar">
      <el-select v-model="picked" style="width: 140px" @change="redraw">
        <el-option label="全部端口" :value="allPorts" />
        <el-option v-for="s in series" :key="s.port" :label="String(s.port)" :value="s.port" />
      </el-select>
      <el-select v-model="rangeMs" style="width: 160px">
        <el-option v-for="r in ranges" :key="r.ms" :label="r.label" :value="r.ms" />
      </el-select>
      <el-button type="primary" @click="load">查询</el-button>
    </div>
    <el-empty v-if="!loading && shown.length === 0" description="暂无统计数据" />
    <div v-for="s in charted" :key="s.port" class="pg-stats-item">
      <div class="pg-stats-title">端口 <span class="pg-mono">{{ s.port }}</span></div>
      <div :ref="(el) => setEl(s.port, el)" class="pg-stats-chart" />
    </div>
    <p v-if="quiet.length" class="pg-muted pg-stats-quiet">
      该时段无新建连接：
      <span v-for="s in quiet" :key="s.port" class="pg-mono">{{ s.port }}</span>
    </p>
  </div>
</template>

<style scoped>
.pg-stats-bar {
  display: flex;
  gap: 8px;
  margin-bottom: 12px;
  flex-wrap: wrap;
}
.pg-stats-item {
  margin-bottom: 16px;
}
.pg-stats-title {
  font-weight: 500;
  margin-bottom: 4px;
}
.pg-stats-chart {
  position: relative;
  overflow: hidden;
  height: 360px;
  width: 100%;
}
.pg-stats-quiet {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: baseline;
}
</style>
