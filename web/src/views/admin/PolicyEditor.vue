<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { api, errMsg } from '@/api'
import type { Mode, Policy, SampleConfig } from '@/types'
import { macRe, modes, modeText } from './labels'

const props = defineProps<{ clientId: string; policy: Policy | null }>()
const emit = defineEmits<{ saved: [] }>()

const form = reactive({
  default_mode: 'allow' as Mode,
  gateway_macs: '',
  max_sources_per_port: 0,
  max_age: '',
  rate: undefined as number | undefined,
})
const saving = ref(false)

function reset() {
  const p = props.policy
  form.default_mode = p?.default_mode ?? 'allow'
  form.gateway_macs = (p?.gateway_macs ?? []).join('\n')
  form.max_sources_per_port = p?.sample?.max_sources_per_port ?? 0
  form.max_age = p?.sample?.max_age ?? ''
  form.rate = p?.sample?.rate ?? undefined
}
watch(() => props.policy, reset, { immediate: true })

function save() {
  const macs = form.gateway_macs
    .split(/[\s,]+/)
    .map((s) => s.trim())
    .filter(Boolean)
  const bad = macs.find((m) => !macRe.test(m))
  if (bad) {
    ElMessage.warning(`MAC 格式不正确：${bad}`)
    return
  }
  const sample: SampleConfig = {}
  if (form.max_sources_per_port > 0) sample.max_sources_per_port = form.max_sources_per_port
  if (form.max_age.trim()) sample.max_age = form.max_age.trim()
  if (form.rate !== undefined && form.rate !== null) sample.rate = form.rate
  saving.value = true
  api
    .put(`/clients/${encodeURIComponent(props.clientId)}/policy`, {
      default_mode: form.default_mode,
      gateway_macs: macs,
      sample,
    })
    .then(() => {
      ElMessage.success('策略已保存')
      emit('saved')
    })
    .catch((e) => ElMessage.error(errMsg(e)))
    .finally(() => (saving.value = false))
}
</script>

<template>
  <el-form label-width="140px" style="max-width: 640px">
    <el-form-item label="默认模式">
      <el-select v-model="form.default_mode" style="width: 240px">
        <el-option v-for="m in modes" :key="m" :label="modeText[m]" :value="m" />
      </el-select>
      <div class="pg-muted" style="width: 100%">未单独配置的端口使用此模式。</div>
    </el-form-item>
    <el-form-item label="网关 MAC">
      <el-input v-model="form.gateway_macs" type="textarea" :rows="3" placeholder="每行一个 MAC，如 aa:bb:cc:dd:ee:ff" />
    </el-form-item>
    <el-form-item label="每端口采样来源上限">
      <el-input-number v-model="form.max_sources_per_port" :min="0" controls-position="right" />
      <span class="pg-muted" style="margin-left: 8px">0 使用客户端默认值</span>
    </el-form-item>
    <el-form-item label="采样保留时长">
      <el-input v-model="form.max_age" placeholder="如 24h、7d，留空使用默认值" style="width: 240px" />
    </el-form-item>
    <el-form-item label="默认采样率">
      <el-input-number v-model="form.rate" :min="0" controls-position="right" />
    </el-form-item>
    <el-form-item>
      <el-button type="primary" :loading="saving" @click="save">保存并下发</el-button>
      <el-button @click="reset">重置</el-button>
    </el-form-item>
  </el-form>
</template>
