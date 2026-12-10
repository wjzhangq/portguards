<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api, errMsg } from '@/api'
import { fmtTime } from '@/format'
import type { APIToken } from '@/types'

const tokens = ref<APIToken[]>([])
const loading = ref(false)
const creating = ref(false)
const newToken = ref({ name: '', expires_in: 0 })
const showTokenModal = ref(false)
const newlyCreatedToken = ref<string>('')

const expiryOptions = [
  { label: '永不过期', value: 0 },
  { label: '7 天', value: 7 * 24 * 3600 },
  { label: '30 天', value: 30 * 24 * 3600 },
  { label: '90 天', value: 90 * 24 * 3600 },
]

async function load() {
  loading.value = true
  try {
    tokens.value = (await api.get<APIToken[] | null>('/api-tokens')) ?? []
  } catch (e) {
    ElMessage.error(errMsg(e))
  } finally {
    loading.value = false
  }
}

async function create() {
  if (!newToken.value.name) {
    ElMessage.warning('请输入名称')
    return
  }
  creating.value = true
  try {
    const expiresAt = newToken.value.expires_in
      ? new Date(Date.now() + newToken.value.expires_in * 1000).toISOString()
      : null
    const result = await api.post<{ token: string }>('/api-tokens', {
      name: newToken.value.name,
      expires_at: expiresAt,
    })
    newlyCreatedToken.value = result.token
    showTokenModal.value = true
    newToken.value = { name: '', expires_in: 0 }
    load()
  } catch (e) {
    ElMessage.error(errMsg(e))
  } finally {
    creating.value = false
  }
}

async function setStatus(token: APIToken, status: 'enabled' | 'disabled' | 'revoked') {
  if (status === 'revoked') {
    try {
      await ElMessageBox.confirm(`吊销后 Token 「${token.name}」将永久失效，确定吗？`, '吊销 Token', {
        type: 'warning',
        confirmButtonText: '吊销',
        cancelButtonText: '取消',
      })
    } catch {
      return
    }
  }
  try {
    await api.post(`/api-tokens/${token.id}/status`, { status })
    ElMessage.success(`已${status === 'enabled' ? '启用' : status === 'disabled' ? '禁用' : '吊销'} Token`)
    load()
  } catch (e) {
    ElMessage.error(errMsg(e))
  }
}

const statusText: Record<APIToken['status'], string> = {
  enabled: '启用',
  disabled: '禁用',
  revoked: '吊销',
  expired: '已过期',
}
const statusType: Record<APIToken['status'], 'success' | 'info' | 'warning' | 'danger'> = {
  enabled: 'success',
  disabled: 'info',
  revoked: 'warning',
  expired: 'danger',
}

onMounted(load)
</script>

<template>
  <div class="pg-page">
    <el-card shadow="never">
      <div class="pg-toolbar">
        <h2>API Token</h2>
        <div>
          <el-button :loading="loading" @click="load">刷新</el-button>
        </div>
      </div>

      <div style="margin-bottom: 16px; padding: 16px; background: var(--el-fill-color-lighter); border-radius: 4px">
        <el-input v-model="newToken.name" placeholder="Token 名称" style="width: 200px; margin-right: 8px" />
        <el-select
          v-model="newToken.expires_in"
          placeholder="过期时间"
          style="width: 150px; margin-right: 8px"
        >
          <el-option
            v-for="opt in expiryOptions"
            :key="opt.value"
            :label="opt.label"
            :value="opt.value"
          />
        </el-select>
        <el-button :loading="creating" type="primary" @click="create">创建 Token</el-button>
      </div>

      <el-table v-loading="loading" :data="tokens" style="width: 100%">
        <el-table-column label="名称" min-width="150">
          <template #default="{ row }">{{ row.name }}</template>
        </el-table-column>
        <el-table-column label="所属用户" width="120">
          <template #default="{ row }">{{ row.itcode }}</template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }: { row: APIToken }">
            <el-tag size="small" :type="statusType[row.status]" effect="plain">{{ statusText[row.status] }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="过期时间" width="170">
          <template #default="{ row }">
            <template v-if="row.expires_at">{{ fmtTime(row.expires_at) }}</template>
            <span v-else class="pg-muted">永不过期</span>
          </template>
        </el-table-column>
        <el-table-column label="创建时间" width="170">
          <template #default="{ row }">{{ fmtTime(row.created_at) }}</template>
        </el-table-column>
        <el-table-column label="最后使用" width="170">
          <template #default="{ row }">{{ fmtTime(row.last_used_at) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="250" fixed="right">
          <template #default="{ row }">
            <el-button
              v-if="row.status === 'enabled'"
              link
              type="info"
              @click="setStatus(row, 'disabled')"
            >
              禁用
            </el-button>
            <el-button
              v-if="row.status === 'disabled'"
              link
              type="primary"
              @click="setStatus(row, 'enabled')"
            >
              启用
            </el-button>
            <el-button
              link
              type="warning"
              :disabled="row.status === 'revoked' || row.status === 'expired'"
              @click="setStatus(row, 'revoked')"
            >
              吊销
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog
      v-model="showTokenModal"
      title="Token 创建成功"
      width="500"
      :close-on-click-modal="false"
      :close-on-press-escape="false"
    >
      <div style="background: var(--el-fill-color-lighter); padding: 16px; border-radius: 4px; font-family: monospace">
        {{ newlyCreatedToken }}
      </div>
      <p style="color: var(--el-text-color-secondary); margin-top: 12px">
        请妥善保存此 Token，关闭对话框后将无法再次查看。
      </p>
      <template #footer>
        <el-button type="primary" @click="showTokenModal = false">确定</el-button>
      </template>
    </el-dialog>
  </div>
</template>
