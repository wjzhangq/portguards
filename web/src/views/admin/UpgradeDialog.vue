<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api, errMsg } from '@/api'
import { fmtBytes } from '@/format'
import type { ClientView, UpgradePackage, UpgradeTask } from '@/types'

const open = defineModel<boolean>({ required: true })
const props = defineProps<{ client: ClientView | null }>()
const emit = defineEmits<{ upgraded: [] }>()

const packages = ref<UpgradePackage[]>([])
const packageId = ref<number>()
const loading = ref(false)
const submitting = ref(false)

const choices = computed(() =>
  packages.value.filter((p) => p.arch === props.client?.arch && p.version !== props.client?.agent_version),
)

watch(open, (shown) => {
  if (!shown) return
  packageId.value = undefined
  loading.value = true
  api
    .get<UpgradePackage[] | null>('/packages')
    .then((rows) => {
      packages.value = rows ?? []
      if (choices.value.length === 1) packageId.value = choices.value[0].id
    })
    .catch((e: unknown) => ElMessage.error(errMsg(e)))
    .finally(() => (loading.value = false))
})

function submit() {
  const c = props.client
  const pkg = packages.value.find((p) => p.id === packageId.value)
  if (!c || !pkg) return
  submitting.value = true
  const name = c.hostname || c.client_ip
  ElMessageBox.confirm(`将 ${name} 从 ${c.agent_version || '未知版本'} 升级到 ${pkg.version}（${pkg.arch}）？`, '升级客户端', {
    type: 'warning',
    confirmButtonText: '升级',
    cancelButtonText: '取消',
  })
    .then(() => api.post<UpgradeTask>(`/clients/${encodeURIComponent(c.client_id)}/upgrade`, { package_id: pkg.id }))
    .then(() => {
      ElMessage.success('升级已提交。离线客户端会在下次同步成功后开始。')
      open.value = false
      emit('upgraded')
    })
    .catch((e: unknown) => {
      if (e !== 'cancel' && e !== 'close') ElMessage.error(errMsg(e))
    })
    .finally(() => (submitting.value = false))
}

function label(p: UpgradePackage): string {
  return `${p.version} · ${fmtBytes(p.size)} · ${p.filename}`
}
</script>

<template>
  <el-dialog v-model="open" title="升级客户端" width="480">
    <div v-loading="loading">
      <p v-if="client" class="pg-muted">
        {{ client.hostname || client.client_ip }} · 当前 {{ client.agent_version || '-' }} · {{ client.arch || '未报告架构' }}
      </p>
      <el-empty v-if="!loading && !choices.length" description="没有适用于该架构的更新包">
        <el-button type="primary" @click="$router.push('/admin/upgrades')">去上传</el-button>
      </el-empty>
      <el-select v-else v-model="packageId" placeholder="选择升级包" style="width: 100%">
        <el-option v-for="p in choices" :key="p.id" :label="label(p)" :value="p.id" />
      </el-select>
    </div>
    <template #footer>
      <el-button @click="open = false">取消</el-button>
      <el-button type="primary" :loading="submitting" :disabled="packageId == null" @click="submit">升级</el-button>
    </template>
  </el-dialog>
</template>
