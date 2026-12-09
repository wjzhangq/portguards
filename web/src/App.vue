<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { logout, session } from './session'
import { errMsg } from './api'

const route = useRoute()
const router = useRouter()
const showHeader = computed(() => !route.meta.public && session.me)
const active = computed(() => '/' + (route.path.split('/')[1] ?? ''))

async function doLogout() {
  try {
    await logout()
  } catch (e) {
    ElMessage.error(errMsg(e))
  }
  router.push('/login')
}
</script>

<template>
  <el-container style="min-height: 100%">
    <el-header v-if="showHeader" class="pg-header">
      <div class="pg-brand" @click="router.push('/')">portguard</div>
      <el-menu mode="horizontal" :ellipsis="false" :default-active="active" router class="pg-menu">
        <el-menu-item index="/">我的访问</el-menu-item>
      </el-menu>
      <div class="pg-user">
        <span>{{ session.me?.itcode }}</span>
        <el-tag v-if="session.me?.is_admin" size="small" type="warning">管理员</el-tag>
        <el-button link type="primary" @click="doLogout">退出</el-button>
      </div>
    </el-header>
    <el-main style="padding: 0">
      <router-view />
    </el-main>
  </el-container>
</template>

<style scoped>
.pg-header {
  display: flex;
  align-items: center;
  gap: 16px;
  background: #fff;
  border-bottom: 1px solid var(--el-border-color-light);
}
.pg-brand {
  font-weight: 600;
  font-size: 18px;
  cursor: pointer;
  color: var(--el-color-primary);
}
.pg-menu {
  flex: 1;
  border-bottom: none;
  min-width: 0;
}
.pg-user {
  display: flex;
  align-items: center;
  gap: 8px;
  white-space: nowrap;
}
</style>
