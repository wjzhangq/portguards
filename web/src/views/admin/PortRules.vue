<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { api, errMsg } from '@/api'
import { fmtTime } from '@/format'
import type { Mode, PortDetail, PublicLists, Rule } from '@/types'
import { runCmd, type CmdArgs } from './command'
import { hostListKinds, hostListText, listKind, macRe } from './labels'

type ListKind = 'whitelist' | 'blacklist'

const props = defineProps<{ clientId: string; port: number; mode: Mode }>()
const emit = defineEmits<{ changed: [] }>()

const detail = ref<PortDetail | null>(null)
const loading = ref(false)
const busy = ref(false)
const form = reactive({ target: '', comment: '', ttlHours: 0 })

const hostForms = reactive<Record<ListKind, { target: string; comment: string; ttlHours: number }>>({
  whitelist: { target: '', comment: '', ttlHours: 0 },
  blacklist: { target: '', comment: '', ttlHours: 0 },
})

const kind = computed(() => listKind(props.mode))
const rules = computed<Rule[]>(() => {
  const s = detail.value?.server
  if (!s || !kind.value) return []
  return (kind.value === 'whitelist' ? s.whitelist : s.blacklist) ?? []
})

const publicRules = computed<PublicLists>(() => detail.value?.public ?? { whitelist: [], blacklist: [] })

function load() {
  loading.value = true
  api
    .get<PortDetail>(`/clients/${encodeURIComponent(props.clientId)}/ports/${props.port}`)
    .then((d) => (detail.value = d))
    .catch((e) => ElMessage.error(errMsg(e)))
    .finally(() => (loading.value = false))
}

function toTarget(v: string): { ip: string } | { mac: string } {
  return macRe.test(v) ? { mac: v } : { ip: v }
}

function done(ok: boolean) {
  busy.value = false
  if (!ok) return
  ElMessage.success('已提交')
  load()
  emit('changed')
}

function add() {
  const v = form.target.trim()
  if (!v || !kind.value) {
    ElMessage.warning('请输入 IP、CIDR 或 MAC')
    return
  }
  const args: Record<string, unknown> = { port: props.port, kind: kind.value, target: toTarget(v) }
  if (form.comment.trim()) args.comment = form.comment.trim()
  if (kind.value === 'blacklist' && form.ttlHours > 0) args.ttl_secs = Math.round(form.ttlHours * 3600)
  busy.value = true
  runCmd(props.clientId, 'list_add', args).then((ok) => {
    if (ok) Object.assign(form, { target: '', comment: '', ttlHours: 0 })
    done(ok)
  })
}

function remove(r: Rule) {
  const value = r.mac ? { mac: r.mac } : { ip: r.ip }
  busy.value = true
  runCmd(props.clientId, 'list_rm', { port: props.port, kind: kind.value, sel: { value } }).then(done)
}

function addHostList(k: ListKind) {
  const f = hostForms[k]
  const v = f.target.trim()
  if (!v) {
    ElMessage.warning('请输入 IP、CIDR 或 MAC')
    return
  }
  const args: CmdArgs = { scope: 'host', kind: k, target: toTarget(v) }
  if (f.comment.trim()) args.comment = f.comment.trim()
  if (k === 'blacklist' && f.ttlHours > 0) args.ttl_secs = Math.round(f.ttlHours * 3600)
  busy.value = true
  runCmd(props.clientId, 'list_add', args).then((ok) => {
    if (ok) Object.assign(f, { target: '', comment: '', ttlHours: 0 })
    done(ok)
  })
}

function removeHostList(k: ListKind, rule: Rule) {
  const value = rule.mac ? { mac: rule.mac } : { ip: rule.ip }
  busy.value = true
  runCmd(props.clientId, 'list_rm', { scope: 'host', kind: k, sel: { value } }).then(done)
}

onMounted(load)
</script>

<template>
  <div v-loading="loading" class="pg-rules">
    <div v-if="!kind" class="pg-muted">放行模式的端口没有名单。</div>
    <template v-else>
      <div class="pg-rules-head">
        <strong>{{ kind === 'whitelist' ? '白名单' : '黑名单' }}</strong>
        <el-tag v-if="detail?.pending" size="small" type="warning">待同步</el-tag>
        <span v-if="detail?.live_error" class="pg-muted">实时配置读取失败：{{ detail.live_error }}</span>
      </div>
      <el-table :data="rules" size="small" empty-text="暂无规则">
        <el-table-column type="index" label="#" width="50" />
        <el-table-column label="目标" min-width="180">
          <template #default="{ row }: { row: Rule }">
            <span class="pg-mono">{{ row.ip ?? row.mac }}</span>
          </template>
        </el-table-column>
        <el-table-column label="备注" prop="comment" min-width="180" />
        <el-table-column label="过期" width="170">
          <template #default="{ row }: { row: Rule }">{{ fmtTime(row.expires_at) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="80">
          <template #default="{ row }: { row: Rule }">
            <el-popconfirm title="确定删除这条规则？" @confirm="remove(row)">
              <template #reference>
                <el-button link type="danger" :disabled="busy">删除</el-button>
              </template>
            </el-popconfirm>
          </template>
        </el-table-column>
      </el-table>
      <div class="pg-rules-add">
        <el-input v-model="form.target" placeholder="IP / CIDR / MAC" style="width: 200px" />
        <el-input v-model="form.comment" placeholder="备注（可选）" maxlength="256" style="width: 200px" />
        <el-input-number v-if="kind === 'blacklist'" v-model="form.ttlHours" :min="0" :step="1" placeholder="有效期（小时）" />
        <span v-if="kind === 'blacklist'" class="pg-muted">小时（0 为永久）</span>
        <el-button type="primary" :loading="busy" @click="add">添加</el-button>
      </div>
    </template>

    <div class="pg-host-lists">
      <div v-for="k in hostListKinds" :key="k" class="pg-host-list">
        <div class="pg-rules-head">
          <strong>{{ hostListText[k] }}</strong>
          <el-tag v-if="detail?.pending" size="small" type="warning">待同步</el-tag>
        </div>
        <el-table :data="publicRules[k]" size="small" empty-text="暂无规则">
          <el-table-column type="index" label="#" width="50" />
          <el-table-column label="目标" min-width="180">
            <template #default="{ row }: { row: Rule }">
              <span class="pg-mono">{{ row.ip ?? row.mac }}</span>
            </template>
          </el-table-column>
          <el-table-column label="备注" prop="comment" min-width="180" />
          <el-table-column label="过期" width="170">
            <template #default="{ row }: { row: Rule }">{{ fmtTime(row.expires_at) }}</template>
          </el-table-column>
          <el-table-column label="操作" width="80">
            <template #default="{ row }: { row: Rule }">
              <el-popconfirm title="确定删除这条规则？" @confirm="removeHostList(k, row)">
                <template #reference>
                  <el-button link type="danger" :disabled="busy">删除</el-button>
                </template>
              </el-popconfirm>
            </template>
          </el-table-column>
        </el-table>
        <div class="pg-rules-add">
          <el-input v-model="hostForms[k].target" placeholder="IP / CIDR / MAC" style="width: 200px" />
          <el-input v-model="hostForms[k].comment" placeholder="备注（可选）" maxlength="256" style="width: 200px" />
          <el-input-number v-if="k === 'blacklist'" v-model="hostForms[k].ttlHours" :min="0" :step="1" placeholder="有效期（小时）" />
          <span v-if="k === 'blacklist'" class="pg-muted">小时（0 为永久）</span>
          <el-button type="primary" :loading="busy" @click="addHostList(k)">添加</el-button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.pg-rules {
  padding: 8px 24px;
}
.pg-rules-head,
.pg-rules-add {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 8px 0;
  flex-wrap: wrap;
}
.pg-host-lists {
  margin-top: 24px;
  padding-top: 16px;
  border-top: 1px solid var(--el-border-color-light);
}
.pg-host-list {
  margin-bottom: 24px;
}
</style>
