import type { Approval, ExecStatus, Mode, SyncState } from '@/types'

export const approvalText: Record<Approval, string> = {
  pending: '待审批',
  approved: '已批准',
  rejected: '已拒绝',
}

export const approvalType: Record<Approval, 'warning' | 'success' | 'danger'> = {
  pending: 'warning',
  approved: 'success',
  rejected: 'danger',
}

export const syncText: Record<SyncState, string> = {
  synced: '已同步',
  pending: '待同步',
  failed: '同步失败',
}

export const syncType: Record<SyncState, 'success' | 'warning' | 'danger'> = {
  synced: 'success',
  pending: 'warning',
  failed: 'danger',
}

export const modeText: Record<Mode, string> = {
  deny: '拒绝（仅白名单放行）',
  allow: '放行',
  monitor: '监控（黑名单 / 采样）',
}

export const modes: Mode[] = ['deny', 'allow', 'monitor']

export const execText: Record<ExecStatus, string> = {
  applied: '已生效',
  pending: '待执行',
  diverged: '不一致',
  unknown: '未确认',
}

export const execType: Record<ExecStatus, 'success' | 'warning' | 'danger' | 'info'> = {
  applied: 'success',
  pending: 'warning',
  diverged: 'danger',
  unknown: 'info',
}

export const macRe = /^([0-9A-Fa-f]{2}[:-]){5}[0-9A-Fa-f]{2}$/

/** List kind a mode accepts: deny ports carry a whitelist, monitor ports a blacklist. */
export function listKind(m: Mode): 'whitelist' | 'blacklist' | null {
  return m === 'deny' ? 'whitelist' : m === 'monitor' ? 'blacklist' : null
}

/**
 * Host-level public lists apply to every port and carry no mode coupling, so a
 * host may hold both at once and they survive port mode changes.
 */
export const hostListText: Record<'whitelist' | 'blacklist', string> = {
  whitelist: '公共白名单',
  blacklist: '公共黑名单',
}

export const hostListKinds: ('whitelist' | 'blacklist')[] = ['whitelist', 'blacklist']
