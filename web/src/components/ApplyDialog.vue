<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { api, ApiError, errMsg } from '@/api'
import type { Address, DenyPort, SelfPorts, SelfServer } from '@/types'

const props = defineProps<{ modelValue: boolean; addresses: Address[] }>()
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
// source is 'ip' / 'mac' (the requester's own address) or an address-book id.
const source = ref<'ip' | 'mac' | number>('ip')
const saveAddress = ref(false)
const submitting = ref(false)
const failure = ref('')

const selectedPort = computed(() => ports.value.find((p) => p.port === port.value))
const macOnly = computed(() => !!selectedPort.value?.mac_only)
const selectedAddress = computed(() => props.addresses.find((a) => a.id === source.value))
const sourceType = computed(() => (typeof source.value === 'number' ? selectedAddress.value?.target_type : source.value))
const sourceValue = computed(() => {
  if (typeof source.value === 'number') return selectedAddress.value?.target_value ?? ''
  return source.value === 'mac' ? myMAC.value : myIP.value
})
const alreadySaved = computed(() =>
  props.addresses.some((a) => a.target_type === sourceType.value && a.target_value === sourceValue.value),
)
const canSubmit = computed(
  () => !!clientId.value && !!port.value && !!sourceValue.value && !(macOnly.value && sourceType.value === 'ip'),
)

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
  saveAddress.value = false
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
    if (typeof source.value !== 'number') source.value = myMAC.value ? 'mac' : 'ip'
  } catch (e) {
    failure.value = errMsg(e)
  } finally {
    loadingPorts.value = false
  }
})

watch(macOnly, (v) => {
  if (v && sourceType.value === 'ip') source.value = 'mac'
})

function applyBody() {
  const body: Record<string, unknown> = { client_id: clientId.value, port: port.value }
  if (typeof source.value === 'number') body.address_id = source.value
  else body.use_mac = source.value === 'mac'
  return body
}

async function rememberAddress() {
  if (!saveAddress.value || alreadySaved.value || typeof source.value === 'number') return
  try {
    await api.post('/self/addresses', { target_type: source.value, target_value: sourceValue.value, label: '' })
  } catch (e) {
    ElMessage.warning(`申请已成功，但保存地址失败：${errMsg(e)}`)
  }
}

async function submit() {
  if (!canSubmit.value) return
  submitting.value = true
  failure.value = ''
  try {
    await api.post('/self/applications', applyBody())
    await rememberAddress()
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
        <el-select v-model="source" style="width: 100%" aria-label="放行地址">
          <el-option value="ip" :disabled="macOnly" :label="`我的 IP（${myIP}）`" />
          <el-option value="mac" :disabled="!myMAC" :label="`我的 MAC（${myMAC || '未查到'}）`" />
          <el-option-group v-if="addresses.length" label="地址簿">
            <el-option
              v-for="a in addresses"
              :key="a.id"
              :value="a.id"
              :disabled="macOnly && a.target_type === 'ip'"
              :label="a.label ? `${a.label}（${a.target_value}）` : a.target_value"
            />
          </el-option-group>
        </el-select>
      </el-form-item>
      <el-form-item v-if="clientId && typeof source !== 'number' && sourceValue && !alreadySaved" label=" ">
        <el-checkbox v-model="saveAddress">保存为常用地址</el-checkbox>
      </el-form-item>
      <el-alert v-if="macOnly" type="info" :closable="false" show-icon title="该端口只允许按 MAC 放行，IP 地址不可选" />
      <el-alert v-if="clientId && myMAC && !macOnly && sourceType === 'ip'" type="info" :closable="false" show-icon title="IP 可能变化，建议用 MAC" />
      <el-alert v-if="macOnly && !myMAC && sourceType !== 'mac'" type="warning" :closable="false" show-icon title="该端口只允许按 MAC 放行，但未查到你的 MAC，请先访问该服务器的监控端口或联系管理员" />
      <el-alert v-if="failure" type="error" :closable="false" show-icon :title="failure" style="margin-top: 8px" />
    </el-form>
    <template #footer>
      <el-button @click="visible = false">取消</el-button>
      <el-button type="primary" :loading="submitting" :disabled="!canSubmit" @click="submit">申请</el-button>
    </template>
  </el-dialog>
</template>
