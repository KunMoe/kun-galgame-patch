import { describe, expect, it } from 'vitest'
import { isRecordRoute } from './recordRoute'

describe('isRecordRoute', () => {
  it('takes an id and nothing else', () => {
    for (const id of ['1', '1604', '2147483647']) {
      expect(isRecordRoute({ params: { id } }), id).toBe(true)
    }
    for (const id of ['$id', 'abc', '0', '-1', '1.5', '1e3', '007', '12345678901', '', undefined]) {
      expect(isRecordRoute({ params: { id } }), String(id)).toBe(false)
    }
  })
})
