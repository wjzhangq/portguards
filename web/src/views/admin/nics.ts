// NIC display rules for the admin client list and detail page.
// Agents report every non-loopback interface. Addresses worth seeing are the
// ones with an IPv4 address that were not created by Docker. The rest stays
// one click away. Bridge detection prefers an explicit flag and otherwise
// uses Linux naming conventions (br0, vmbr0, docker0, br-<12 hex>, ...).

export interface NicView {
  key: string
  name: string
  mac: string
  ips: string[]
  bridge: boolean
  docker: boolean
}

const bridgeName = /^(docker0|docker_gwbridge|br\d+|virbr\d*|vmbr\d+|bridge\d*)$/i
const dockerBridge = /^br-[0-9a-f]{12}$/i

function asRecord(v: unknown): Record<string, unknown> | null {
  if (!v || typeof v !== 'object' || Array.isArray(v)) return null
  return v as Record<string, unknown>
}

function readIPs(v: unknown): string[] {
  const list = typeof v === 'string' ? [v] : Array.isArray(v) ? v : []
  return list.filter((x): x is string => typeof x === 'string').map((s) => s.trim()).filter(Boolean)
}

function isDockerName(name: string): boolean {
  return /^docker/i.test(name) || /^veth/i.test(name) || dockerBridge.test(name)
}

function isBridgeName(name: string): boolean {
  return bridgeName.test(name) || /^br-/i.test(name)
}

function toView(rec: Record<string, unknown>, index: number): NicView | null {
  if (typeof rec.name !== 'string' || rec.name.trim() === '') return null
  const name = rec.name.trim()
  const kind = typeof rec.kind === 'string' ? rec.kind : typeof rec.type === 'string' ? rec.type : ''
  const mac = typeof rec.mac === 'string' ? rec.mac : ''
  return {
    key: `${name}:${mac}:${index}`,
    name,
    mac,
    ips: readIPs(rec.ipv4),
    bridge: rec.bridge === true || kind.toLowerCase() === 'bridge' || isBridgeName(name),
    docker: isDockerName(name),
  }
}

/** Split reported interfaces into the rows to show and the rows to fold. */
export function splitNics(raw: unknown): { shown: NicView[]; folded: NicView[] } {
  const shown: NicView[] = []
  const folded: NicView[] = []
  if (!Array.isArray(raw)) return { shown, folded }
  raw.forEach((item, index) => {
    const rec = asRecord(item)
    const view = rec ? toView(rec, index) : null
    if (!view) return
    if (view.ips.length > 0 && !view.docker) shown.push(view)
    else folded.push(view)
  })
  return { shown, folded }
}

/** Noun phrase for the fold control, without the 还有 / 收起 prefix. */
export function foldedPhrase(nics: NicView[]): string {
  const docker = nics.reduce((n, nic) => n + (nic.docker ? 1 : 0), 0)
  const noIP = nics.length - docker
  if (docker > 0 && noIP > 0) return `${nics.length} 个网卡（${noIP} 个无 IP，${docker} 个 Docker）`
  if (docker > 0) return `${docker} 个 Docker 网卡`
  return `${noIP} 个无 IP 网卡`
}

/** Text used by the client-list search box. */
export function nicSearchText(raw: unknown): string {
  const { shown, folded } = splitNics(raw)
  return [...shown, ...folded].flatMap((n) => [n.name, n.mac, ...n.ips]).join(' ')
}
