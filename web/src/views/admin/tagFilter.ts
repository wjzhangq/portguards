import type { ClientView } from '@/types'

/** One group's filter: a value id, or clients with nothing in that group. */
export type TagPick = number | 'none'

export function valueCount(rows: ClientView[], groupId: number, valueId: number): number {
  return rows.filter((c) => (c.tags ?? []).some((t) => t.group_id === groupId && t.value_id === valueId)).length
}

export function unsetCount(rows: ClientView[], groupId: number): number {
  return rows.filter((c) => !(c.tags ?? []).some((t) => t.group_id === groupId)).length
}

export function matchesTags(c: ClientView, filter: Record<number, TagPick>): boolean {
  for (const key of Object.keys(filter)) {
    const groupId = Number(key)
    const sel = filter[groupId]
    const has = (c.tags ?? []).filter((t) => t.group_id === groupId)
    if (sel === 'none') {
      if (has.length > 0) return false
    } else if (!has.some((t) => t.value_id === sel)) {
      return false
    }
  }
  return true
}

export function tagSearchText(c: ClientView): string {
  return (c.tags ?? []).map((t) => `${t.group} ${t.value}`).join(' ')
}
