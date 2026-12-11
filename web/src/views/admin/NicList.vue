<script setup lang="ts">
import { computed, ref } from 'vue'
import { foldedPhrase, splitNics, type NicView } from './nics'

const props = defineProps<{ interfaces: unknown; detailed?: boolean }>()
const open = ref(false)
const parts = computed(() => splitNics(props.interfaces))
const phrase = computed(() => (parts.value.folded.length ? foldedPhrase(parts.value.folded) : ''))

function ips(nic: NicView): string {
  return nic.ips.join(', ')
}
</script>

<template>
  <div class="pg-nics">
    <span v-if="!parts.shown.length && !parts.folded.length" class="pg-muted">-</span>
    <div v-for="nic in parts.shown" :key="nic.key" class="pg-nic">
      <span class="pg-mono">{{ nic.name }}</span>
      <span v-if="nic.bridge" class="pg-bridge">bridge</span>
      <span class="pg-mono">{{ ips(nic) }}</span>
      <span v-if="detailed && nic.mac" class="pg-muted">{{ nic.mac }}</span>
    </div>
    <template v-if="parts.folded.length">
      <div v-if="open">
        <div v-for="nic in parts.folded" :key="nic.key" class="pg-nic pg-nic-folded">
          <span class="pg-mono">{{ nic.name }}</span>
          <span v-if="nic.bridge" class="pg-bridge">bridge</span>
          <span v-if="nic.docker" class="pg-docker">docker</span>
          <span v-if="nic.ips.length" class="pg-mono">{{ ips(nic) }}</span>
          <span v-else class="pg-muted">无 IP</span>
          <span v-if="detailed && nic.mac" class="pg-muted">{{ nic.mac }}</span>
        </div>
      </div>
      <button type="button" class="pg-fold" :aria-expanded="open" @click.stop="open = !open" @dblclick.stop>
        {{ open ? `收起 ${phrase}` : `还有 ${phrase}` }}
      </button>
    </template>
  </div>
</template>

<style scoped>
.pg-nics {
  margin-top: 2px;
}
.pg-nic {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 6px;
  font-size: 12px;
  line-height: 1.6;
}
.pg-nic-folded {
  color: var(--el-text-color-secondary);
}
.pg-bridge,
.pg-docker {
  display: inline-block;
  padding: 0 4px;
  border: 1px solid var(--el-color-warning);
  border-radius: 3px;
  color: var(--el-color-warning-dark-2);
  font-size: 11px;
  line-height: 16px;
}
.pg-docker {
  border-color: var(--el-border-color);
  color: var(--el-text-color-secondary);
}
.pg-fold {
  margin-top: 2px;
  padding: 0;
  border: none;
  background: none;
  color: var(--el-color-primary);
  font: inherit;
  font-size: 12px;
  line-height: 1.6;
  cursor: pointer;
}
.pg-fold:focus-visible {
  outline: 2px solid var(--el-color-primary);
  outline-offset: 2px;
}
</style>
