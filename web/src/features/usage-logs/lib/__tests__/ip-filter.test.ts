import { expect, it } from 'vitest'

import { buildSearchParams } from '../filter'
import { buildApiParams } from '../utils'

it('passes a source IP through the common log search without granting admin scope', () => {
  const ip = '2001:db8::123'
  const searchParams = buildSearchParams({ ip, username: 'other' }, 'common')
  const params = buildApiParams({
    page: 1,
    pageSize: 20,
    searchParams,
    isAdmin: false,
  })
  expect(params.ip).toEqual(ip)
  expect(params.username).toBeUndefined()
})
