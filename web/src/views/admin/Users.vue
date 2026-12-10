<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api, errMsg } from '@/api'
import { fmtTime, itcodeRe } from '@/format'
import type { User } from '@/types'

const users = ref<User[]>([])
const loading = ref(false)
const adding = ref(false)
const newUser = ref({ itcode: '', is_admin: false })

async function load() {
  loading.value = true
  try {
    users.value = (await api.get<User[] | null>('/users')) ?? []
  } catch (e) {
    ElMessage.error(errMsg(e))
  } finally {
    loading.value = false
  }
}

async function add() {
  if (!itcodeRe.test(newUser.value.itcode)) {
    ElMessage.warning('请输入有效的 IT Code')
    return
  }
  adding.value = true
  try {
    await api.post('/users', { itcode: newUser.value.itcode, is_admin: newUser.value.is_admin })
    ElMessage.success('用户创建成功')
    newUser.value = { itcode: '', is_admin: false }
    load()
  } catch (e) {
    ElMessage.error(errMsg(e))
  } finally {
    adding.value = false
  }
}

async function setAdmin(user: User, isAdmin: boolean) {
  try {
    await api.put(`/users/${encodeURIComponent(user.itcode)}/admin`, { is_admin: isAdmin })
    ElMessage.success(isAdmin ? '已设为管理员' : '已取消管理员权限')
    load()
  } catch (e) {
    ElMessage.error(errMsg(e))
  }
}

async function deleteUser(user: User) {
  try {
    await ElMessageBox.confirm(`确定删除用户 ${user.itcode} 吗？此操作不可恢复。`, '删除用户', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  try {
    await api.del(`/users/${encodeURIComponent(user.itcode)}`)
    ElMessage.success('用户已删除')
    load()
  } catch (e) {
    ElMessage.error(errMsg(e))
  }
}

onMounted(load)
</script>

<template>
  <div class="pg-page">
    <el-card shadow="never">
      <div class="pg-toolbar">
        <h2>用户管理</h2>
        <div>
          <el-button :loading="loading" @click="load">刷新</el-button>
        </div>
      </div>

      <div style="margin-bottom: 16px; padding: 16px; background: var(--el-fill-color-lighter); border-radius: 4px">
        <el-input v-model="newUser.itcode" placeholder="IT Code" style="width: 200px; margin-right: 8px" />
        <el-checkbox v-model="newUser.is_admin" label="设为管理员" size="large" />
        <el-button :loading="adding" type="primary" style="margin-left: 8px" @click="add">添加用户</el-button>
      </div>

      <el-table v-loading="loading" :data="users" style="width: 100%">
        <el-table-column label="IT Code" min-width="150">
          <template #default="{ row }">{{ row.itcode }}</template>
        </el-table-column>
        <el-table-column label="管理员" width="120">
          <template #default="{ row }">
            <el-tag v-if="row.is_admin" size="small" type="warning" effect="plain">是</el-tag>
            <span v-else class="pg-muted">否</span>
          </template>
        </el-table-column>
        <el-table-column label="申请数量" width="120">
          <template #default="{ row }">{{ row.application_count }}</template>
        </el-table-column>
        <el-table-column label="创建时间" width="170">
          <template #default="{ row }">{{ fmtTime(row.created_at) }}</template>
        </el-table-column>
        <el-table-column label="最后登录" width="170">
          <template #default="{ row }">{{ fmtTime(row.last_login_at) }}</template>
        </el-table-column>
        <el-table-column label="登录 IP" min-width="150">
          <template #default="{ row }">{{ row.last_login_ip }}</template>
        </el-table-column>
        <el-table-column label="操作" width="250" fixed="right">
          <template #default="{ row }">
            <el-button
              v-if="!row.is_initial_admin"
              link
              type="primary"
              :disabled="row.is_admin"
              @click="setAdmin(row, true)"
            >
              设为管理员
            </el-button>
            <el-button
              v-if="!row.is_initial_admin"
              link
              type="warning"
              :disabled="!row.is_admin"
              @click="setAdmin(row, false)"
            >
              取消管理员
            </el-button>
            <el-button
              v-if="!row.is_initial_admin"
              link
              type="danger"
              @click="deleteUser(row)"
            >
              删除
            </el-button>
            <span v-else class="pg-muted pg-muted-light" style="margin-left: 8px">初始管理员，不可修改</span>
          </template>
        </el-table-column>
      </el-table>
    </el-card>
  </div>
</template>
