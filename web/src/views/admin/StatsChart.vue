<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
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
const rangeMs = ref(ranges[1].ms)
const port = ref<number | undefined>(undefined)
const series = ref<StatsSeries[]>([])
const loading = ref(false)
const els = new Map<number, HTMLElement>()
const charts = new Map<number, echarts.ECharts>()

function setEl(p: number, el: unknown) {
  if (el instanceof HTMLElement) els.set(p, el)
  else els.delete(p)
}

function disposeAll() {
  charts.forEach((c) => c.dispose())
  charts.clear()
}

function render() {
  disposeAll()
  for (const s of series.value) {
    const el = els.get(s.port)
    if (!el) continue
    const c = echarts.init(el)
    const pts = s.points ?? []
    const line = (name: string, pick: (i: number) => number) => ({
      name,
      type: 'line' as const,
      showSymbol: false,
      data: pts.map((p, i) => [p.ts, pick(i)]),
    })
    c.setOption({
      tooltip: { trigger: 'axis' },
      legend: { top: 0 },
      grid: { left: 50, right: 20, top: 30, bottom: 30 },
      xAxis: { type: 'time' },
      yAxis: { type: 'value', name: '次/秒' },
      series: [
        line('放行', (i) => pts[i].allowed),
        line('丢弃', (i) => pts[i].dropped),
        line('黑名单', (i) => pts[i].blacklisted),
      ],
    })
    charts.set(s.port, c)
  }
}

function load() {
  loading.value = true
  const to = new Date()
  const from = new Date(to.getTime() - rangeMs.value)
  api
    .get<StatsResult>(`/clients/${encodeURIComponent(props.clientId)}/stats`, {
      port: port.value,
      from: from.toISOString(),
      to: to.toISOString(),
    })
    .then((r) => {
      series.value = (r.series ?? []).slice().sort((a, b) => a.port - b.port)
      return nextTick().then(render)
    })
    .catch((e) => ElMessage.error(errMsg(e)))
    .finally(() => (loading.value = false))
}

function onResize() {
  charts.forEach((c) => c.resize())
}

onMounted(() => {
  window.addEventListener('resize', onResize)
  load()
})
onBeforeUnmount(() => {
  window.removeEventListener('resize', onResize)
  disposeAll()
})
</script>

<template>
  <div v-loading="loading">
    <div class="pg-stats-bar">
      <el-input-number v-model="port" :min="1" :max="65535" placeholder="全部端口" controls-position="right" />
      <el-select v-model="rangeMs" style="width: 160px">
        <el-option v-for="r in ranges" :key="r.ms" :label="r.label" :value="r.ms" />
      </el-select>
      <el-button type="primary" @click="load">查询</el-button>
    </div>
    <el-empty v-if="!loading && series.length === 0" description="暂无统计数据" />
    <div v-for="s in series" :key="s.port" class="pg-stats-item">
      <div class="pg-stats-title">端口 <span class="pg-mono">{{ s.port }}</span></div>
      <div :ref="(el) => setEl(s.port, el)" class="pg-stats-chart" />
    </div>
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
  height: 260px;
  width: 100%;
}
</style>
