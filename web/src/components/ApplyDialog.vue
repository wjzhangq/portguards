<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { api, ApiError, errMsg } from '@/api'
import type { DenyPort, SelfPorts, SelfServer } from '@/types'

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [boolean]; applied: [] }>()

const visible = computed({
  get: () => props.modelValue,
  set: (v) => emit('update:modelValue', v),
})

const servers = ref<SelfServer[]>([])
const loadingServers = ref(false)
const clientId = ref('')
const ports = ref<DenyPort[]>([])
const myIP = ref('')
const myMAC = ref('')
const loadingPorts = ref(false)
const port = ref<number>()
const useMAC = ref(false)
const submitting = ref(false)
const failure = ref('')

const selectedPort = computed(() => ports.value.find((p) => p.port === port.value))
const macOnly = computed(() => !!selectedPort.value?.mac_only)
const canSubmit = computed(() => !!clientId.value && !!port.value && (!macOnly.value || !!myMAC.value))

async function loadServers() {
  loadingServers.value = true
  try {
    servers.value = (await api.get<{ servers: SelfServer[] }>('/self/servers')).servers ?? []
  } catch (e) {
    ElMessage.error(errMsg(e))
  } finally {
    loadingServers.value = false
  }
}

watch(visible, (v) => {
  if (!v) return
  clientId.value = ''
  ports.value = []
  port.value = undefined
  failure.value = ''
  loadServers()
})

watch(clientId, async (id) => {
  ports.value = []
  port.value = undefined
  failure.value = ''
  if (!id) return
  loadingPorts.value = true
  try {
    const r = await api.get<SelfPorts>(`/self/servers/${encodeURIComponent(id)}/ports`)
    ports.value = r.ports ?? []
    myIP.value = r.ip
    myMAC.value = r.mac ?? ''
    useMAC.value = !!myMAC.value
  } catch (e) {
    failure.value = errMsg(e)
  } finally {
    loadingPorts.value = false
  }
})

watch(macOnly, (v) => {
  if (v) useMAC.value = true
})

async function submit() {
  if (!canSubmit.value) return
  submitting.value = true
  failure.value = ''
  try {
    await api.post('/self/applications', { client_id: clientId.value, port: port.value, use_mac: useMAC.value })
    ElMessage.success('申请成功，访问已开通')
    emit('applied')
    visible.value = false
  } catch (e) {
    failure.value = errMsg(e)
    if (e instanceof ApiError && e.code === 'offline') loadServers()
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <el-dialog v-model="visible" title="申请访问" width="min(520px, calc(100vw - 32px))" :close-on-click-modal="false">
    <el-form label-width="84px" @submit.prevent="submit">
      <el-form-item label="服务器">
        <el-select v-model="clientId" :loading="loadingServers" placeholder="选择服务器" filterable style="width: 100%" no-data-text="暂无可申请的在线服务器">
          <el-option v-for="s in servers" :key="s.client_id" :value="s.client_id" :label="s.name ? `${s.client_ip}（${s.name}）` : s.client_ip" />
        </el-select>
      </el-form-item>
      <el-form-item label="端口">
        <el-select v-model="port" :loading="loadingPorts" :disabled="!clientId" placeholder="选择端口" filterable style="width: 100%" no-data-text="该服务器没有可申请的端口">
          <el-option v-for="p in ports" :key="p.port" :value="p.port" :label="p.mac_only ? `${p.port}（仅允许 MAC）` : String(p.port)" />
        </el-select>
      </el-form-item>
      <el-form-item v-if="clientId" label="加入白名单">
        <el-radio-group v-model="useMAC">
          <el-radio :value="false" :disabled="macOnly">
            我的 IP <span class="pg-mono">{{ myIP }}</span>
          </el-radio>
          <el-radio :value="true" :disabled="!myMAC">
            我的 MAC <span class="pg-mono">{{ myMAC || '未查到' }}</span>
          </el-radio>
        </el-radio-group>
      </el-form-item>
      <el-alert v-if="clientId && myMAC && !macOnly" type="info" :closable="false" show-icon title="IP 可能变化，建议用 MAC" />
      <el-alert v-if="macOnly && !myMAC" type="warning" :closable="false" show-icon title="该端口只允许按 MAC 放行，但未查到你的 MAC，请先访问该服务器的监控端口或联系管理员" />
      <el-alert v-if="failure" type="error" :closable="false" show-icon :title="failure" style="margin-top: 8px" />
    </el-form>
    <template #footer>
      <el-button @click="visible = false">取消</el-button>
      <el-button type="primary" :loading="submitting" :disabled="!canSubmit" @click="submit">申请</el-button>
    </template>
  </el-dialog>
</template>
