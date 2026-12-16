// Self-service types
export interface Access {
  id: number
  client_id: string
  client_ip: string
  server_name: string
  port: number
  target_type: 'ip' | 'mac'
  target_value: string
  created_at: string
  last_hit_at: string | null
  expires_at: string
  status: 'active' | 'pending' | 'failed'
  status_reason?: string
  auto_renew: boolean
}

export interface SelfHome {
  ip: string
  mac?: string
  accesses: Access[]
}

export interface Address {
  id: number
  target_type: 'ip' | 'mac'
  target_value: string
  label: string
  created_at: string
}

/** Address with the accesses granted to it; id is 0 for unsaved addresses. */
export interface AddressEntry extends Address {
  accesses: Access[]
}

export interface AddressList {
  ip: string
  mac?: string
  saved: AddressEntry[]
  unsaved: AddressEntry[]
}

export interface SelfServer {
  client_id: string
  client_ip: string
  name: string
}

export interface DenyPort {
  port: number
  mac_only: boolean
}

export interface SelfPorts {
  ip: string
  mac?: string
  ports: DenyPort[]
}

// Admin console types

export type Mode = 'deny' | 'allow' | 'monitor'
export type ExecStatus = 'applied' | 'pending' | 'diverged' | 'unknown'

export interface PortExec {
  port?: number
  status: ExecStatus
  detail?: string
}
export type SyncState = 'synced' | 'pending' | 'failed'
/** Admin approval of a client MAC (protocol.md 3); distinct from SyncState's "pending". */
export type Approval = 'pending' | 'approved' | 'rejected'

export interface Sampling {
  enabled?: boolean
  rate?: number
}

export interface Rule {
  ip?: string
  mac?: string
  comment?: string
  expires_at?: string
}

export interface PolicyPort {
  port: number
  mode?: Mode
  mac_only?: boolean
  whitelist?: Rule[]
  blacklist?: Rule[]
  sampling?: Sampling | null
}

export interface SampleConfig {
  max_sources_per_port?: number
  max_age?: string
  rate?: number
}

export interface Policy {
  default_mode?: Mode
  gateway_macs?: string[]
  sample?: SampleConfig
  ports?: PolicyPort[]
  public_whitelist?: Rule[]
  public_blacklist?: Rule[]
}

export interface LiveState {
  ready: boolean
  ports: unknown
  warnings: string[] | null
  remote: string
  boot_id: string
}

export interface Interface {
  name: string
  mac: string
  ipv4?: string[] | null
  bridge?: boolean
  kind?: string
}

export interface ClientTag {
  group_id: number
  group: string
  multi: boolean
  value_id: number
  value: string
}

export interface TagValue {
  id: number
  group_id: number
  name: string
  count: number
  created_at: string
}

export interface TagGroup {
  id: number
  name: string
  multi: boolean
  created_at: string
  values: TagValue[] | null
}

export interface ClientView {
  client_id: string
  mac: string
  approval: Approval
  approved_by: string
  approved_at: string | null
  client_ip: string
  machine_id: string
  hostname: string
  agent_version: string
  arch: string
  kernel: string
  interfaces: unknown
  capabilities: unknown
  protected_ports: number[] | null
  remote_addr: string
  remark: string
  self_service: boolean
  policy: Policy | null
  has_policy: boolean
  revision: number
  applied_revision: number
  acked_seq: number
  ssh_acked_seq: number
  ssh_dropped: number
  sync_error: string
  alert: string
  offline_reason: string
  created_at: string
  last_seen_at: string | null
  online: boolean
  sync_state: SyncState
  suspected_duplicates: string[] | null
  live?: LiveState | null
  gateway_macs?: string[]
  docker_nets?: string[]
  tags: ClientTag[] | null
}

export interface PortRow {
  port: number
  tcp?: boolean | null
  udp?: boolean | null
  open?: boolean | null
  mode: Mode | ''
  configured: boolean
  protected: boolean
  mac_only: boolean
  whitelist: number
  blacklist: number
  public_whitelist: number
  public_blacklist: number
  sampling: Sampling | null
  listen_since?: string | null
  closed_at?: string | null
  last_access?: string | null
  tcp_established?: number | null
  udp_flows?: number | null
  session_sources?: number | null
  gone?: boolean
  exec?: ExecStatus
  exec_detail?: string
  procs?: ProcRow[] | null
}

export interface ProcRow {
  port: number
  proto: string
  pid: number
  ppid: number
  name: string
  cmdline: string
  container: string | null
  via_proxy: boolean
}

export interface PortsResult {
  source: 'live' | 'server'
  revision: number
  ports: PortRow[] | null
  open_count: number | null
  procs_truncated?: boolean
  execution?: PortExec[]
  public_execution?: PortExec
}

/** Host-level lists returned alongside a port config; they apply to every port. */
export interface PublicLists {
  whitelist: Rule[]
  blacklist: Rule[]
}

export interface PortDetail {
  server: PolicyPort
  public?: PublicLists
  live: unknown
  pending: boolean
  live_error: string | null
}

export interface StatsPoint {
  ts: string
  allowed: number
  dropped: number
  blacklisted: number
}

export interface StatsSeries {
  port: number
  last_access?: string | null
  points: StatsPoint[] | null
}

export interface StatsResult {
  series: StatsSeries[] | null
}

export interface SampleRow {
  port: number
  ip: string
  mac?: string
  count: number
  blacklisted: boolean
  first_seen: string
  last_seen: string
}

export interface SamplesResult {
  type?: string
  total: number
  samples: SampleRow[] | null
}

export interface User {
  itcode: string
  is_admin: boolean
  created_at: string
  last_login_at: string | null
  last_login_ip: string
  application_count: number
  is_initial_admin: boolean
}

export interface SshEvent {
  id: number
  seq: number
  at: string
  result: 'success' | 'failure'
  user: string
  src_ip: string
  src_port: number
  method: string
  key_fingerprint: string
  reason: string
  sshd_pid: number
  received_at: string
}

export interface SshEventsPage {
  total: number
  dropped: number
  events: SshEvent[] | null
}

export type AccessKind = 'blacklist_drop' | 'whitelist_miss' | 'whitelist_accept'

export interface AccessEventRow {
  id: number
  port: number
  kind: AccessKind
  ip: string
  mac?: string
  samples: number
  sample_rate: number
  first_seen: string
  last_seen: string
  received_at: string
}

export interface SamplingHealth {
  available: boolean
  nflog_group: number | null
  access_rate: number
  access_events_enabled: boolean
  overruns: number
  reported_at: string
}

export interface AccessEventsPage {
  total: number
  dropped: number
  dropped_at: string | null
  sampling_health: SamplingHealth | null
  events: AccessEventRow[] | null
}

export interface SampleEventRow {
  id: number
  port: number
  ip: string
  mac?: string
  count: number
  blacklisted: number
  first_seen: string
  last_seen: string
  received_at: string
}

export interface SampleEventsPage {
  total: number
  dropped: number
  dropped_at: string | null
  events: SampleEventRow[] | null
}

export interface EgressDport {
  dport: number
  new_tcp: number
  new_udp: number
  established: number
}

export interface EgressSummary {
  interval_secs: number
  new_tcp: number
  new_udp: number
  established: number
  by_dport: EgressDport[] | null
  reported_at: string
}

export type EgressKind = 'ssh_brute_force' | 'long_conn'

export interface EgressEventRow {
  id: number
  seq: number
  kind: EgressKind
  dst: string
  dport: number
  count: number
  duration: number
  ts: string
  received_at: string
  client_id?: string
  hostname?: string
  remark?: string
  client_ip?: string
}

/** Long connections to one machine, destination IP and port, with durations added. */
export interface EgressProc {
  pid: number
  ppid: number
  name: string
  cmdline?: string
  container?: string
}

export interface LongConnGroup {
  client_id: string
  hostname: string
  remark: string
  client_ip: string
  dst: string
  dport: number
  duration: number
  count: number
  ts: string
  procs?: EgressProc[] | null
}

export interface EgressEventsPage {
  total: number
  dropped: number
  dropped_at: string | null
  summary?: EgressSummary | null
  events: EgressEventRow[] | null
  groups?: LongConnGroup[] | null
}

export interface UpgradePackage {
  id: number
  version: string
  arch: string
  sha256: string
  size: number
  filename: string
  uploaded_by: string
  created_at: string
}

/** Short-lived URL an operator copies and runs on the target machine. */
export interface PackageDownloadLink {
  url: string
  command: string
  sha256: string
  size: number
  version: string
  arch: string
  filename: string
  expires_at: string
}

export type UpgradeStatus = 'queued' | 'sent' | 'accepted' | 'restarting' | 'succeeded' | 'failed' | 'unknown' | 'canceled'

export interface UpgradeTask {
  id: string
  client_id: string
  package_id: number
  from_version: string
  to_version: string
  status: UpgradeStatus | string
  stage: string
  error: string
  operator: string
  forced: boolean
  created_at: string
  sent_at?: string | null
  finished_at?: string | null
}

export interface BatchUpgradeResult {
  client_id: string
  upgrade_id?: string
  error?: string
}

export interface GitHubImportItem {
  arch: string
  package?: UpgradePackage
  error?: string
}

export interface GitHubImport {
  tag: string
  version: string
  results: GitHubImportItem[]
}

export interface APIToken {
  id: number
  name: string
  itcode: string
  status: 'enabled' | 'disabled' | 'revoked' | 'expired'
  expires_at: string | null
  created_at: string
  last_used_at: string | null
}

export interface CreatedToken {
  id: number
  name: string
  token: string
}

export interface AuditEntry {
  id: number
  ts: string
  actor: string
  client_id: string
  action: string
  detail: unknown
  ok: boolean
}

export interface AuditPage {
  total: number
  items: AuditEntry[] | null
}

export interface ProcHit {
  pid: number
  ppid: number
  name: string
  cmdline: string
  container: string | null
  start_time: string
}

export interface ProcNameResult {
  name: string
  installed: 'yes' | 'unknown'
  running: boolean
  truncated: boolean
  uptime_secs?: number
  start_time?: string
  procs: ProcHit[]
}

export interface ProcMachine {
  client_id: string
  hostname: string
  remark: string
  client_ip: string
  mac: string
  online: boolean
  status: 'ok' | 'offline' | 'unsupported' | 'error'
  error?: string
  results?: ProcNameResult[]
}

export interface ProcFindReport {
  names: string[]
  machines: ProcMachine[]
}

export interface MetricsRow {
  client_id: string
  hostname: string
  client_ip: string
  remark: string
  mac: string
  online: boolean
  interval_secs: number
  supports_metrics: boolean
  supports_interval: boolean
  collected_at: string | null
  load1: number | null
  load5: number | null
  load15: number | null
  mem_usage: number | null
  gpu_usage: number | null
  disk_usage: number | null
  rx_bytes_today: number | null
  tx_bytes_today: number | null
}

export interface MetricsFS {
  mount: string
  fstype: string
  dev: string
  size_bytes: number
  used_bytes: number
  avail_bytes: number
}

export interface MetricsBlock {
  name: string
  size_bytes: number
}

export interface MetricsNIC {
  name: string
  rx_bytes: number
  tx_bytes: number
  rx_bps: number | null
  tx_bps: number | null
}

export interface MetricsGPU {
  index: number
  name: string
  mem_total_bytes: number
  mem_used_bytes: number
  power_watts: number | null
  power_limit_watts: number | null
}

export interface MetricsDetail {
  client_id: string
  collected_at: string
  load1: number
  load5: number
  load15: number
  cpu_usage: number | null
  mem_usage: number | null
  mem_total_bytes: number
  mem_available_bytes: number
  swap_total_bytes: number
  swap_free_bytes: number
  disk_usage: number | null
  disk_hardware_bytes: number
  disk_size_bytes: number
  disk_used_bytes: number
  disk_avail_bytes: number
  disk_read_bps: number | null
  disk_write_bps: number | null
  gpu_usage: number | null
  rx_bytes: number
  tx_bytes: number
  rx_bps: number | null
  tx_bps: number | null
  rx_bytes_today: number
  tx_bytes_today: number
  day: string
  boot_id: string
  filesystems: MetricsFS[]
  block_devices: MetricsBlock[]
  nics: MetricsNIC[]
  gpus: MetricsGPU[]
}
