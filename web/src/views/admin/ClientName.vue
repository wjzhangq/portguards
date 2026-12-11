<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{ hostname?: string; remark?: string; stacked?: boolean }>()

const alias = computed(() => props.remark?.trim() ?? '')
const host = computed(() => props.hostname?.trim() ?? '')
const primary = computed(() => alias.value || host.value || '-')
const secondary = computed(() => (alias.value && host.value && host.value !== alias.value ? host.value : ''))
</script>

<template>
  <span class="pg-client-name" :class="{ 'is-stacked': stacked }">
    <span class="pg-client-primary">
      <span v-if="alias" class="pg-alias-mark">别名</span>
      <span>{{ primary }}</span>
    </span>
    <span v-if="secondary" class="pg-client-host pg-muted">{{ secondary }}</span>
  </span>
</template>

<style scoped>
.pg-client-name.is-stacked {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
}
.pg-client-name:not(.is-stacked) .pg-client-host {
  margin-left: 8px;
  font-size: 14px;
}
.pg-client-primary {
  color: var(--el-text-color-primary);
}
.pg-alias-mark {
  display: inline-block;
  margin-right: 6px;
  padding: 0 4px;
  border: 1px solid var(--el-color-primary-light-5);
  border-radius: 3px;
  color: var(--el-color-primary);
  font-size: 12px;
  font-weight: 400;
  line-height: 18px;
  vertical-align: 1px;
}
.pg-client-host {
  font-weight: 400;
}
.is-stacked .pg-client-host {
  font-size: 12px;
}
</style>
