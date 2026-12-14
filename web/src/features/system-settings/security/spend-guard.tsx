/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormField,
  FormItem,
  FormLabel,
  FormControl,
  FormDescription,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Progress } from '@/components/ui/progress'
import { useDebounce } from '@/hooks/use-debounce'
import { toIntlLocale } from '@/i18n/languages'
import { api } from '@/lib/api'
import { formatFixedUSD } from '@/lib/currency'
import { formatNumber, formatPercent } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'

import { FormDirtyIndicator } from '../components/form-dirty-indicator'
import { FormNavigationGuard } from '../components/form-navigation-guard'
import { SettingsCard } from '../components/settings-card'
import { SettingsForm } from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'

const scopes = [
  'platform_hour',
  'platform_day',
  'user_day',
  'key_hour',
  'key_day',
] as const
type Scope = (typeof scopes)[number]
type Config = Record<`${Scope}_cents`, number> & {
  video_concurrency: number
  warning_percent: number
  critical_percent: number
  email: string
}
type Snapshot = {
  config: Config
  enabled: boolean
  usage:
    | ({ hour_reset: number; day_reset: number } & Partial<
        Record<Scope, number>
      >)
    | null
}

function guardQuery(user: string, token: string) {
  return {
    queryKey: ['spend-guard', user, token],
    queryFn: async () => {
      const response = await api.get<{
        success: boolean
        message: string
        data: Snapshot
      }>('/api/option/spend_guard', {
        params: { user_id: user || undefined, token_id: token || undefined },
      })
      return requireServerSuccess(response.data).data
    },
    staleTime: 5000,
  }
}

function GuardUsage(props: { labels: Record<Scope, string> }) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [user, setUser] = useState('')
  const [token, setToken] = useState('')
  const selectedUser = useDebounce(user, 300)
  const selectedToken = useDebounce(token, 300)
  const query = useQuery({
    ...guardQuery(selectedUser, selectedToken),
    placeholderData: keepPreviousData,
    refetchInterval: 15000,
  })
  const data = query.data
  const loading =
    selectedUser !== user || selectedToken !== token || query.isPlaceholderData
  const usage = query.isError ? null : data?.usage
  const resets = new Intl.DateTimeFormat(locale, {
    timeZone: 'Asia/Tokyo',
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
  })
  const selectId = (value: string, update: (id: string) => void) => {
    if (
      !value ||
      (/^[1-9]\d*$/.test(value) && Number.isSafeInteger(Number(value)))
    ) {
      update(value)
    }
  }
  return (
    <SettingsCard
      title={t('Usage')}
      description={t(
        'Includes reservations. Refreshes every 15 seconds. Enter numeric IDs only, never API keys.'
      )}
      className='shadow-none'
    >
      <div className='flex flex-wrap items-end gap-3'>
        <Label className='grid gap-2'>
          {t('User ID')}
          <Input
            inputMode='numeric'
            value={user}
            onChange={(e) => selectId(e.target.value, setUser)}
          />
        </Label>
        <Label className='grid gap-2'>
          {t('Token ID')}
          <Input
            inputMode='numeric'
            value={token}
            onChange={(e) => selectId(e.target.value, setToken)}
          />
        </Label>
        <Button
          type='button'
          variant='outline'
          disabled={query.isFetching}
          onClick={() => void query.refetch()}
        >
          {t('Refresh')}
        </Button>
      </div>
      <div className='mt-4 grid gap-4 sm:grid-cols-2' aria-busy={loading}>
        {loading && <LoadingState inline />}
        {!loading && !usage && (
          <p role='status' className='text-muted-foreground text-sm'>
            {t('Usage unavailable')}
          </p>
        )}
        {!loading &&
          usage &&
          data &&
          scopes.map((scope) => {
            const total = usage[scope]
            if (total == null) return null
            const limit = data.config[`${scope}_cents`] * 10000
            const ratio = total / limit
            const reset = scope.endsWith('_hour')
              ? usage.hour_reset
              : usage.day_reset
            const label = props.labels[scope]
            return (
              <div
                key={scope}
                className='space-y-2 rounded-lg border p-4 text-sm tabular-nums'
              >
                <div className='flex flex-wrap items-center justify-between gap-2'>
                  <span className='font-medium'>{label}</span>
                  {total >= limit && (
                    <StatusBadge
                      label={t('Limit reached')}
                      variant='danger'
                      copyable={false}
                    />
                  )}
                </div>
                <div className='flex flex-wrap justify-between gap-2'>
                  <span>
                    {formatFixedUSD(total / 1e6, locale)} /{' '}
                    {formatFixedUSD(limit / 1e6, locale)}
                  </span>
                  <strong>{formatPercent(ratio * 100)}</strong>
                </div>
                <Progress
                  aria-label={label}
                  value={Math.min(100, ratio * 100)}
                  className={
                    total >= limit
                      ? '[&_[data-slot=progress-indicator]]:bg-destructive'
                      : undefined
                  }
                />
                <div className='text-muted-foreground flex flex-wrap justify-between gap-2 text-xs'>
                  <span>
                    {t('Remaining')}{' '}
                    {formatFixedUSD(Math.max(0, limit - total) / 1e6, locale)}
                  </span>
                  <span>
                    {t('Resets at {{time}} JST', {
                      time: resets.format(reset * 1000),
                    })}
                  </span>
                </div>
              </div>
            )
          })}
      </div>
    </SettingsCard>
  )
}

function GuardEditor(props: { config: Config; labels: Record<Scope, string> }) {
  const { t } = useTranslation()
  const update = useUpdateOption()
  const cfg = props.config
  const defaults = {
    platform_hour: String(cfg.platform_hour_cents / 100),
    platform_day: String(cfg.platform_day_cents / 100),
    user_day: String(cfg.user_day_cents / 100),
    key_hour: String(cfg.key_hour_cents / 100),
    key_day: String(cfg.key_day_cents / 100),
    warning_percent: String(cfg.warning_percent),
    critical_percent: String(cfg.critical_percent),
    video_concurrency: String(cfg.video_concurrency),
    email: cfg.email,
  }
  const form = useForm({ values: defaults })
  const dirty = form.formState.isDirty
  const save = form.handleSubmit((values) => {
    if (Number(values.warning_percent) >= Number(values.critical_percent)) {
      form.setError('critical_percent', {
        message: t('Critical must be higher than warning.'),
      })
      return
    }
    const config: Config = {
      ...cfg,
      video_concurrency: Number(values.video_concurrency),
      warning_percent: Number(values.warning_percent),
      critical_percent: Number(values.critical_percent),
      email: values.email.trim(),
    }
    for (const scope of scopes) {
      config[`${scope}_cents`] = Math.round(Number(values[scope]) * 100)
    }
    update.mutate(
      { key: 'SpendGuardConfig', value: JSON.stringify(config) },
      { onSuccess: () => form.reset(values) }
    )
  })
  const numbers = [
    ...scopes.map((name) => ({
      name,
      label: props.labels[name],
      max: 1000000,
      step: 0.01,
    })),
    {
      name: 'video_concurrency',
      label: t('Concurrent videos per user'),
      max: 1000,
      step: 1,
    },
    {
      name: 'warning_percent',
      label: t('Warning alert (%)'),
      max: 99,
      step: 1,
    },
    {
      name: 'critical_percent',
      label: t('Critical alert (%)'),
      max: 100,
      step: 1,
    },
  ] as const
  return (
    <SettingsCard
      title={t('Limits and alerts')}
      description={t(
        'USD limits apply to all keys and users. Saving changes keeps current usage.'
      )}
      className='shadow-none'
    >
      <FormDirtyIndicator isDirty={dirty} />
      <FormNavigationGuard when={dirty} />
      <Form {...form}>
        <SettingsForm noValidate onSubmit={save}>
          <SettingsPageFormActions
            onSave={save}
            isSaving={update.isPending}
            isSaveDisabled={!dirty}
            onReset={() => form.reset()}
            isResetDisabled={!dirty}
          />
          {numbers.map(({ name, label, step, max }) => (
            <FormField
              key={name}
              control={form.control}
              name={name}
              rules={{
                validate: (value) =>
                  ((step === 1 ? /^\d+$/ : /^\d+(\.\d{1,2})?$/).test(value) &&
                    Number(value) >= step &&
                    Number(value) <= max) ||
                  t(
                    'Enter a value from {{min}} to {{max}} in steps of {{step}}.',
                    {
                      min: formatNumber(step),
                      max: formatNumber(max),
                      step: formatNumber(step),
                    }
                  ),
              }}
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{label}</FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      type='number'
                      disabled={update.isPending}
                      min={step}
                      max={max}
                      step={step}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
          ))}
          <FormField
            name='email'
            control={form.control}
            rules={{
              validate: (value) =>
                !value.trim() ||
                /^[^\s@,;]+@[^\s@,;]+$/.test(value.trim()) ||
                t('Invalid email address'),
            }}
            render={({ field }) => (
              <FormItem className='lg:col-span-2'>
                <FormLabel>{t('Notification Email')}</FormLabel>
                <FormControl>
                  <Input
                    {...field}
                    type='email'
                    disabled={update.isPending}
                    maxLength={254}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Leave blank to use root notification settings. This address applies only to spending alerts.'
                  )}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
        </SettingsForm>
      </Form>
    </SettingsCard>
  )
}

export function SpendGuardSection() {
  const { t } = useTranslation()
  const query = useQuery(guardQuery('', ''))
  if (!query.data) {
    if (query.isError) {
      return (
        <ErrorState
          title={t('Failed to load settings')}
          onRetry={() => void query.refetch()}
        />
      )
    }
    return <LoadingState />
  }
  const labels = {
    platform_hour: t('Platform / hour'),
    platform_day: t('Platform / day'),
    user_day: t('User / day'),
    key_hour: t('API key / hour'),
    key_day: t('API key / day'),
  }
  const enabled = query.data.enabled
  return (
    <SettingsSection title={t('Spending guard')}>
      <div className='flex flex-wrap items-center gap-2 text-sm'>
        <StatusBadge
          variant={enabled ? 'success' : 'neutral'}
          label={enabled ? t('Enabled') : t('Disabled')}
          copyable={false}
        />
        <span className='text-muted-foreground'>
          {t('Activation is controlled by SPEND_GUARD_ENABLED on the server.')}
        </span>
      </div>
      {enabled && <GuardUsage labels={labels} />}
      <GuardEditor config={query.data.config} labels={labels} />
    </SettingsSection>
  )
}
