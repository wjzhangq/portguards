/** Preferred machine label: the admin alias, then the hostname, then an address. */
export function clientLabel(c: { remark?: string; hostname?: string; client_ip?: string; mac?: string }): string {
  const remark = c.remark?.trim() ?? ''
  if (remark) return remark
  const host = c.hostname?.trim() ?? ''
  if (host) return host
  return c.client_ip || c.mac || '-'
}
