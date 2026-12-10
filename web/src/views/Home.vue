<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api, errMsg } from '@/api'
import { fmtTime } from '@/format'
import type { Access, AddressList, SelfHome } from '@/types'
import ApplyDialog from '@/components/ApplyDialog.vue'
import AddressBook from '@/components/AddressBook.vue'

const home = ref<SelfHome | null>(null)
const loading = ref(false)
const applyOpen = ref(false)
const addresses = ref<AddressList | null>(null)
const loadingAddresses = ref(false)

async function loadAddresses() {
  loadingAddresses.value = true
  try {
    addresses.value = await api.get<AddressList>('/self/addresses')
  } catch (e) {
    ElMessage.error(errMsg(e))
  } finally {
    loadingAddresses.value = false
  }
}

async function load() {
  loading.value = true
  loadAddresses()
  try {
    home.value = await api.get<SelfHome>('/self/home')
  } catch (e) {
    ElMessage.error(errMsg(e))
  } finally {
    loading.value = false
  }
}

const statusText: Record<Access['status'], string> = { active: '已生效', pending: '待同步', failed: '失败' }
const statusType: Record<Access['status'], 'success' | 'warning' | 'danger'> = { active: 'success', pending: 'warning', failed: 'danger' }

async function revoke(a: Access) {
  try {
    await ElMessageBox.confirm(`确定撤销对 ${a.client_ip}:${a.port} 的访问？撤销后将无法访问该端口。`, '撤销访问', {
      type: 'warning',
      confirmButtonText: '撤销',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  try {
    await api.del(`/self/applications/${a.id}`)
    ElMessage.success('已撤销')
  } catch (e) {
    ElMessage.error(errMsg(e))
  }
  load()
}

onMounted(load)
</script>

<template>
  <div class="pg-page">
    <el-card shadow="never" style="margin-bottom: 16px">
      <el-descriptions :column="2" title="我的网络信息">
        <el-descriptions-item label="我的请求 IP">
          <span class="pg-mono">{{ home?.ip ?? '-' }}</span>
        </el-descriptions-item>
        <el-descriptions-item v-if="home?.mac" label="我的 MAC">
          <span class="pg-mono">{{ home.mac }}</span>
        </el-descriptions-item>
      </el-descriptions>
    </el-card>

    <el-card shadow="never">
      <div class="pg-toolbar">
        <h2>已开通的访问</h2>
        <div>
          <el-button :loading="loading" @click="load">刷新</el-button>
          <el-button type="primary" @click="applyOpen = true">申请访问</el-button>
        </div>
      </div>
      <el-table v-loading="loading" :data="home?.accesses ?? []" empty-text="还没有开通的访问，点击「申请访问」开始" style="width: 100%">
        <el-table-column label="服务器" min-width="200">
          <template #default="{ row }">
            <div class="pg-mono">{{ row.client_ip }}:{{ row.port }}</div>
            <div v-if="row.server_name" class="pg-muted">{{ row.server_name }}</div>
          </template>
        </el-table-column>
        <el-table-column label="放行对象" min-width="190">
          <template #default="{ row }">
            <el-tag size="small" :type="row.target_type === 'mac' ? 'primary' : 'info'">{{ row.target_type === 'mac' ? 'MAC' : 'IP' }}</el-tag>
            <span class="pg-mono" style="margin-left: 6px">{{ row.target_value }}</span>
          </template>
        </el-table-column>
        <el-table-column label="申请时间" width="170">
          <template #default="{ row }">{{ fmtTime(row.created_at) }}</template>
        </el-table-column>
        <el-table-column label="最近访问" width="170">
          <template #default="{ row }">{{ fmtTime(row.last_hit_at) }}</template>
        </el-table-column>
        <el-table-column label="到期时间" width="190">
          <template #default="{ row }">
            <template v-if="row.auto_renew">{{ fmtTime(row.expires_at) }}</template>
            <el-tooltip v-else content="该服务器不支持自动续期，申请不会自动到期删除" placement="top">
              <span class="pg-muted">该服务器不支持自动续期</span>
            </el-tooltip>
          </template>
        </el-table-column>
        <el-table-column label="状态" min-width="120">
          <template #default="{ row }">
            <el-tag size="small" :type="statusType[row.status as Access['status']]">{{ statusText[row.status as Access['status']] }}</el-tag>
            <div v-if="row.status_reason" class="pg-muted">{{ row.status_reason }}</div>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="90" fixed="right">
          <template #default="{ row }">
            <el-button link type="danger" @click="revoke(row)">撤销</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-card shadow="never" style="margin-top: 16px">
      <div class="pg-toolbar">
        <h2>我的地址</h2>
      </div>
      <AddressBook :list="addresses" :loading="loadingAddresses" @changed="loadAddresses" />
    </el-card>

    <ApplyDialog v-model="applyOpen" :addresses="addresses?.saved ?? []" @applied="load" />
  </div>
</template>
