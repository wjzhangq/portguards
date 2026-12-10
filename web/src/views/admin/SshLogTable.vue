<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { api, errMsg } from '@/api'
import { fmtTime } from '@/format'
import type { SshEvent, SshEventsPage } from '@/types'

const props = defineProps<{ clientId: string; approved: boolean; auditUnavailable: string }>()

const rows = ref<SshEvent[]>([])
const loading = ref(false)
const dropped = ref(0)
const q = reactive({
  result: '' as '' | 'success' | 'failure',
  user: '',
  src_ip: '',
  range: null as [Date, Date] | null,
})
const page = reactive({ current: 1, size: 50, total: 0 })

const methodText: Record<string, string> = {
  password: '密码',
  publickey: '公钥',
  'keyboard-interactive': '键盘交互',
  'gssapi-with-mic': 'GSSAPI',
  none: '无',
  unknown: '未知',
}
const reasonText: Record<string, string> = {
  invalid_user: '用户不存在',
  bad_password: '密码错误',
  bad_key: '密钥错误',
  other: '其他',
}

function load() {
  loading.value = true
  api
    .get<SshEventsPage>(`/clients/${encodeURIComponent(props.clientId)}/ssh-events`, {
      result: q.result,
      user: q.user.trim(),
      src_ip: q.src_ip.trim(),
      from: q.range?.[0].toISOString(),
      to: q.range?.[1].toISOString(),
      limit: page.size,
      offset: (page.current - 1) * page.size,
    })
    .then((r) => {
      rows.value = r.events ?? []
      page.total = r.total
      dropped.value = r.dropped
    })
    .catch((e) => ElMessage.error(errMsg(e)))
    .finally(() => (loading.value = false))
}

function search() {
  page.current = 1
  load()
}

function shortKey(k: string): string {
  return k.length > 20 ? k.slice(0, 20) + '…' : k
}

onMounted(load)
</script>

<template>
  <div>
    <el-alert
      v-if="!approved"
      type="info"
      :closable="false"
      title="客户端未批准时 SSH 登录事件只保存在客户端本地，批准后自动补传。"
      style="margin-bottom: 12px"
    />
    <el-alert
      v-if="auditUnavailable"
      type="warning"
      :closable="false"
      :title="`客户端无法采集 SSH 登录：${auditUnavailable}`"
      style="margin-bottom: 12px"
    />
    <el-alert
      v-if="dropped > 0"
      type="warning"
      :closable="false"
      :title="`有 ${dropped} 条事件因客户端本地超限被丢弃`"
      style="margin-bottom: 12px"
    />
    <div class="pg-ssh-bar">
      <el-select v-model="q.result" placeholder="全部结果" clearable style="width: 120px">
        <el-option label="成功" value="success" />
        <el-option label="失败" value="failure" />
      </el-select>
      <el-input v-model="q.user" placeholder="用户" clearable style="width: 140px" @keyup.enter="search" />
      <el-input v-model="q.src_ip" placeholder="来源 IP" clearable style="width: 160px" @keyup.enter="search" />
      <el-date-picker
        v-model="q.range"
        type="datetimerange"
        start-placeholder="开始时间"
        end-placeholder="结束时间"
        style="max-width: 360px"
      />
      <el-button type="primary" @click="search">查询</el-button>
    </div>
    <el-table v-loading="loading" :data="rows" size="small" empty-text="暂无 SSH 登录记录">
      <el-table-column label="时间" width="170">
        <template #default="{ row }: { row: SshEvent }">{{ fmtTime(row.at) }}</template>
      </el-table-column>
      <el-table-column label="结果" width="80">
        <template #default="{ row }: { row: SshEvent }">
          <el-tag size="small" :type="row.result === 'success' ? 'success' : 'danger'" effect="plain">
            {{ row.result === 'success' ? '成功' : '失败' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="用户" min-width="110">
        <template #default="{ row }: { row: SshEvent }"><span class="pg-mono">{{ row.user || '-' }}</span></template>
      </el-table-column>
      <el-table-column label="来源" min-width="170">
        <template #default="{ row }: { row: SshEvent }">
          <span class="pg-mono">{{ row.src_ip }}:{{ row.src_port }}</span>
        </template>
      </el-table-column>
      <el-table-column label="认证方式" width="100">
        <template #default="{ row }: { row: SshEvent }">{{ methodText[row.method] ?? row.method }}</template>
      </el-table-column>
      <el-table-column label="失败原因" width="110">
        <template #default="{ row }: { row: SshEvent }">{{ row.reason ? (reasonText[row.reason] ?? row.reason) : '-' }}</template>
      </el-table-column>
      <el-table-column label="密钥指纹" min-width="180">
        <template #default="{ row }: { row: SshEvent }">
          <el-tooltip v-if="row.key_fingerprint" :content="row.key_fingerprint" placement="top">
            <span class="pg-mono">{{ shortKey(row.key_fingerprint) }}</span>
          </el-tooltip>
          <span v-else>-</span>
        </template>
      </el-table-column>
      <el-table-column label="sshd PID" width="90" prop="sshd_pid" />
    </el-table>
    <el-pagination
      v-model:current-page="page.current"
      v-model:page-size="page.size"
      :total="page.total"
      :page-sizes="[50, 100, 200]"
      layout="total, sizes, prev, pager, next"
      style="margin-top: 12px; justify-content: flex-end"
      @current-change="load"
      @size-change="search"
    />
  </div>
</template>

<style scoped>
.pg-ssh-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 12px;
}
</style>
