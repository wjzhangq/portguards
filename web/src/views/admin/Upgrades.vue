<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox, type TableInstance, type UploadFile, type UploadInstance } from 'element-plus'
import { api, errMsg, postForm } from '@/api'
import { fmtBytes, fmtTime } from '@/format'
import type { BatchUpgradeResult, ClientView, GitHubImport, PackageDownloadLink, UpgradePackage, UpgradeTask } from '@/types'
import { archLabel, clientSupportsUpgrade, upgradeBlockReason, upgradeLabel, upgradeStatusType } from './upgrade'
import { clientLabel } from './clientLabel'
import ClientName from './ClientName.vue'

const maxPackageBytes = 64 * 1024 * 1024
const route = useRoute()
const packages = ref<UpgradePackage[]>([])
const clients = ref<ClientView[]>([])
const tasks = ref<UpgradeTask[]>([])
const loading = ref(false)
const importing = ref(false)
const uploading = ref(false)
const upgrading = ref(false)
const file = ref<File | null>(null)
const targetVersion = ref('')
const force = ref(false)
const selected = ref<ClientView[]>([])
const batchResult = ref<BatchUpgradeResult[]>([])
const importResult = ref<GitHubImport | null>(null)
const manualOpen = ref(false)
const manualLoading = ref(false)
const manual = ref<PackageDownloadLink | null>(null)
const uploadRef = ref<UploadInstance>()
const tableRef = ref<TableInstance>()
let appliedQuery = false
let clientsLoaded = false
let timer = 0

const versions = computed(() => [...new Set(packages.value.map((p) => p.version))])
const detected = computed(() => (file.value ? detectArchive(file.value.name) : null))
const approved = computed(() => clients.value.filter((c) => c.approval === 'approved'))
const clientByID = computed(() => new Map(clients.value.map((c) => [c.client_id, c])))

function hasPackage(c: ClientView): boolean {
  return packages.value.some((p) => p.version === targetVersion.value && p.arch === c.arch)
}

function canSelect(c: ClientView): boolean {
  if (!targetVersion.value || !hasPackage(c) || !clientSupportsUpgrade(c.arch, c.capabilities)) return false
  if (force.value) return true
  return c.agent_version !== targetVersion.value
}

function clientName(id: string): string {
  const c = clientByID.value.get(id)
  return c ? clientLabel(c) : id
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

function detectArchive(name: string): { version: string; arch: string } | null {
  const base = name.split(/[/\\]/).pop() ?? ''
  let stem = base
  if (stem.endsWith('.tar.gz')) stem = stem.slice(0, -'.tar.gz'.length)
  else if (stem.endsWith('.tgz')) stem = stem.slice(0, -'.tgz'.length)
  else return null
  const m = /^portguard-v([0-9A-Za-z][0-9A-Za-z._+-]*)-(x86_64|aarch64)-unknown-linux-musl$/.exec(stem)
  if (!m || m[1].length > 64) return null
  return { version: m[1], arch: m[2] === 'x86_64' ? 'amd64' : 'arm64' }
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
  if (!file.value) {
    ElMessage.warning('请选择 tar.gz 发布包')
    return
  }
  const body = new FormData()
  body.set('file', file.value, file.value.name)
  uploading.value = true
  postForm<UpgradePackage>('/packages', body)
    .then((pkg) => {
      ElMessage.success(`已上传 ${pkg.version}（${pkg.arch}）`)
      if (!targetVersion.value) targetVersion.value = pkg.version
      clearFile()
      return loadPackages()
    })
    .catch((e: unknown) => ElMessage.error(errMsg(e)))
    .finally(() => (uploading.value = false))
}

function openManual(row: UpgradePackage) {
  manual.value = null
  manualOpen.value = true
  manualLoading.value = true
  api
    .post<PackageDownloadLink>(`/packages/${row.id}/download-link`)
    .then((res) => {
      manual.value = res
    })
    .catch((e: unknown) => {
      ElMessage.error(errMsg(e))
      manualOpen.value = false
    })
    .finally(() => {
      manualLoading.value = false
    })
}

function copyText(text: string) {
  const done = () => ElMessage.success('已复制')
  const fail = () => ElMessage.error('复制失败')
  if (navigator.clipboard?.writeText) {
    navigator.clipboard.writeText(text).then(done).catch(() => (copyByTextarea(text) ? done() : fail()))
    return
  }
  if (copyByTextarea(text)) done()
  else fail()
}

function copyByTextarea(text: string): boolean {
  const el = document.createElement('textarea')
  el.value = text
  el.setAttribute('readonly', '')
  el.style.position = 'fixed'
  el.style.left = '-9999px'
  document.body.appendChild(el)
  el.select()
  let ok = false
  try {
    ok = document.execCommand('copy')
  } catch {
    ok = false
  }
  document.body.removeChild(el)
  return ok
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
  const prompt = force.value
    ? `向 ${ids.length} 台客户端重新安装 ${targetVersion.value}？只对已支持远程升级的客户端生效。离线客户端会在下次同步成功后开始。`
    : `将 ${ids.length} 台客户端升级到 ${targetVersion.value}？离线客户端会在下次同步成功后开始。`
  upgrading.value = true
  ElMessageBox.confirm(prompt, '升级客户端', {
    type: 'warning',
    confirmButtonText: '升级',
    cancelButtonText: '取消',
  })
    .then(() => {
      const body: { client_ids: string[]; version: string; force?: boolean } = {
        client_ids: ids,
        version: targetVersion.value,
      }
      if (force.value) body.force = true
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

watch(force, () => {
  tableRef.value?.clearSelection()
  selected.value = []
  nextTick().then(selectFromQuery)
})

onMounted(() => {
  load()
  timer = window.setInterval(() => {
    Promise.all([loadTasks(), loadClients()]).catch(() => undefined)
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
        拉取失败时，上传发布页里的
        <span class="pg-mono">portguard-v版本-架构.tar.gz</span>。服务端解出其中的 portguard，并从文件名识别版本号。x86_64 记为 amd64，aarch64 记为 arm64。下发给客户端的仍是可执行文件。
      </p>
      <el-alert v-if="importResult" type="info" :closable="false" style="margin-bottom: 12px">
        <div v-for="item in importResult.results" :key="item.arch">
          {{ item.arch }}：{{ item.error || '已导入' }}
        </div>
      </el-alert>
      <div class="pg-upload">
        <el-upload
          ref="uploadRef"
          :auto-upload="false"
          :limit="1"
          accept=".gz,.tgz"
          :on-change="onFile"
          :on-remove="onRemove"
          :on-exceed="onExceed"
        >
          <el-button>选择 tar.gz</el-button>
        </el-upload>
        <span v-if="detected" class="pg-muted">识别为 {{ detected.version }} · {{ detected.arch }}</span>
        <span v-else-if="file" class="pg-muted">将按压缩包内的目录名识别版本</span>
        <el-button type="primary" :loading="uploading" @click="uploadPackage">上传</el-button>
      </div>
    </el-card>

    <el-card shadow="never" style="margin-top: 16px">
      <div class="pg-toolbar">
        <h2>升级包</h2>
        <el-button :loading="loading" @click="load">刷新</el-button>
      </div>
      <p class="pg-muted">
        远程升级不可用时，点「下载」复制链接或命令，再到目标机器上执行。链接 1 小时内有效，最多下载 3 次。
      </p>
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
        <el-table-column label="操作" width="140" fixed="right">
          <template #default="{ row }: { row: UpgradePackage }">
            <el-button link type="primary" @click="openManual(row)">下载</el-button>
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
          <el-checkbox v-model="force">重新安装当前版本</el-checkbox>
          <el-button type="primary" :loading="upgrading" :disabled="!selected.length" @click="runUpgrade">
            升级所选（{{ selected.length }}）
          </el-button>
        </div>
      </div>
      <p v-if="force" class="pg-muted">
        允许选择已经是目标版本的客户端，再装一次。不能跳过架构检查，也不能升级不支持远程升级的客户端。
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
            <ClientName stacked :hostname="row.hostname" :remark="row.remark" />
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
            <span v-if="!clientSupportsUpgrade(row.arch, row.capabilities)" class="pg-muted">{{ upgradeBlockReason(row.arch, row.capabilities) }}</span>
            <span v-else-if="!targetVersion" class="pg-muted">请选择目标版本</span>
            <span v-else-if="!hasPackage(row)" class="pg-muted">没有 {{ archLabel(row.arch) }} 的 {{ targetVersion }}</span>
            <span v-else-if="row.agent_version === targetVersion && !force" class="pg-muted">已是该版本</span>
            <span v-else-if="force && row.agent_version === targetVersion">重新安装 {{ targetVersion }}</span>
            <span v-else>可以升级</span>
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
          <template #default="{ row }: { row: UpgradeTask }">
            <ClientName
              stacked
              :hostname="clientByID.get(row.client_id)?.hostname || row.client_id"
              :remark="clientByID.get(row.client_id)?.remark"
            />
          </template>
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

    <el-dialog v-model="manualOpen" title="手动下载" width="640">
      <div v-loading="manualLoading">
        <p class="pg-muted">
          复制链接，或复制下面的命令到目标机器上执行。命令会下载文件、校验 SHA-256，然后运行
          <span class="pg-mono">./portguard.new --version</span>。版本正确后，用这个文件替换正在运行的 portguard 并重启服务。
        </p>
        <template v-if="manual">
          <p class="pg-muted">{{ manual.version }} · {{ manual.arch }} · {{ fmtTime(manual.expires_at) }} 前有效</p>
          <el-input :model-value="manual.url" readonly />
          <div class="pg-manual-actions">
            <el-button @click="copyText(manual.url)">复制链接</el-button>
          </div>
          <el-input :model-value="manual.command" type="textarea" :rows="4" readonly class="pg-manual-cmd" />
          <div class="pg-manual-actions">
            <el-button type="primary" @click="copyText(manual.command)">复制命令</el-button>
          </div>
        </template>
      </div>
    </el-dialog>
  </div>
</template>

<style scoped>
.pg-upload {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  gap: 8px;
}
.pg-manual-actions {
  display: flex;
  justify-content: flex-end;
  margin: 8px 0 12px;
}
.pg-manual-cmd :deep(.el-textarea__inner) {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
}
</style>
