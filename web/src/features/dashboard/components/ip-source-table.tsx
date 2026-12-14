import { Link } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import {
  StaticDataTable,
  type StaticDataTableColumn,
} from '@/components/data-table'
import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Progress } from '@/components/ui/progress'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { toIntlLocale } from '@/i18n/languages'
import { formatDateTimeStr, formatLogQuota, formatNumber } from '@/lib/format'

import type { IPBucket } from '../api'
import {
  summarizeSources,
  type SourceMetric,
  type SourceSummary,
} from '../lib/ip-sources'

export function IPSourceTable(props: {
  isAdmin: boolean
  byUser?: boolean
  rows: IPBucket[]
  locations: Record<string, string>
  startTime: number
  endTime: number
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const number = (v: number) => formatNumber(v, locale)
  const [metric, setMetric] = useState<SourceMetric>('quota')
  const [group, setGroup] = useState(props.byUser ? 'user' : 'ip')
  const [limit, setLimit] = useState(10)
  const [detailLimit, setDetailLimit] = useState(25)
  const [selected, setSelected] = useState<string>()
  const columns: Record<SourceMetric, string> = {
    quota: t('Cost'),
    requests: t('Requests'),
    token_used: t('Tokens'),
    errors: t('Errors'),
    rate: t('Error rate'),
  }
  const groups = useMemo(
    () =>
      summarizeSources(props.rows, (row) => {
        if (group === 'user') return String(row.user_id)
        if (group === 'location') return props.locations[row.ip] || ''
        return row.ip
      }).sort(
        (a, b) =>
          b[metric] - a[metric] || b.last - a.last || a.id.localeCompare(b.id)
      ),
    [props.rows, props.locations, metric, group]
  )
  const current = groups.find((g) => g.id === selected)
  const peak = groups[0]?.[metric] || 1
  const title = (row: SourceSummary) =>
    (group === 'user' ? row.entries[0].username : row.id) || t('Unknown')
  const stats: StaticDataTableColumn<SourceSummary>[] = [
    {
      id: 'requests',
      header: columns.requests,
      cell: (r) => number(r.requests),
    },
    {
      id: 'quota',
      header: columns.quota,
      cell: (r) => formatLogQuota(r.quota),
    },
    {
      id: 'tokens',
      header: columns.token_used,
      cell: (r) => number(r.token_used),
    },
    { id: 'errors', header: columns.errors, cell: (r) => number(r.errors) },
    { id: 'rate', header: columns.rate, cell: (r) => `${number(r.rate)}%` },
  ]
  const headings: Record<string, string> = {
    ip: t('IP Address'),
    ...(props.isAdmin ? { user: t('Username') } : {}),
    location: t('Location'),
  }
  const details = current
    ? summarizeSources(current.entries, (r) =>
        JSON.stringify([r.ip, r.user_id, r.token_name, r.model_name])
      ).sort((a, b) => b[metric] - a[metric])
    : []
  return (
    <div className='space-y-3'>
      <div className='flex flex-wrap justify-between gap-2'>
        <Tabs
          value={group}
          onValueChange={(value) => {
            setGroup(String(value))
            setSelected(undefined)
            setLimit(10)
          }}
        >
          <TabsList className='max-w-full flex-wrap group-data-horizontal/tabs:h-auto'>
            {Object.entries(headings).map(([key, label]) => (
              <TabsTrigger value={key} key={key}>
                {label}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
        <Tabs
          value={metric}
          onValueChange={(value) => setMetric(value as SourceMetric)}
        >
          <TabsList className='max-w-full flex-wrap group-data-horizontal/tabs:h-auto'>
            {Object.entries(columns).map(([key, label]) => (
              <TabsTrigger key={key} value={key}>
                {label}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
      </div>
      <StaticDataTable
        data={groups.slice(0, limit)}
        getRowKey={(r) => r.id}
        columns={(
          [
            {
              id: 'source',
              header: headings[group],
              cell: (r) => (
                <div className='min-w-40'>
                  <div className='flex items-center gap-1'>
                    <Button
                      variant='link'
                      className='h-auto max-w-72 px-0 text-left wrap-anywhere whitespace-normal'
                      aria-haspopup='dialog'
                      aria-expanded={selected === r.id}
                      onClick={() =>
                        setSelected(selected === r.id ? undefined : r.id)
                      }
                    >
                      {title(r)}
                    </Button>
                    {group === 'ip' && r.id && (
                      <CopyButton
                        value={r.id}
                        aria-label={t('Copy {{field}}', {
                          field: t('IP Address'),
                        })}
                      />
                    )}
                  </div>
                  <Progress
                    aria-label={columns[metric]}
                    value={(100 * r[metric]) / peak}
                  />
                </div>
              ),
            },
            {
              id: 'location',
              header: t('Location'),
              cell: (r) =>
                group === 'ip'
                  ? props.locations[r.id] || t('Unknown')
                  : number(
                      new Set(
                        r.entries
                          .map((e) => props.locations[e.ip])
                          .filter(Boolean)
                      ).size
                    ),
            },
            { id: 'users', header: t('Users'), cell: (r) => number(r.users) },
            { id: 'ips', header: t('Unique IPs'), cell: (r) => number(r.ips) },
            ...stats,
            {
              id: 'last',
              header: t('Last active'),
              cell: (r) => formatDateTimeStr(new Date(r.last * 1000)),
            },
          ] satisfies StaticDataTableColumn<SourceSummary>[]
        ).filter(
          (column) =>
            (props.isAdmin || column.id !== 'users') &&
            column.id !==
              (
                { ip: 'ips', user: 'users', location: 'location' } as Record<
                  string,
                  string
                >
              )[group]
        )}
      />
      {groups.length > limit && (
        <Button variant='outline' onClick={() => setLimit(limit + 25)}>
          {t('Load more')}
        </Button>
      )}
      {current && (
        <Dialog
          open
          title={title(current)}
          titleClassName='wrap-anywhere'
          onOpenChange={(open) => {
            if (!open) {
              setSelected(undefined)
              setDetailLimit(25)
            }
          }}
          contentClassName='sm:max-w-6xl'
          bodyClassName='space-y-3'
        >
          <p className='text-muted-foreground text-sm'>
            {formatDateTimeStr(new Date(current.first * 1000))} –{' '}
            {formatDateTimeStr(new Date(current.last * 1000))} · {t('Success')}{' '}
            {number(current.requests - current.errors)} · {t('Errors')}{' '}
            {number(current.errors)}
          </p>
          <StaticDataTable
            data={details.slice(0, detailLimit)}
            getRowKey={(r) => r.id}
            columns={(
              [
                {
                  id: 'ip',
                  header: t('IP Address'),
                  cell: ({ entries: [entry] }) =>
                    entry.ip ? (
                      <Link
                        className='text-primary underline'
                        to='/usage-logs/$section'
                        params={{ section: 'common' }}
                        search={{
                          ip: entry.ip,
                          username: props.isAdmin ? entry.username : undefined,
                          model: entry.model_name,
                          token: entry.token_name,
                          startTime: props.startTime,
                          endTime: props.endTime,
                        }}
                      >
                        {entry.ip}
                      </Link>
                    ) : (
                      t('Unknown')
                    ),
                },
                {
                  id: 'user',
                  header: t('Username'),
                  cell: (r) => r.entries[0].username,
                },
                {
                  id: 'token',
                  header: t('Token name'),
                  cell: (r) => r.entries[0].token_name,
                },
                {
                  id: 'model',
                  header: t('Model'),
                  cell: (r) => r.entries[0].model_name,
                },
                ...stats,
              ] satisfies StaticDataTableColumn<SourceSummary>[]
            ).filter((column) => props.isAdmin || column.id !== 'user')}
          />
          {details.length > detailLimit && (
            <Button
              variant='outline'
              onClick={() => setDetailLimit(detailLimit + 25)}
            >
              {t('Load more')}
            </Button>
          )}
        </Dialog>
      )}
    </div>
  )
}
