import { describe, expect, test } from 'bun:test'
import { fmtDate, isAuthError, parseTTL } from './utils'

describe('utils', () => {
  test('fmtDate formats timestamps', () => {
    expect(fmtDate('2026-01-02T03:04:05Z')).toBe('2026-01-02 03:04:05 UTC')
    expect(fmtDate(undefined)).toBe('-')
  })
  test('isAuthError detects auth failures', () => {
    expect(isAuthError('authentication_error: bad token')).toBe(true)
    expect(isAuthError('HTTP 401')).toBe(true)
    expect(isAuthError('server_error')).toBe(false)
  })
  test('parseTTL clamps invalid values', () => {
    expect(parseTTL('720')).toBe(720)
    expect(parseTTL('-1')).toBe(0)
    expect(parseTTL('abc')).toBe(0)
  })
})
