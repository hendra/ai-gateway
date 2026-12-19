export function fmtDate(s?: string): string {
  return s ? s.replace('T', ' ').replace('Z', ' UTC') : '-'
}

export function isAuthError(message: string): boolean {
  const m = message.toLowerCase()
  return m.includes('authentication') || m.includes('unauthorized') || m.includes('401')
}

export function parseTTL(v: string): number {
  const n = Number(v)
  if (!Number.isFinite(n) || n < 0) return 0
  return Math.floor(n)
}

export function matchesFilter(haystack: string[], needle: string): boolean {
  const q = needle.trim().toLowerCase()
  if (!q) return true
  return haystack.some(v => (v || '').toLowerCase().includes(q))
}
