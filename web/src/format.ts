const pad = (n: number) => String(n).padStart(2, '0')

/** Formats an RFC 3339 timestamp as local "YYYY-MM-DD HH:mm:ss"; empty or zero times give "-". */
export function fmtTime(v?: string | null): string {
  if (!v || v.startsWith('0001-01-01')) return '-'
  const d = new Date(v)
  if (Number.isNaN(d.getTime())) return '-'
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

export const itcodeRe = /^[A-Za-z0-9._-]{1,64}$/

/** Formats a byte count as B, KiB, or MiB. */
export function fmtBytes(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KiB`
  return `${(n / 1024 / 1024).toFixed(1)} MiB`
}
