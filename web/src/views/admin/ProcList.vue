<script setup lang="ts">
import { computed, ref } from 'vue'
import type { ProcRow } from '@/types'
import { groupProcs } from './procs'

const props = defineProps<{ procs?: ProcRow[] | null }>()
const open = ref<Record<string, boolean>>({})
const groups = computed(() => groupProcs(props.procs))

function toggle(name: string) {
  open.value = { ...open.value, [name]: !open.value[name] }
}

function pidLabel(name: string, count: number, expanded: boolean): string {
  return expanded ? `收起 ${name} 的 ${count} 个 PID` : `展开 ${name} 的 ${count} 个 PID`
}
</script>

<template>
  <div v-if="groups.length" class="pg-procs">
    <div v-for="g in groups" :key="g.name" class="pg-proc">
      <div v-if="g.count === 1" class="pg-proc-head">
        <el-tooltip :content="g.procs[0].cmdline || g.name" placement="top">
          <span class="pg-mono">{{ g.name }} ({{ g.procs[0].pid }})</span>
        </el-tooltip>
        <el-tag v-if="g.showContainer" size="small">{{ g.container }}</el-tag>
        <el-tag v-if="g.showProxy" size="small" type="info">代理</el-tag>
      </div>
      <template v-else>
        <div class="pg-proc-head">
          <button
            type="button"
            class="pg-pid-toggle"
            :aria-expanded="!!open[g.name]"
            :aria-label="pidLabel(g.name, g.count, !!open[g.name])"
            @click.stop="toggle(g.name)"
            @dblclick.stop
          >
            <span class="pg-mono">{{ g.name }}</span>
            <span class="pg-count">×{{ g.count }}</span>
          </button>
          <el-tag v-if="g.showContainer" size="small">{{ g.container }}</el-tag>
          <el-tag v-if="g.showProxy" size="small" type="info">代理</el-tag>
        </div>
        <div v-if="open[g.name]" class="pg-pids">
          <el-tooltip v-for="p in g.procs" :key="`${p.proto}-${p.pid}`" :content="p.cmdline || p.name" placement="top">
            <span class="pg-pid">
              <span class="pg-mono">{{ p.pid }}</span>
              <span v-if="g.mixedProto" class="pg-muted">{{ p.proto }}</span>
              <span v-if="p.cmdline" class="pg-cmdline">{{ p.cmdline }}</span>
              <el-tag v-if="g.mixedContainer && p.container" size="small">{{ p.container }}</el-tag>
              <el-tag v-if="g.mixedProxy && p.via_proxy" size="small" type="info">代理</el-tag>
            </span>
          </el-tooltip>
        </div>
      </template>
    </div>
  </div>
  <span v-else class="pg-muted">—</span>
</template>

<style scoped>
.pg-procs {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.pg-proc-head {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
}
.pg-pid-toggle {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 0;
  border: none;
  background: none;
  color: var(--el-color-primary);
  font: inherit;
  cursor: pointer;
}
.pg-pid-toggle:focus-visible {
  outline: 2px solid var(--el-color-primary);
  outline-offset: 2px;
}
.pg-count {
  font-variant-numeric: tabular-nums;
}
.pg-pids {
  display: flex;
  flex-direction: column;
  gap: 2px;
  margin: 2px 0 2px 12px;
}
.pg-pid {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  max-width: 100%;
  font-size: 12px;
}
.pg-cmdline {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 280px;
  color: var(--el-text-color-secondary);
}
</style>
