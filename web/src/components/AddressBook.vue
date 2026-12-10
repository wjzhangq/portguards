<script setup lang="ts">
import { computed, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { api, errMsg } from '@/api'
import type { Access, AddressEntry, AddressList } from '@/types'

const props = defineProps<{ list: AddressList | null; loading: boolean }>()
const emit = defineEmits<{ changed: [] }>()

const form = ref<{ target_type: 'ip' | 'mac'; target_value: string; label: string }>({
  target_type: 'mac',
  target_value: '',
  label: '',
})
const adding = ref(false)

const rows = computed<AddressEntry[]>(() => [...(props.list?.saved ?? []), ...(props.list?.unsaved ?? [])])

const accessType: Record<Access['status'], 'success' | 'warning' | 'danger'> = {
  active: 'success',
  pending: 'warning',
  failed: 'danger',
}

function fillMine(typ: 'ip' | 'mac') {
  const v = typ === 'ip' ? props.list?.ip : props.list?.mac
  if (!v) return
  form.value.target_type = typ
  form.value.target_value = v
}

async function save(typ: 'ip' | 'mac', value: string, label: string) {
  await api.post('/self/addresses', { target_type: typ, target_value: value, label })
  ElMessage.success('已保存到地址簿')
  emit('changed')
}

async function add() {
  if (!form.value.target_value.trim()) {
    ElMessage.warning('请输入地址')
    return
  }
  adding.value = true
  try {
    await save(form.value.target_type, form.value.target_value, form.value.label)
    form.value.target_value = ''
    form.value.label = ''
  } catch (e) {
    ElMessage.error(errMsg(e))
  } finally {
    adding.value = false
  }
}

async function saveUnsaved(row: AddressEntry) {
  try {
    await save(row.target_type, row.target_value, '')
  } catch (e) {
    ElMessage.error(errMsg(e))
  }
}

async function editLabel(row: AddressEntry) {
  let label: string
  try {
    const r = await ElMessageBox.prompt('备注（不超过 64 个字符）', '编辑备注', {
      inputValue: row.label,
      confirmButtonText: '保存',
      cancelButtonText: '取消',
      inputValidator: (v) => (v ?? '').length <= 64 || '备注不超过 64 个字符',
    })
    label = r.value ?? ''
  } catch {
    return
  }
  try {
    await api.put(`/self/addresses/${row.id}`, { label })
    emit('changed')
  } catch (e) {
    ElMessage.error(errMsg(e))
  }
}

async function remove(row: AddressEntry) {
  try {
    await ElMessageBox.confirm(`确定删除地址 ${row.target_value}？删除地址不会撤销已有的访问权限。`, '删除地址', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  try {
    await api.del(`/self/addresses/${row.id}`)
    ElMessage.success('已删除')
    emit('changed')
  } catch (e) {
    ElMessage.error(errMsg(e))
  }
}
</script>

<template>
  <div class="pg-addr-form">
    <el-radio-group v-model="form.target_type" aria-label="地址类型">
      <el-radio-button value="mac">MAC</el-radio-button>
      <el-radio-button value="ip">IP</el-radio-button>
    </el-radio-group>
    <el-input
      v-model="form.target_value"
      class="pg-mono pg-addr-value"
      :placeholder="form.target_type === 'mac' ? 'aa:bb:cc:dd:ee:ff' : '10.0.0.1'"
      aria-label="地址"
      @keyup.enter="add"
    />
    <el-input v-model="form.label" class="pg-addr-label" placeholder="备注（可选）" maxlength="64" aria-label="备注" />
    <el-button :loading="adding" type="primary" @click="add">添加地址</el-button>
    <el-button :disabled="!list?.ip" @click="fillMine('ip')">填入我的 IP</el-button>
    <el-button :disabled="!list?.mac" @click="fillMine('mac')">填入我的 MAC</el-button>
  </div>
  <el-table v-loading="loading" :data="rows" empty-text="还没有地址，添加后申请时可直接选择" style="width: 100%">
    <el-table-column label="类型" width="80">
      <template #default="{ row }: { row: AddressEntry }">
        <el-tag size="small" :type="row.target_type === 'mac' ? 'primary' : 'info'">{{ row.target_type === 'mac' ? 'MAC' : 'IP' }}</el-tag>
      </template>
    </el-table-column>
    <el-table-column label="地址" min-width="170">
      <template #default="{ row }: { row: AddressEntry }">
        <span class="pg-mono">{{ row.target_value }}</span>
        <el-tag v-if="row.id === 0" size="small" type="warning" effect="plain" style="margin-left: 6px">未保存</el-tag>
      </template>
    </el-table-column>
    <el-table-column label="备注" min-width="120">
      <template #default="{ row }: { row: AddressEntry }">{{ row.label || '-' }}</template>
    </el-table-column>
    <el-table-column label="可访问的服务器" min-width="260">
      <template #default="{ row }: { row: AddressEntry }">
        <span v-if="row.accesses.length === 0" class="pg-muted">暂无</span>
        <el-tag
          v-for="a in row.accesses"
          :key="a.id"
          size="small"
          :type="accessType[a.status]"
          effect="plain"
          class="pg-addr-access"
        >
          {{ a.server_name || a.client_ip }} :{{ a.port }}
        </el-tag>
      </template>
    </el-table-column>
    <el-table-column label="操作" width="150" fixed="right">
      <template #default="{ row }: { row: AddressEntry }">
        <el-button v-if="row.id === 0" link type="primary" @click="saveUnsaved(row)">保存到地址簿</el-button>
        <template v-else>
          <el-button link type="primary" @click="editLabel(row)">编辑备注</el-button>
          <el-button link type="danger" @click="remove(row)">删除</el-button>
        </template>
      </template>
    </el-table-column>
  </el-table>
</template>

<style scoped>
.pg-addr-form {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  margin-bottom: 12px;
}
.pg-addr-value {
  width: 200px;
}
.pg-addr-label {
  width: 160px;
}
.pg-addr-access {
  margin: 2px 6px 2px 0;
}
</style>
