<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox, type TableInstance, type UploadFile, type UploadInstance } from 'element-plus'
import { api, errMsg, postForm } from '@/api'
import { fmtBytes, fmtTime } from '@/format'
import type { BatchUpgradeResult, ClientView, GitHubImport, UpgradePackage, UpgradeTask } from '@/types'
import { archLabel, clientSupportsUpgrade, upgradeLabel, upgradeStatusType } from './upgrade'

const maxPackageBytes = 64 * 1024 * 1024
const route = useRoute()
const packages = ref<UpgradePackage[]>([])
const clients = ref<ClientView[]>([])
const tasks = ref<UpgradeTask[]>([])
const loading = ref(false)
const importing = ref(false)
const uploading = ref(false)
const upgrading = ref(false)
const version = ref('')
const arch = ref<'amd64' | 'arm64'>('amd64')
const file = ref<File | null>(null)
const targetVersion = ref('')
const force = ref(false)
const forceArch = ref<'amd64' | 'arm64'>('amd64')
const selected = ref<ClientView[]>([])
const batchResult = ref<BatchUpgradeResult[]>([])
const importResult = ref<GitHubImport | null>(null)
const uploadRef = ref<UploadInstance>()
const tableRef = ref<TableInstance>()
let appliedQuery = false
let clientsLoaded = false
let timer = 0

const versions = computed(() => [...new Set(packages.value.map((p) => p.version))])
const approved = computed(() => clients.value.filter((c) => c.approval === 'approved'))

function chosenArch(c: ClientView): string {
  return force.value ? forceArch.value : c.arch
}

function hasPackage(c: ClientView): boolean {
  const arch = chosenArch(c)
  return packages.value.some((p) => p.version === targetVersion.value && p.arch === arch)
}

function canSelect(c: ClientView): boolean {
  if (!targetVersion.value || !hasPackage(c)) return false
  if (force.value) return true
  return clientSupportsUpgrade(c.arch, c.capabilities) && c.agent_version !== targetVersion.value
}

function clientName(id: string): string {
  const c = clients.value.find((x) => x.client_id === id)
  if (!c) return id
  return c.hostname || c.client_ip || id
}

function loadPackages() {
  return api.get<UpgradePackage[] | null>('/packages').then((rows) => {
    packages.value = rows ?? []
    if (!targetVersion.value && versions.value.length === 1) targetVersion.value = versions.value[0]
  })
}

function loadClients() {
  return api.get<ClientView[] | null>('/clients').then((rows) => {
    clients.value = rows ?? []
    clientsLoaded = true
  })
}

function loadTasks() {
  return api.get<UpgradeTask[] | null>('/upgrades').then((rows) => {
    tasks.value = rows ?? []
  })
}

function load() {
  loading.value = true
  Promise.all([loadPackages(), loadClients(), loadTasks()])
    .then(() => nextTick())
    .then(selectFromQuery)
    .catch((e: unknown) => ElMessage.error(errMsg(e)))
    .finally(() => (loading.value = false))
}

function selectFromQuery() {
  if (appliedQuery || !clientsLoaded) return
  const id = typeof route.query.client === 'string' ? route.query.client : ''
  if (!id) {
    appliedQuery = true
    return
  }
  const row = approved.value.find((c) => c.client_id === id)
  if (!row) {
    appliedQuery = true
    return
  }
  if (!canSelect(row)) return
  tableRef.value?.toggleRowSelection(row, true)
  appliedQuery = true
}

function onSelect(rows: ClientView[]) {
  selected.value = rows
}

function onExceed() {
  ElMessage.warning('只能选择一个文件')
}

function onFile(upload: UploadFile) {
  const raw = upload.raw
  if (!raw) return
  if (raw.size > maxPackageBytes) {
    ElMessage.warning('文件超过 64 MiB')
    uploadRef.value?.clearFiles()
    file.value = null
    return
  }
  file.value = raw
}

function onRemove() {
  file.value = null
}

function clearFile() {
  file.value = null
  uploadRef.value?.clearFiles()
}

function importRelease() {
  importing.value = true
  api
    .post<GitHubImport>('/packages/github', {})
    .then((res) => {
      importResult.value = res
      const failed = (res.results ?? []).filter((item) => item.error).length
      ElMessage.success(failed ? `已处理 ${res.version}，${failed} 个架构未写入` : `已导入 ${res.version}`)
      if (!targetVersion.value) targetVersion.value = res.version
      return loadPackages()
    })
    .catch((e: unknown) => ElMessage.error(errMsg(e)))
    .finally(() => (importing.value = false))
}

function uploadPackage() {
  if (!version.value.trim()) {
    ElMessage.warning('请填写版本号')
    return
  }
  if (!file.value) {
    ElMessage.warning('请选择 tar.gz 升级包')
    return
  }
  const body = new FormData()
  body.set('version', version.value.trim())
  body.set('arch', arch.value)
  body.set('file', file.value, file.value.name)
  uploading.value = true
  postForm<UpgradePackage>('/packages', body)
    .then(() => {
      ElMessage.success('升级包已上传')
      version.value = ''
      clearFile()
      return loadPackages()
    })
    .catch((e: unknown) => ElMessage.error(errMsg(e)))
    .finally(() => (uploading.value = false))
}

function removePackage(row: UpgradePackage) {
  ElMessageBox.confirm(`删除 ${row.version}（${row.arch}）？已被升级记录引用的包无法删除。`, '删除升级包', {
    type: 'warning',
    confirmButtonText: '删除',
    cancelButtonText: '取消',
  })
    .then(() => api.del(`/packages/${row.id}`))
    .then(() => {
      ElMessage.success('已删除')
      if (targetVersion.value === row.version && !packages.value.some((p) => p.id !== row.id && p.version === row.version)) {
        targetVersion.value = ''
      }
      return loadPackages()
    })
    .catch((e: unknown) => {
      if (e !== 'cancel' && e !== 'close') ElMessage.error(errMsg(e))
    })
}

function runUpgrade() {
  if (!targetVersion.value) {
    ElMessage.warning('请选择目标版本')
    return
  }
  if (!selected.value.length) {
    ElMessage.warning('请选择客户端')
    return
  }
  const ids = selected.value.map((c) => c.client_id)
  const label = archLabel(forceArch.value)
  const prompt = force.value
    ? `将 ${ids.length} 台客户端强制升级到 ${targetVersion.value}（${label}）？未上报架构的客户端也会收到升级包。客户端不支持升级时不会安装；架构选错会被客户端拒绝。离线客户端会在下次同步成功后开始。`
    : `将 ${ids.length} 台客户端升级到 ${targetVersion.value}？离线客户端会在下次同步成功后开始。`
  upgrading.value = true
  ElMessageBox.confirm(prompt, '升级客户端', {
    type: 'warning',
    confirmButtonText: '升级',
    cancelButtonText: '取消',
  })
    .then(() => {
      const body: { client_ids: string[]; version: string; force?: boolean; arch?: string } = {
        client_ids: ids,
        version: targetVersion.value,
      }
      if (force.value) {
        body.force = true
        body.arch = forceArch.value
      }
      return api.post<BatchUpgradeResult[]>('/upgrades/batch', body)
    })
    .then((rows) => {
      batchResult.value = rows ?? []
      const failed = batchResult.value.filter((r) => r.error).length
      ElMessage.success(failed ? `已提交，${failed} 台未开始` : '升级已提交')
      tableRef.value?.clearSelection()
      return loadTasks()
    })
    .catch((e: unknown) => {
      if (e !== 'cancel' && e !== 'close') ElMessage.error(errMsg(e))
    })
    .finally(() => (upgrading.value = false))
}

function cancelTask(row: UpgradeTask) {
  api
    .post(`/upgrades/${encodeURIComponent(row.id)}/cancel`)
    .then(() => {
      ElMessage.success('已取消')
      return loadTasks()
    })
    .catch((e: unknown) => ElMessage.error(errMsg(e)))
}

watch(targetVersion, () => {
  nextTick().then(selectFromQuery)
})

watch([force, forceArch], () => {
  tableRef.value?.clearSelection()
  selected.value = []
  nextTick().then(selectFromQuery)
})

onMounted(() => {
  load()
  timer = window.setInterval(() => {
    loadTasks().catch(() => undefined)
  }, 5000)
})
onUnmounted(() => window.clearInterval(timer))
</script>

<template>
  <div class="pg-page">
    <el-card shadow="never">
      <div class="pg-toolbar">
        <h2>客户端升级包</h2>
        <el-button type="primary" :loading="importing" @click="importRelease">导入最新 Release</el-button>
      </div>
      <p class="pg-muted" style="margin-top: 0">
        从
        <a href="https://github.com/wjzhangq/portguard/releases" target="_blank" rel="noopener noreferrer">GitHub Release</a>
        拉取 portguard 可执行文件。x86_64 记为 amd64，aarch64 记为 arm64，版本号是 tag 去掉开头的 v。客户端会直接运行下载到的文件。
      </p>
      <el-alert v-if="importResult" type="info" :closable="false" style="margin-bottom: 12px">
        <div v-for="item in importResult.results" :key="item.arch">
          {{ item.arch }}：{{ item.error || '已导入' }}
        </div>
      </el-alert>
      <p class="pg-muted">也可以手动上传 tar.gz，根目录需包含 portguard 和 pgctl。</p>
      <div class="pg-upload">
        <el-input v-model="version" placeholder="版本号，如 0.4.0" maxlength="64" style="width: 180px" />
        <el-select v-model="arch" style="width: 120px">
          <el-option label="amd64" value="amd64" />
          <el-option label="arm64" value="arm64" />
        </el-select>
        <el-upload
          ref="uploadRef"
          :auto-upload="false"
          :limit="1"
          accept=".gz,.tgz"
          :on-change="onFile"
          :on-remove="onRemove"
          :on-exceed="onExceed"
        >
          <el-button>选择文件</el-button>
        </el-upload>
        <el-button type="primary" :loading="uploading" @click="uploadPackage">上传</el-button>
      </div>
    </el-card>

    <el-card shadow="never" style="margin-top: 16px">
      <div class="pg-toolbar">
        <h2>升级包</h2>
        <el-button :loading="loading" @click="load">刷新</el-button>
      </div>
      <el-table v-loading="loading" :data="packages" row-key="id" empty-text="还没有升级包">
        <el-table-column label="版本" prop="version" width="140" />
        <el-table-column label="架构" prop="arch" width="100" />
        <el-table-column label="大小" width="110">
          <template #default="{ row }: { row: UpgradePackage }">{{ fmtBytes(row.size) }}</template>
        </el-table-column>
        <el-table-column label="文件" prop="filename" min-width="160" />
        <el-table-column label="SHA-256" min-width="160">
          <template #default="{ row }: { row: UpgradePackage }">
            <span class="pg-mono pg-muted">{{ row.sha256.slice(0, 12) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="上传者" prop="uploaded_by" width="120" />
        <el-table-column label="上传时间" width="170">
          <template #default="{ row }: { row: UpgradePackage }">{{ fmtTime(row.created_at) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="80" fixed="right">
          <template #default="{ row }: { row: UpgradePackage }">
            <el-button link type="danger" @click="removePackage(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-card shadow="never" style="margin-top: 16px">
      <div class="pg-toolbar">
        <h2>升级客户端</h2>
        <div style="display: flex; gap: 8px; align-items: center">
          <el-select v-model="targetVersion" placeholder="目标版本" clearable style="width: 180px">
            <el-option v-for="v in versions" :key="v" :label="v" :value="v" />
          </el-select>
          <el-checkbox v-model="force">强制升级</el-checkbox>
          <el-select v-if="force" v-model="forceArch" style="width: 110px">
            <el-option label="x86" value="amd64" />
            <el-option label="arm64" value="arm64" />
          </el-select>
          <el-button type="primary" :loading="upgrading" :disabled="!selected.length" @click="runUpgrade">
            升级所选（{{ selected.length }}）
          </el-button>
        </div>
      </div>
      <p v-if="force" class="pg-muted">
        未上报架构和版本的客户端也会推送，默认架构是 x86。客户端不支持升级时不会安装；架构选错会被客户端拒绝。
      </p>
      <el-table
        ref="tableRef"
        :data="approved"
        row-key="client_id"
        empty-text="没有已批准的客户端"
        @selection-change="onSelect"
      >
        <el-table-column type="selection" width="42" :selectable="canSelect" />
        <el-table-column label="客户端" min-width="200">
          <template #default="{ row }: { row: ClientView }">
            <div>{{ row.hostname || '-' }}</div>
            <div class="pg-mono pg-muted">{{ row.client_ip }}</div>
          </template>
        </el-table-column>
        <el-table-column label="架构" width="100">
          <template #default="{ row }: { row: ClientView }">{{ row.arch || '-' }}</template>
        </el-table-column>
        <el-table-column label="当前版本" width="120" prop="agent_version" />
        <el-table-column label="状态" width="90">
          <template #default="{ row }: { row: ClientView }">
            <el-tag size="small" :type="row.online ? 'success' : 'info'" effect="plain">{{ row.online ? '在线' : '离线' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="可升级" min-width="180">
          <template #default="{ row }: { row: ClientView }">
            <template v-if="force">
              <span v-if="!targetVersion" class="pg-muted">请选择目标版本</span>
              <span v-else-if="!hasPackage(row)" class="pg-muted">没有 {{ archLabel(forceArch) }} 的 {{ targetVersion }}</span>
              <span v-else>强制升级（{{ archLabel(forceArch) }}）</span>
            </template>
            <template v-else>
              <span v-if="!clientSupportsUpgrade(row.arch, row.capabilities)" class="pg-muted">不支持远程升级</span>
              <span v-else-if="!targetVersion" class="pg-muted">请选择目标版本</span>
              <span v-else-if="row.agent_version === targetVersion" class="pg-muted">已是该版本</span>
              <span v-else-if="!hasPackage(row)" class="pg-muted">没有 {{ row.arch }} 的 {{ targetVersion }}</span>
              <span v-else>可以升级</span>
            </template>
          </template>
        </el-table-column>
      </el-table>
      <el-alert v-if="batchResult.length" type="info" :closable="false" style="margin-top: 12px">
        <div v-for="r in batchResult" :key="r.client_id">
          {{ clientName(r.client_id) }}：{{ r.error || '已提交' }}
        </div>
      </el-alert>
    </el-card>

    <el-card shadow="never" style="margin-top: 16px">
      <div class="pg-toolbar">
        <h2>升级记录</h2>
      </div>
      <el-table :data="tasks" row-key="id" empty-text="还没有升级记录">
        <el-table-column label="客户端" min-width="160">
          <template #default="{ row }: { row: UpgradeTask }">{{ clientName(row.client_id) }}</template>
        </el-table-column>
        <el-table-column label="版本" min-width="160">
          <template #default="{ row }: { row: UpgradeTask }">{{ row.from_version || '-' }} → {{ row.to_version }}</template>
        </el-table-column>
        <el-table-column label="状态" width="110">
          <template #default="{ row }: { row: UpgradeTask }">
            <el-tag size="small" :type="upgradeStatusType[row.status] ?? 'info'" effect="plain">{{ upgradeLabel(row.status) }}</el-tag>
            <el-tag v-if="row.forced" size="small" effect="plain">强制</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="阶段" width="120">
          <template #default="{ row }: { row: UpgradeTask }">{{ row.stage || '-' }}</template>
        </el-table-column>
        <el-table-column label="操作者" prop="operator" width="120" />
        <el-table-column label="时间" width="170">
          <template #default="{ row }: { row: UpgradeTask }">{{ fmtTime(row.finished_at || row.sent_at || row.created_at) }}</template>
        </el-table-column>
        <el-table-column label="错误" min-width="160">
          <template #default="{ row }: { row: UpgradeTask }">
            <span class="pg-muted">{{ row.error || '-' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="80" fixed="right">
          <template #default="{ row }: { row: UpgradeTask }">
            <el-button v-if="row.status === 'queued'" link type="danger" @click="cancelTask(row)">取消</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>
  </div>
</template>

<style scoped>
.pg-upload {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  gap: 8px;
}
</style>
