<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import { api, errMsg } from '@/api'
import { fmtTime } from '@/format'
import type { AuditEntry, AuditPage } from '@/types'

const route = useRoute()
const items = ref<AuditEntry[]>([])
const loading = ref(false)
const page = reactive({ current: 1, size: 50, total: 0 })
const filters = reactive({
  actor: '',
  client_id: typeof route.query.client_id === 'string' ? route.query.client_id : '',
  action: '',
  range: null as [Date, Date] | null,
})

const actions = [
  'user_add',
  'role_change',
  'user_delete',
  'client_registered',
  'client_approve',
  'client_reject',
  'client_revoke',
  'client_mac_bound',
  'identity_changed',
  // client tokens were removed; kept so older audit entries stay searchable
  'client_token_create',
  'client_token_revoked',
  'api_token_create',
  'api_token_revoke',
  'api_token_enabled',
  'api_token_disabled',
  'client_update',
  'client_delete',
  'set_mode',
  'set_mac_only',
  'list_add',
  'list_rm',
  'sample_enable',
  'sample_disable',
  'sample_rate',
  'sample_clear',
  'policy_update',
  'sync',
  'op',
  'login',
  'api_call',
  'ip_conflict',
  'machine_changed',
  'self_service_apply',
  'self_service_revoke',
  'self_service_renew',
  'self_service_expire',
  'self_service_removed',
]

function load() {
  loading.value = true
  api
    .get<AuditPage>('/audit', {
      actor: filters.actor.trim(),
      client_id: filters.client_id.trim(),
      action: filters.action,
      from: filters.range?.[0]?.toISOString(),
      to: filters.range?.[1]?.toISOString(),
      limit: page.size,
      offset: (page.current - 1) * page.size,
    })
    .then((r) => {
      items.value = r.items ?? []
      page.total = r.total
    })
    .catch((e) => ElMessage.error(errMsg(e)))
    .finally(() => (loading.value = false))
}

function search() {
  page.current = 1
  load()
}

function detailText(d: unknown): string {
  if (d === null || d === undefined || d === '') return '-'
  return typeof d === 'string' ? d : JSON.stringify(d)
}

onMounted(load)
</script>

<template>
  <div class="pg-page">
    <el-card shadow="never">
      <div class="pg-toolbar">
        <h2>审计日志</h2>
        <el-button :loading="loading" @click="load">刷新</el-button>
      </div>
      <div class="pg-audit-bar">
        <el-input v-model="filters.actor" placeholder="操作人" clearable style="width: 160px" />
        <el-input v-model="filters.client_id" placeholder="客户端 ID" clearable style="width: 220px" />
        <el-select
          v-model="filters.action"
          placeholder="操作类型"
          clearable
          filterable
          allow-create
          style="width: 200px"
        >
          <el-option v-for="a in actions" :key="a" :label="a" :value="a" />
        </el-select>
        <el-date-picker
          v-model="filters.range"
          type="datetimerange"
          start-placeholder="开始时间"
          end-placeholder="结束时间"
        />
        <el-button type="primary" @click="search">查询</el-button>
      </div>
      <el-table v-loading="loading" :data="items" size="small" style="width: 100%">
        <el-table-column label="时间" width="170">
          <template #default="{ row }: { row: AuditEntry }">{{ fmtTime(row.ts) }}</template>
        </el-table-column>
        <el-table-column label="操作人" prop="actor" width="120" />
        <el-table-column label="客户端" width="200">
          <template #default="{ row }: { row: AuditEntry }">
            <router-link v-if="row.client_id" :to="'/admin/clients/' + encodeURIComponent(row.client_id)" class="pg-mono">
              {{ row.client_id }}
            </router-link>
            <span v-else class="pg-muted">-</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="170">
          <template #default="{ row }: { row: AuditEntry }"><span class="pg-mono">{{ row.action }}</span></template>
        </el-table-column>
        <el-table-column label="结果" width="80">
          <template #default="{ row }: { row: AuditEntry }">
            <el-tag size="small" :type="row.ok ? 'success' : 'danger'">{{ row.ok ? '成功' : '失败' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="详情" min-width="300">
          <template #default="{ row }: { row: AuditEntry }">
            <span class="pg-mono pg-audit-detail">{{ detailText(row.detail) }}</span>
          </template>
        </el-table-column>
      </el-table>
      <el-pagination
        v-model:current-page="page.current"
        v-model:page-size="page.size"
        :total="page.total"
        :page-sizes="[20, 50, 100, 200]"
        layout="total, sizes, prev, pager, next, jumper"
        style="margin-top: 12px; justify-content: flex-end"
        @size-change="search"
        @current-change="load"
      />
    </el-card>
  </div>
</template>

<style scoped>
.pg-audit-bar {
  display: flex;
  gap: 8px;
  margin-bottom: 12px;
  flex-wrap: wrap;
}
.pg-audit-detail {
  font-size: 12px;
  word-break: break-all;
  color: var(--el-text-color-secondary);
}
</style>
