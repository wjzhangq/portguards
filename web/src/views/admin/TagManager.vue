<script setup lang="ts">
import { ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api, errMsg } from '@/api'
import type { TagGroup, TagValue } from '@/types'

defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [boolean]; changed: [] }>()

const groups = ref<TagGroup[]>([])
const loading = ref(false)
const newName = ref('')
const newMulti = ref(false)
const valueDraft = ref<Record<number, string>>({})
const groupNames = ref<Record<number, string>>({})
const valueNames = ref<Record<number, string>>({})

function remember(rows: TagGroup[]) {
  const names: Record<number, string> = {}
  const values: Record<number, string> = {}
  for (const g of rows) {
    names[g.id] = g.name
    for (const v of g.values ?? []) values[v.id] = v.name
  }
  groupNames.value = names
  valueNames.value = values
}

function load() {
  loading.value = true
  return api
    .get<TagGroup[] | null>('/tag-groups')
    .then((rows) => {
      groups.value = rows ?? []
      remember(groups.value)
    })
    .catch((e) => ElMessage.error(errMsg(e)))
    .finally(() => {
      loading.value = false
    })
}

function close() {
  emit('update:modelValue', false)
}

function touch() {
  emit('changed')
  return load()
}

function fail(e: unknown) {
  if (e !== 'cancel' && e !== 'close') ElMessage.error(errMsg(e))
}

function addGroup() {
  const name = newName.value.trim()
  if (!name) {
    ElMessage.warning('请填写分组名称')
    return
  }
  api
    .post('/tag-groups', { name, multi: newMulti.value })
    .then(() => {
      newName.value = ''
      newMulti.value = false
      return touch()
    })
    .catch((e) => ElMessage.error(errMsg(e)))
}

function renameGroup(g: TagGroup, name: string) {
  const next = name.trim()
  if (!next || next === g.name) return
  api
    .patch(`/tag-groups/${g.id}`, { name: next })
    .then(() => touch())
    .catch((e) => {
      ElMessage.error(errMsg(e))
      return load()
    })
}

function setMulti(g: TagGroup, multi: string | number | boolean) {
  if (!!multi === g.multi) return
  api
    .patch(`/tag-groups/${g.id}`, { multi: !!multi })
    .then(() => touch())
    .catch((e) => ElMessage.error(errMsg(e)))
}

function removeGroup(g: TagGroup) {
  ElMessageBox.confirm(`确定删除分组「${g.name}」吗？该分组下的值和分配会一并去掉。`, '删除分组', {
    type: 'warning',
    confirmButtonText: '删除',
    cancelButtonText: '取消',
  })
    .then(() => api.del(`/tag-groups/${g.id}`))
    .then(() => touch())
    .catch(fail)
}

function addValue(g: TagGroup) {
  const name = (valueDraft.value[g.id] ?? '').trim()
  if (!name) return
  api
    .post(`/tag-groups/${g.id}/values`, { name })
    .then(() => {
      valueDraft.value = { ...valueDraft.value, [g.id]: '' }
      return touch()
    })
    .catch((e) => ElMessage.error(errMsg(e)))
}

function renameValue(v: TagValue, name: string) {
  const next = name.trim()
  if (!next || next === v.name) return
  api
    .patch(`/tag-values/${v.id}`, { name: next })
    .then(() => touch())
    .catch((e) => {
      ElMessage.error(errMsg(e))
      return load()
    })
}

function removeValue(v: TagValue) {
  ElMessageBox.confirm(`确定删除「${v.name}」吗？已分配到客户端的这个值会去掉。`, '删除标签值', {
    type: 'warning',
    confirmButtonText: '删除',
    cancelButtonText: '取消',
  })
    .then(() => api.del(`/tag-values/${v.id}`))
    .then(() => touch())
    .catch(fail)
}
</script>

<template>
  <el-dialog :model-value="modelValue" title="标签" width="640px" @open="load" @close="close">
    <div v-loading="loading">
      <div class="pg-tag-create">
        <el-input v-model="newName" placeholder="新分组，例如环境" style="width: 220px" @keyup.enter="addGroup" />
        <el-checkbox v-model="newMulti">允许多选</el-checkbox>
        <el-button type="primary" @click="addGroup">添加分组</el-button>
      </div>
      <div v-for="g in groups" :key="g.id" class="pg-tag-group">
        <div class="pg-tag-group-head">
          <el-input v-model="groupNames[g.id]" size="small" style="width: 160px" @change="renameGroup(g, groupNames[g.id] ?? '')" />
          <el-switch :model-value="g.multi" active-text="允许多选" @change="(v: string | number | boolean) => setMulti(g, v)" />
          <el-button link type="danger" @click="removeGroup(g)">删除</el-button>
        </div>
        <div v-for="v in g.values ?? []" :key="v.id" class="pg-tag-value">
          <el-input v-model="valueNames[v.id]" size="small" style="width: 180px" @change="renameValue(v, valueNames[v.id] ?? '')" />
          <span class="pg-muted">{{ v.count }} 台</span>
          <el-button link type="danger" @click="removeValue(v)">删除</el-button>
        </div>
        <div class="pg-tag-value">
          <el-input
            :model-value="valueDraft[g.id] ?? ''"
            size="small"
            placeholder="新增值"
            style="width: 180px"
            @update:model-value="(v: string) => (valueDraft[g.id] = v)"
            @keyup.enter="addValue(g)"
          />
          <el-button link type="primary" @click="addValue(g)">添加</el-button>
        </div>
      </div>
    </div>
  </el-dialog>
</template>

<style scoped>
.pg-tag-create,
.pg-tag-group-head,
.pg-tag-value {
  display: flex;
  align-items: center;
  gap: 8px;
}
.pg-tag-create {
  margin-bottom: 16px;
}
.pg-tag-group {
  padding: 12px 0;
  border-top: 1px solid var(--el-border-color-lighter);
}
.pg-tag-group-head {
  margin-bottom: 8px;
}
.pg-tag-value + .pg-tag-value {
  margin-top: 6px;
}
</style>
