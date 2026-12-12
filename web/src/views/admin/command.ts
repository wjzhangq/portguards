import { ElMessage, ElMessageBox } from 'element-plus'
import { api, ApiError, errMsg } from '@/api'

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

/**
 * Sends a modifying command to a client. When the client answers need_force,
 * the user is asked to confirm and the same command is resent with force=true.
 * Resolves true on success, false when it failed or the user cancelled.
 */
export function runCmd(clientId: string, cmd: string, args: CmdArgs): Promise<boolean> {
  const path = `/clients/${encodeURIComponent(clientId)}/cmd`
  return api
    .post(path, { cmd, args })
    .then(() => true)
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
            .post(path, { cmd, args: { ...args, force: true } })
            .then(() => true)
            .catch((e2: unknown) => {
              showErr(e2)
              return false
            }),
        )
        .catch(() => false)
    })
}
