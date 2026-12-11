<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api, errMsg } from '@/api'
import { fmtBytes } from '@/format'
import type { ClientView, UpgradePackage, UpgradeTask } from '@/types'
import { archLabel, upgradeBlockReason } from './upgrade'
import { clientLabel } from './clientLabel'
import ClientName from './ClientName.vue'

const open = defineModel<boolean>({ required: true })
const props = defineProps<{ client: ClientView | null }>()
const emit = defineEmits<{ upgraded: [] }>()

const packages = ref<UpgradePackage[]>([])
const packageId = ref<number>()
const loading = ref(false)
const submitting = ref(false)
const force = ref(false)

const blocked = computed(() => {
  const c = props.client
  if (!c) return ''
  return upgradeBlockReason(c.arch, c.capabilities)
})

const choices = computed(() => {
  const arch = props.client?.arch
  return packages.value.filter((p) => {
    if (p.arch !== arch) return false
    if (!force.value && p.version === props.client?.agent_version) return false
    return true
  })
})

watch(open, (shown) => {
  if (!shown) return
  packageId.value = undefined
  force.value = false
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

watch(force, () => {
  if (!choices.value.some((p) => p.id === packageId.value)) packageId.value = undefined
  if (choices.value.length === 1) packageId.value = choices.value[0].id
})

function confirmText(name: string, version: string, arch: string): string {
  const label = archLabel(arch)
  if (force.value && version === props.client?.agent_version) {
    return `向 ${name} 重新安装 ${version}（${label}）？`
  }
  return `将 ${name} 从 ${props.client?.agent_version || '未知版本'} 升级到 ${version}（${label}）？`
}

function submit() {
  const c = props.client
  const pkg = packages.value.find((p) => p.id === packageId.value)
  if (!c || !pkg) return
  submitting.value = true
  const name = clientLabel(c)
  ElMessageBox.confirm(confirmText(name, pkg.version, pkg.arch), '升级客户端', {
    type: 'warning',
    confirmButtonText: '升级',
    cancelButtonText: '取消',
  })
    .then(() =>
      api.post<UpgradeTask>(`/clients/${encodeURIComponent(c.client_id)}/upgrade`, {
        package_id: pkg.id,
        force: force.value && pkg.version === c.agent_version,
      }),
    )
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
        <ClientName :hostname="client.hostname || client.client_ip" :remark="client.remark" />
        · 当前 {{ client.agent_version || '-' }} · {{ client.arch ? archLabel(client.arch) : '未报告架构' }}
      </p>
      <p v-if="blocked" class="pg-muted">{{ blocked }}</p>
      <template v-else>
        <el-checkbox v-model="force">重新安装当前版本</el-checkbox>
        <p v-if="force" class="pg-muted">允许选择与当前版本相同的包，再装一次。不能跳过架构检查。</p>
      </template>
      <el-empty v-if="!loading && !blocked && !choices.length" description="没有适用于该架构的更新包">
        <el-button type="primary" @click="$router.push('/admin/upgrades')">去上传</el-button>
      </el-empty>
      <el-select v-else-if="!blocked" v-model="packageId" placeholder="选择升级包" style="width: 100%; margin-top: 8px">
        <el-option v-for="p in choices" :key="p.id" :label="label(p)" :value="p.id" />
      </el-select>
    </div>
    <template #footer>
      <el-button @click="open = false">取消</el-button>
      <el-button type="primary" :loading="submitting" :disabled="packageId == null" @click="submit">升级</el-button>
    </template>
  </el-dialog>
</template>
