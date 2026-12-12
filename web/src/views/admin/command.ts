import { ElMessage, ElMessageBox } from 'element-plus'
import { api, ApiError, errMsg } from '@/api'
import type { PortExec } from '@/types'

export interface CmdArgs {
  scope?: 'host' | 'port'
  port?: number
  [key: string]: unknown
}

const errHints: Record<string, string> = {
  offline: '客户端不在线',
  timeout: '客户端响应超时，已改为同步下发',
  no_policy: '客户端尚未上报策略',
}

function showErr(e: unknown) {
  if (e instanceof ApiError && errHints[e.code]) {
    ElMessage.error(`${errHints[e.code]}：${e.message}`)
  } else {
    ElMessage.error(errMsg(e))
  }
}

interface CmdOutcome {
  offline?: boolean
  execution?: PortExec[]
  public_execution?: PortExec
}

function noteExec(out: CmdOutcome) {
  const rows = out.execution ?? []
  const pub = out.public_execution
  const bad: string[] = []
  for (const row of rows) {
    if (row.status === 'diverged') bad.push(`端口 ${row.port ?? ''}：${row.detail ?? '未按配置执行'}`)
  }
  if (pub?.status === 'diverged') bad.push(`公共名单：${pub.detail ?? '未按配置执行'}`)
  if (bad.length) {
    ElMessage.warning(bad.slice(0, 3).join('；'))
    return
  }
  const pending = out.offline || rows.some((r) => r.status === 'pending') || pub?.status === 'pending'
  if (pending) {
    ElMessage.success('已保存，待客户端执行')
    return
  }
  if (rows.length > 0 && rows.every((r) => r.status === 'applied')) {
    ElMessage.success('客户端已执行')
    return
  }
  ElMessage.success('已提交')
}

/**
 * Sends a modifying command to a client. When the client answers need_force,
 * the user is asked to confirm and the same command is resent with force=true.
 * Resolves true on success, false when it failed or the user cancelled.
 */
export function runCmd(clientId: string, cmd: string, args: CmdArgs): Promise<boolean> {
  const path = `/clients/${encodeURIComponent(clientId)}/cmd`
  const done = (out: CmdOutcome) => {
    noteExec(out)
    return true
  }
  return api
    .post<CmdOutcome>(path, { cmd, args })
    .then(done)
    .catch((e: unknown) => {
      if (!(e instanceof ApiError) || e.code !== 'need_force') {
        showErr(e)
        return false
      }
      return ElMessageBox.confirm(e.message, '需要确认', {
        type: 'warning',
        confirmButtonText: '强制执行',
        cancelButtonText: '取消',
      })
        .then(() =>
          api
            .post<CmdOutcome>(path, { cmd, args: { ...args, force: true } })
            .then(done)
            .catch((e2: unknown) => {
              showErr(e2)
              return false
            }),
        )
        .catch(() => false)
    })
}
