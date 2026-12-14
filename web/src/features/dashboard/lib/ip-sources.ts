import type { IPBucket } from '../api'

export type SourceMetric =
  | 'requests'
  | 'quota'
  | 'token_used'
  | 'errors'
  | 'rate'
export function summarizeSources(
  rows: IPBucket[],
  key: (row: IPBucket) => string
) {
  const groups = new Map<string, IPBucket[]>()
  for (const row of rows) {
    const id = key(row)
    const list = groups.get(id)
    if (list) list.push(row)
    else groups.set(id, [row])
  }
  return Array.from(groups, ([id, entries]) => {
    let first = Infinity,
      last = 0,
      requests = 0,
      errors = 0,
      quota = 0,
      tokenUsed = 0
    const users = new Set<number>()
    const ips = new Set<string>()
    for (const row of entries) {
      first = Math.min(first, row.first_seen)
      last = Math.max(last, row.last_seen)
      requests += row.count + row.errors
      errors += row.errors
      quota += row.quota
      tokenUsed += row.token_used
      users.add(row.user_id)
      if (row.ip) ips.add(row.ip)
    }
    return {
      id,
      entries,
      first,
      last,
      requests,
      errors,
      quota,
      token_used: tokenUsed,
      users: users.size,
      ips: ips.size,
      rate: requests ? (100 * errors) / requests : 0,
    }
  })
}
export type SourceSummary = ReturnType<typeof summarizeSources>[number]

export function sourceTrends(
  rows: IPBucket[],
  start: number,
  end: number,
  daily: boolean,
  countModels = false
) {
  const interval = daily ? 86400 : 3600
  const floor = (time: number) => Math.floor(time / interval)
  const buckets = Array.from({ length: floor(end) - floor(start) + 1 }, () => ({
    ips: new Set<string>(),
    users: new Set<number | string>(),
    requests: 0,
    errors: 0,
  }))
  for (const row of rows) {
    const bucket = buckets[floor(row.created_at) - floor(start)]
    if (!bucket) continue
    if (row.ip) bucket.ips.add(row.ip)
    bucket.users.add(countModels ? row.model_name : row.user_id)
    bucket.requests += row.count + row.errors
    bucket.errors += row.errors
  }
  return buckets
}
