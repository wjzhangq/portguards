<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { api, errMsg } from '@/api'
import type { ClientView } from '@/types'
import { clientLabel } from './clientLabel'

const router = useRouter()
const clients = ref<ClientView[]>([])
const loading = ref(false)

function issues(c: ClientView): string[] {
  const out: string[] = []
  if (c.alert) out.push(c.alert)
  if (c.sync_error) out.push(`同步失败：${c.sync_error}`)
  for (const w of c.live?.warnings ?? []) if (w) out.push(w)
  if (c.suspected_duplicates?.length) out.push(dupText(c))
  return out
}

function dupText(c: ClientView): string {
  const names = (c.suspected_duplicates ?? []).map((id) => {
    const other = clients.value.find((x) => x.client_id === id)
    return other ? clientLabel(other) : id
  })
  return `疑似同一台机器：${names.join('、')}`
}

const rows = computed(() => clients.value.filter((c) => issues(c).length > 0))

function load() {
  loading.value = true
  api
    .get<ClientView[] | null>('/clients')
    .then((r) => (clients.value = r ?? []))
    .catch((e) => ElMessage.error(errMsg(e)))
    .finally(() => (loading.value = false))
}

function open(c: ClientView) {
  router.push('/admin/clients/' + encodeURIComponent(c.client_id))
}

onMounted(load)
</script>

<template>
  <div>
    <div class="pg-status-bar">
      <el-button :loading="loading" @click="load">刷新</el-button>
    </div>
    <el-table v-loading="loading" :data="rows" size="small" empty-text="当前没有异常机器" @row-dblclick="open">
      <el-table-column label="机器" min-width="220">
        <template #default="{ row }: { row: ClientView }">
          <div>{{ clientLabel(row) }}</div>
          <div class="pg-mono pg-muted">{{ row.client_ip || '-' }}</div>
        </template>
      </el-table-column>
      <el-table-column label="问题" min-width="320">
        <template #default="{ row }: { row: ClientView }">
          <div v-for="(text, i) in issues(row)" :key="i" class="pg-status-issue">{{ text }}</div>
        </template>
      </el-table-column>
      <el-table-column label="操作" width="90">
        <template #default="{ row }: { row: ClientView }">
          <el-button link type="primary" @click="open(row)">详情</el-button>
        </template>
      </el-table-column>
    </el-table>
  </div>
</template>

<style scoped>
.pg-status-bar {
  display: flex;
  justify-content: flex-end;
  margin-bottom: 12px;
}
.pg-status-issue + .pg-status-issue {
  margin-top: 4px;
}
</style>
