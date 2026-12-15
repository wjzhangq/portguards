import type { ProcRow } from '@/types'

export interface ProcGroup {
  name: string
  count: number
  procs: ProcRow[]
  container: string
  showContainer: boolean
  showProxy: boolean
  mixedContainer: boolean
  mixedProxy: boolean
  mixedProto: boolean
}

function uniform(procs: ProcRow[], pick: (p: ProcRow) => string): { value: string; mixed: boolean } {
  const first = pick(procs[0])
  const mixed = procs.some((p) => pick(p) !== first)
  return { value: mixed ? '' : first, mixed }
}

function toGroup(name: string, rows: ProcRow[]): ProcGroup {
  const procs = [...rows].sort((a, b) => a.pid - b.pid)
  const container = uniform(procs, (p) => p.container ?? '')
  const proxy = uniform(procs, (p) => (p.via_proxy ? '1' : ''))
  const proto = uniform(procs, (p) => p.proto)
  return {
    name,
    count: procs.length,
    procs,
    container: container.value,
    showContainer: container.value !== '',
    showProxy: proxy.value === '1',
    mixedContainer: container.mixed,
    mixedProxy: proxy.mixed,
    mixedProto: proto.mixed,
  }
}

/** One line of listener names. A repeated name includes its count. */
export function procSummary(procs: ProcRow[] | null | undefined): string {
  return groupProcs(procs)
    .map((g) => (g.count > 1 ? `${g.name} ×${g.count}` : g.name))
    .join(', ')
}

/** Collapse listeners that share a process name. Order follows the first sighting. */
export function groupProcs(procs: ProcRow[] | null | undefined): ProcGroup[] {
  const order: string[] = []
  const buckets = new Map<string, ProcRow[]>()
  for (const p of procs ?? []) {
    const name = p.name || '(unnamed)'
    let bucket = buckets.get(name)
    if (!bucket) {
      bucket = []
      buckets.set(name, bucket)
      order.push(name)
    }
    bucket.push(p)
  }
  return order.map((name) => toGroup(name, buckets.get(name) ?? []))
}
