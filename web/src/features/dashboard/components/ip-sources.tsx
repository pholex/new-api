import { useQuery } from '@tanstack/react-query'
import { Activity, Globe, Users, TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { toIntlLocale } from '@/i18n/languages'
import { formatDateTimeStr, formatNumber } from '@/lib/format'
import { ROLE } from '@/lib/roles'
import { getRollingDateRange } from '@/lib/time'
import { useAuthStore } from '@/stores/auth-store'

import { getIPSources } from '../api'
import { sourceTrends } from '../lib/ip-sources'
import type { DashboardChartPreferences, DashboardFilters } from '../types'
import { IPSourceTable } from './ip-source-table'
import { ModelsFilter } from './models/models-filter-dialog'
import { StatCard } from './ui/stat-card'

function recentDay(): DashboardFilters & {
  start_timestamp: Date
  end_timestamp: Date
} {
  const { start, end } = getRollingDateRange(1)
  return {
    start_timestamp: start,
    end_timestamp: end,
    time_granularity: 'hour',
  }
}

export default function IPSources(props: {
  byUser?: boolean
  preferences: DashboardChartPreferences
}) {
  const { t, i18n } = useTranslation()
  const user = useAuthStore((state) => state.auth.user)
  const isAdmin = (user?.role ?? 0) >= ROLE.ADMIN
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language) ?? 'en'
  const [filters, setFilters] = useState(recentDay)
  const start = filters.start_timestamp
  const end = filters.end_timestamp
  const params = {
    start_timestamp: Math.floor(start.getTime() / 1000),
    end_timestamp: Math.floor(end.getTime() / 1000),
    ip: filters.ip,
    ...(isAdmin && filters.username ? { username: filters.username } : {}),
    lang: locale.startsWith('zh') ? 'zh-CN' : locale.split('-')[0],
  }
  const query = useQuery({
    queryKey: ['ip-sources', user?.id, isAdmin, params],
    queryFn: () => getIPSources(params, isAdmin),
    gcTime: 0,
    retry: false,
  })
  const rows = query.data?.rows ?? []
  const daily = filters.time_granularity !== 'hour'
  const trend = query.data
    ? sourceTrends(
        rows,
        params.start_timestamp,
        params.end_timestamp,
        daily,
        !isAdmin
      )
    : []
  const description = daily ? t('Daily') : t('Hourly')
  const cards = [
    {
      title: t('Unique IPs'),
      icon: Globe,
      value: new Set(rows.map((r) => r.ip).filter(Boolean)).size,
      points: trend.map((b) => b.ips.size),
    },
    {
      title: isAdmin ? t('Users') : t('Models'),
      icon: Users,
      value: new Set(rows.map((r) => (isAdmin ? r.user_id : r.model_name)))
        .size,
      points: trend.map((b) => b.users.size),
    },
    {
      title: t('Requests'),
      icon: Activity,
      value: rows.reduce((sum, r) => sum + r.count + r.errors, 0),
      points: trend.map((b) => b.requests),
    },
    {
      title: t('Errors'),
      icon: TriangleAlert,
      value: rows.reduce((sum, r) => sum + r.errors, 0),
      points: trend.map((b) => b.errors),
    },
  ]
  return (
    <div className='space-y-4'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='text-muted-foreground text-sm wrap-anywhere'>
          {[
            `${formatDateTimeStr(start)} – ${formatDateTimeStr(end)}`,
            isAdmin ? filters.username : undefined,
            filters.ip,
          ]
            .filter(Boolean)
            .join(' · ')}
        </div>
        <div className='flex gap-2'>
          <Button variant='outline' onClick={() => setFilters(recentDay())}>
            {t('Last 24 hours')}
          </Button>
          <ModelsFilter
            showIP
            preferences={{ ...props.preferences, defaultTimeRangeDays: 1 }}
            titleKey='Source IP analytics'
            descriptionKey='Select a range of up to 31 days'
            hideWeek
            currentFilters={filters}
            onFilterChange={(next) => setFilters({ ...recentDay(), ...next })}
            onReset={() => setFilters(recentDay())}
          />
        </div>
      </div>
      {query.isPending && <LoadingState />}
      {query.isError && (
        <ErrorState
          description={query.error.message}
          onRetry={() => void query.refetch()}
        />
      )}
      {query.data && rows.length === 0 && <EmptyState title={t('No data')} />}
      {query.data && rows.length > 0 && (
        <>
          <div className='grid gap-4 rounded-xl border p-4 sm:grid-cols-2 xl:grid-cols-4'>
            {cards.map((card) => (
              <StatCard
                key={card.title}
                title={card.title}
                icon={card.icon}
                value={formatNumber(card.value, locale)}
                description={description}
                sparkline={card.points}
              />
            ))}
          </div>
          <IPSourceTable
            key={JSON.stringify([user?.id, isAdmin, params])}
            isAdmin={isAdmin}
            byUser={isAdmin && props.byUser}
            rows={rows}
            locations={query.data.locations}
            startTime={start.getTime()}
            endTime={end.getTime()}
          />
        </>
      )}
    </div>
  )
}
