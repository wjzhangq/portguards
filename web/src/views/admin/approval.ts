import { ElMessage, ElMessageBox } from 'element-plus'
import { api, errMsg } from '@/api'
import type { ClientView } from '@/types'

export type ApprovalAction = 'approve' | 'reject' | 'revoke'

const actionText: Record<ApprovalAction, { title: string; button: string; done: string; warn: string }> = {
  approve: { title: '批准客户端', button: '批准', done: '已批准', warn: '批准后该机器将同步策略并上报数据。MAC 可被伪造，请先核对以下信息。' },
  reject: { title: '拒绝客户端', button: '拒绝', done: '已拒绝', warn: '拒绝后该机器的连接会被断开，重连也会被拒绝。' },
  revoke: { title: '撤销批准', button: '撤销', done: '已撤销批准', warn: '撤销后该机器会被断开，重连后重新进入待审批。策略保留。' },
}

function identityLines(c: ClientView): string {
  return [
    ...(c.remark ? [`别名：${c.remark}`] : []),
    `主机名：${c.hostname || '-'}`,
    `MAC：${c.mac || '-'}`,
    `IP：${c.client_ip || '-'}`,
    `machine_id：${c.machine_id || '-'}`,
    `连接地址：${c.remote_addr || '-'}`,
  ].join('\n')
}

/** Confirms with the client's identity and applies the approval action. Resolves true when done. */
export function changeApproval(c: ClientView, action: ApprovalAction): Promise<boolean> {
  const t = actionText[action]
  return ElMessageBox.confirm(`${t.warn}\n\n${identityLines(c)}`, t.title, {
    type: action === 'approve' ? 'info' : 'warning',
    confirmButtonText: t.button,
    cancelButtonText: '取消',
    customStyle: { whiteSpace: 'pre-line' },
  })
    .then(() => api.post(`/clients/${encodeURIComponent(c.client_id)}/${action}`))
    .then(() => {
      ElMessage.success(t.done)
      return true
    })
    .catch((e: unknown) => {
      if (e !== 'cancel' && e !== 'close') ElMessage.error(errMsg(e))
      return false
    })
}
