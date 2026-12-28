import { describe, expect, it } from 'vitest'
import { pageStatusFor } from './usePageStatus'

describe('pageStatusFor', () => {
  it('calls a page gone only when the API said so', () => {
    expect(pageStatusFor(0)).toBe(200)
    expect(pageStatusFor(40410)).toBe(200)
    expect(pageStatusFor(41001)).toBe(410)
    expect(pageStatusFor(40400)).toBe(404)
    expect(pageStatusFor(40000)).toBe(404)
    expect(pageStatusFor(42900)).toBe(429)
    for (const outage of [50320, 50000, -1, 502]) {
      expect(pageStatusFor(outage), String(outage)).toBe(503)
    }
  })
})
