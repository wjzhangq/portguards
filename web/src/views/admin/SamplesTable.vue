<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { api, ApiError, errMsg } from '@/api'
import { fmtTime } from '@/format'
import type { SampleRow, SamplesResult } from '@/types'

const props = defineProps<{ clientId: string; online: boolean }>()

const rows = ref<SampleRow[]>([])
const loading = ref(false)
const q = reactive({ port: undefined as number | undefined, sort: 'count' as 'count' | 'last_seen' })
const page = reactive({ current: 1, size: 50, total: 0 })

function load() {
  if (!props.online) return
  loading.value = true
  api
    .get<SamplesResult | null>(`/clients/${encodeURIComponent(props.clientId)}/samples`, {
      port: q.port,
      sort: q.sort,
      limit: page.size,
      offset: (page.current - 1) * page.size,
    })
    .then((r) => {
      rows.value = r?.samples ?? []
      page.total = r?.total ?? 0
    })
    .catch((e) => {
      if (e instanceof ApiError && e.status === 503) ElMessage.warning('客户端不在线，无法查询采样')
      else ElMessage.error(errMsg(e))
    })
    .finally(() => (loading.value = false))
}

function search() {
  page.current = 1
  load()
}

onMounted(load)
</script>

<template>
  <div>
    <el-alert v-if="!online" type="info" :closable="false" title="采样数据只保存在客户端内存中，客户端离线时无法查询。" />
    <template v-else>
      <div class="pg-samples-bar">
        <el-input-number v-model="q.port" :min="1" :max="65535" placeholder="全部端口" controls-position="right" />
        <el-radio-group v-model="q.sort" @change="search">
          <el-radio-button value="count">按次数</el-radio-button>
          <el-radio-button value="last_seen">按最近出现</el-radio-button>
        </el-radio-group>
        <el-button type="primary" @click="search">查询</el-button>
      </div>
      <el-table v-loading="loading" :data="rows" size="small" empty-text="暂无采样">
        <el-table-column label="端口" prop="port" width="80" />
        <el-table-column label="来源 IP" min-width="140">
          <template #default="{ row }: { row: SampleRow }"><span class="pg-mono">{{ row.ip }}</span></template>
        </el-table-column>
        <el-table-column label="MAC" min-width="150">
          <template #default="{ row }: { row: SampleRow }"><span class="pg-mono">{{ row.mac || '-' }}</span></template>
        </el-table-column>
        <el-table-column label="次数" prop="count" width="90" />
        <el-table-column label="黑名单" width="80">
          <template #default="{ row }: { row: SampleRow }">
            <el-tag v-if="row.blacklisted" size="small" type="danger">是</el-tag>
            <span v-else class="pg-muted">否</span>
          </template>
        </el-table-column>
        <el-table-column label="首次出现" width="170">
          <template #default="{ row }: { row: SampleRow }">{{ fmtTime(row.first_seen) }}</template>
        </el-table-column>
        <el-table-column label="最近出现" width="170">
          <template #default="{ row }: { row: SampleRow }">{{ fmtTime(row.last_seen) }}</template>
        </el-table-column>
      </el-table>
      <el-pagination
        v-model:current-page="page.current"
        v-model:page-size="page.size"
        :total="page.total"
        :page-sizes="[20, 50, 100, 500]"
        layout="total, sizes, prev, pager, next"
        style="margin-top: 12px; justify-content: flex-end"
        @size-change="search"
        @current-change="load"
      />
    </template>
  </div>
</template>

<style scoped>
.pg-samples-bar {
  display: flex;
  gap: 8px;
  margin-bottom: 12px;
  flex-wrap: wrap;
}
</style>
