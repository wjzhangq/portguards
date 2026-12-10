<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { api, errMsg } from '@/api'
import { fmtTime } from '@/format'
import type { ClientView } from '@/types'
import { syncText, syncType } from './labels'

const router = useRouter()
const clients = ref<ClientView[]>([])
const loading = ref(false)
const keyword = ref('')

const filtered = computed(() => {
  const k = keyword.value.trim().toLowerCase()
  if (!k) return clients.value
  return clients.value.filter((c) =>
    [c.client_id, c.client_ip, c.hostname, c.remark, c.machine_id].some((v) => (v ?? '').toLowerCase().includes(k)),
  )
})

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

function dupNames(c: ClientView): string {
  return (c.suspected_duplicates ?? [])
    .map((id) => clients.value.find((x) => x.client_id === id)?.client_ip ?? id)
    .join(', ')
}

onMounted(load)
</script>

<template>
  <div class="pg-page">
    <el-card shadow="never">
      <div class="pg-toolbar">
        <h2>客户端列表</h2>
        <div style="display: flex; gap: 8px">
          <el-input v-model="keyword" placeholder="搜索 IP / 主机名 / 备注" clearable style="width: 240px" />
          <el-button :loading="loading" @click="load">刷新</el-button>
        </div>
      </div>
      <el-table v-loading="loading" :data="filtered" row-key="client_id" style="width: 100%" @row-dblclick="open">
        <el-table-column label="客户端" min-width="200">
          <template #default="{ row }: { row: ClientView }">
            <div class="pg-mono">{{ row.client_ip }}</div>
            <div class="pg-muted">{{ row.hostname || '-' }}</div>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="200">
          <template #default="{ row }: { row: ClientView }">
            <el-tag size="small" :type="row.online ? 'success' : 'info'" effect="plain">
              {{ row.online ? '在线' : '离线' }}
            </el-tag>
            <el-tag size="small" :type="syncType[row.sync_state]" style="margin-left: 4px">
              {{ syncText[row.sync_state] }}
            </el-tag>
            <el-tag v-if="row.alert" size="small" type="danger" style="margin-left: 4px">告警</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="机器" min-width="220">
          <template #default="{ row }: { row: ClientView }">
            <div class="pg-mono pg-muted" style="font-size: 12px">{{ row.machine_id }}</div>
            <el-tooltip v-if="row.suspected_duplicates?.length" :content="'同 machine_id：' + dupNames(row)">
              <el-tag size="small" type="warning" effect="plain">疑似同一台机器</el-tag>
            </el-tooltip>
          </template>
        </el-table-column>
        <el-table-column label="Token" width="130" prop="token_name" />
        <el-table-column label="版本" width="100" prop="agent_version" />
        <el-table-column label="最后在线" width="170">
          <template #default="{ row }: { row: ClientView }">{{ fmtTime(row.last_seen_at) }}</template>
        </el-table-column>
        <el-table-column label="备注" min-width="160">
          <template #default="{ row }: { row: ClientView }">
            <span class="pg-muted">{{ row.remark || '-' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="80" fixed="right">
          <template #default="{ row }: { row: ClientView }">
            <el-button link type="primary" @click="open(row)">详情</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>
  </div>
</template>
