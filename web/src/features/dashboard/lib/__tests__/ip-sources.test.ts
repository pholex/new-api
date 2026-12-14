import { expect, it } from 'vitest'

import { sourceTrends, summarizeSources } from '../ip-sources'

it('counts distinct sources across hours without treating missing addresses as IPs', () => {
  const row = {
    user_id: 1,
    username: 'alice',
    model_name: 'alpha',
    token_name: 'example',
    ip: '2001:db8::1',
    created_at: 3600,
    first_seen: 3601,
    last_seen: 3610,
    count: 2,
    errors: 1,
    quota: 10,
    token_used: 4,
  }
  const rows = [
    row,
    { ...row, ip: '', user_id: 2 },
    {
      ...row,
      created_at: 10800,
      first_seen: 10801,
      last_seen: 10802,
      errors: 0,
    },
  ]
  expect(summarizeSources(rows, (r) => r.ip)[0]).toMatchObject({
    first: 3601,
    last: 10802,
    users: 1,
    requests: 5,
    rate: 20,
    quota: 20,
    token_used: 8,
  })
  const hours = sourceTrends(rows, 3601, 10900, false)
  expect(hours.map((v) => v.ips.size)).toEqual([1, 0, 1])
  expect(sourceTrends(rows, 3601, 10900, true)[0].users.size).toBe(2)
})
