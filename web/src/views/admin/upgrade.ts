import type { UpgradeStatus } from '@/types'

export const upgradeStatusText: Record<string, string> = {
  queued: '排队中',
  sent: '已下发',
  accepted: '已接受',
  restarting: '重启中',
  succeeded: '成功',
  failed: '失败',
  unknown: '结果未知',
  canceled: '已取消',
}

export const upgradeStatusType: Record<string, 'info' | 'warning' | 'success' | 'danger'> = {
  queued: 'info',
  sent: 'warning',
  accepted: 'warning',
  restarting: 'warning',
  succeeded: 'success',
  failed: 'danger',
  unknown: 'info',
  canceled: 'info',
}

export function upgradeLabel(status: UpgradeStatus | string): string {
  return upgradeStatusText[status] ?? status
}

/** Shown arch. The wire value stays amd64; operators call that build x86. */
export function archLabel(arch: string): string {
  if (arch === 'amd64') return 'x86'
  return arch || '-'
}

/** A client can be upgraded only after it has reported arch and capabilities.upgrade. */
export function clientSupportsUpgrade(arch: string, capabilities: unknown): boolean {
  if (arch !== 'amd64' && arch !== 'arm64') return false
  if (!capabilities || typeof capabilities !== 'object') return false
  return (capabilities as { upgrade?: unknown }).upgrade === true
}

function upgradeUnavailable(capabilities: unknown): string {
  if (!capabilities || typeof capabilities !== 'object') return ''
  const reason = (capabilities as { upgrade_unavailable?: unknown }).upgrade_unavailable
  return typeof reason === 'string' ? reason : ''
}

/** Why the upgrade button is unavailable. Empty when the client can be upgraded. */
export function upgradeBlockReason(arch: string, capabilities: unknown): string {
  if (clientSupportsUpgrade(arch, capabilities)) return ''
  const reason = upgradeUnavailable(capabilities)
  if (reason) return `不支持远程升级：${reason}`
  if (arch !== 'amd64' && arch !== 'arm64') return '未报告架构或不支持远程升级'
  return '不支持远程升级'
}
