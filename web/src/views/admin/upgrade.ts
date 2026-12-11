import type { UpgradeStatus } from '@/types'

export const upgradeStatusText: Record<string, string> = {
  queued: '排队中',
  sent: '已下发',
  restarting: '重启中',
  succeeded: '成功',
  failed: '失败',
  unknown: '结果未知',
  canceled: '已取消',
}

export const upgradeStatusType: Record<string, 'info' | 'warning' | 'success' | 'danger'> = {
  queued: 'info',
  sent: 'warning',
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
