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

const byteUnits = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB']

/** Formats a byte count through PiB. Null and non-finite values become an em dash. */
export function fmtBytesLong(n: number | null | undefined): string {
  if (n == null || !Number.isFinite(n) || n < 0) return '—'
  let v = n
  let i = 0
  while (v >= 1024 && i < byteUnits.length - 1) {
    v /= 1024
    i++
  }
  if (i === 0) return `${Math.round(v)} B`
  return `${v.toFixed(1)} ${byteUnits[i]}`
}

/** Formats a 0–1 fraction as a percent. */
export function fmtPct(v: number | null | undefined): string {
  if (v == null || !Number.isFinite(v)) return '—'
  return `${(v * 100).toFixed(1)}%`
}

/** Formats a byte-per-second rate. */
export function fmtRate(v: number | null | undefined): string {
  if (v == null || !Number.isFinite(v)) return '—'
  return `${fmtBytesLong(v)}/s`
}
