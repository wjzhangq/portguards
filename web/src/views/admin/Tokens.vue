<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api, errMsg } from '@/api'
import { fmtTime } from '@/format'
import type { ClientToken } from '@/types'

const tokens = ref<ClientToken[]>([])
const loading = ref(false)
const creating = ref(false)
const newToken = ref({ name: '' })
const showTokenModal = ref(false)
const newlyCreatedToken = ref<string>('')

async function load() {
  loading.value = true
  try {
    tokens.value = (await api.get<ClientToken[] | null>('/client-tokens')) ?? []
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
    const result = await api.post<{ token: string }>('/client-tokens', {
      name: newToken.value.name,
    })
    newlyCreatedToken.value = result.token
    showTokenModal.value = true
    newToken.value = { name: '' }
    load()
  } catch (e) {
    ElMessage.error(errMsg(e))
  } finally {
    creating.value = false
  }
}

async function setStatus(token: ClientToken, status: 'enabled' | 'disabled' | 'revoked') {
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
    await api.post(`/client-tokens/${token.id}/status`, { status })
    ElMessage.success(`已${status === 'enabled' ? '启用' : status === 'disabled' ? '禁用' : '吊销'} Token`)
    load()
  } catch (e) {
    ElMessage.error(errMsg(e))
  }
}

const statusText: Record<ClientToken['status'], string> = {
  enabled: '启用',
  disabled: '禁用',
  revoked: '吊销',
}
const statusType: Record<ClientToken['status'], 'success' | 'info' | 'warning'> = {
  enabled: 'success',
  disabled: 'info',
  revoked: 'warning',
}

onMounted(load)
</script>

<template>
  <div class="pg-page">
    <el-card shadow="never">
      <div class="pg-toolbar">
        <h2>客户端 Token</h2>
        <div>
          <el-button :loading="loading" @click="load">刷新</el-button>
        </div>
      </div>

      <div style="margin-bottom: 16px; padding: 16px; background: var(--el-fill-color-lighter); border-radius: 4px">
        <el-input v-model="newToken.name" placeholder="Token 名称" maxlength="64" style="width: 200px; margin-right: 8px" />
        <el-button :loading="creating" type="primary" @click="create">创建 Token</el-button>
      </div>

      <el-table v-loading="loading" :data="tokens" style="width: 100%">
        <el-table-column label="名称" min-width="150">
          <template #default="{ row }">{{ row.name }}</template>
        </el-table-column>
        <el-table-column label="创建人" width="120">
          <template #default="{ row }">{{ row.created_by }}</template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }: { row: ClientToken }">
            <el-tag size="small" :type="statusType[row.status]" effect="plain">{{ statusText[row.status] }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="关联客户端数" width="120">
          <template #default="{ row }">{{ row.client_count }}</template>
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
              :disabled="row.status === 'revoked'"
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
