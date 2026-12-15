<script setup lang="ts">
import { ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { api, errMsg } from '@/api'
import type { ClientTag, TagGroup, TagValue } from '@/types'

const props = defineProps<{ clientId: string; tags: ClientTag[] | null }>()
const emit = defineEmits<{ saved: [] }>()

const groups = ref<TagGroup[]>([])
const draft = ref<Record<number, number[]>>({})
const saving = ref(false)

type Raw = Array<number | string> | number | string | null | undefined

function loadGroups() {
  return api
    .get<TagGroup[] | null>('/tag-groups')
    .then((rows) => {
      groups.value = rows ?? []
      sync()
    })
    .catch((e) => ElMessage.error(errMsg(e)))
}

function sync() {
  const next: Record<number, number[]> = {}
  for (const g of groups.value) next[g.id] = []
  for (const t of props.tags ?? []) {
    next[t.group_id] = [...(next[t.group_id] ?? []), t.value_id]
  }
  draft.value = next
}

function one(id: number): number | undefined {
  return draft.value[id]?.[0]
}

function many(id: number): number[] {
  return draft.value[id] ?? []
}

function normalize(raw: Raw): Array<number | string> {
  if (raw == null || raw === '') return []
  return Array.isArray(raw) ? raw : [raw]
}

function appendID(group: TagGroup, ids: number[], item: number | string): Promise<number[]> {
  if (typeof item === 'number') return Promise.resolve(ids.concat(item))
  const name = item.trim()
  if (!name) return Promise.resolve(ids)
  return api.post<TagValue>(`/tag-groups/${group.id}/values`, { name }).then((created) => {
    group.values = [...(group.values ?? []), created]
    return ids.concat(created.id)
  })
}

function resolveIDs(group: TagGroup, items: Array<number | string>): Promise<number[]> {
  return items.reduce((prev, item) => prev.then((ids) => appendID(group, ids, item)), Promise.resolve<number[]>([]))
}

function save(group: TagGroup, ids: number[]) {
  const limited = group.multi ? ids : ids.slice(0, 1)
  draft.value = { ...draft.value, [group.id]: limited }
  const all = Object.values(draft.value).flat()
  return api.put(`/clients/${encodeURIComponent(props.clientId)}/tags`, { value_ids: all }).then(() => emit('saved'))
}

function onPick(group: TagGroup, raw: Raw) {
  if (saving.value) return
  saving.value = true
  resolveIDs(group, normalize(raw))
    .then((ids) => save(group, ids))
    .catch((e) => {
      ElMessage.error(errMsg(e))
      sync()
    })
    .finally(() => {
      saving.value = false
    })
}

watch(() => props.tags, sync)
watch(() => props.clientId, () => {
  loadGroups()
})
loadGroups()
</script>

<template>
  <div class="pg-tag-assign">
    <div v-for="g in groups" :key="g.id" class="pg-tag-assign-row">
      <span class="pg-tag-label">{{ g.name }}</span>
      <el-select
        v-if="!g.multi"
        :model-value="one(g.id)"
        filterable
        allow-create
        clearable
        default-first-option
        placeholder="选择或输入"
        style="width: 240px"
        :disabled="saving"
        @change="(v: number | string | null) => onPick(g, v)"
      >
        <el-option v-for="v in g.values ?? []" :key="v.id" :label="v.name" :value="v.id" />
      </el-select>
      <el-select
        v-else
        :model-value="many(g.id)"
        multiple
        filterable
        allow-create
        default-first-option
        placeholder="选择或输入"
        style="width: 320px"
        :disabled="saving"
        @change="(v: Array<number | string>) => onPick(g, v)"
      >
        <el-option v-for="v in g.values ?? []" :key="v.id" :label="v.name" :value="v.id" />
      </el-select>
    </div>
  </div>
</template>

<style scoped>
.pg-tag-assign {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.pg-tag-assign-row {
  display: flex;
  align-items: center;
  gap: 8px;
}
.pg-tag-label {
  min-width: 4em;
  color: var(--el-text-color-secondary);
}
</style>
