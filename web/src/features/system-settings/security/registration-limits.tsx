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
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'

import { FormNavigationGuard } from '../components/form-navigation-guard'
import { SettingsForm } from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'
import {
  registrationLimitsSchema,
  type RegistrationLimits,
} from './lib/registration-limits'

export function RegistrationLimitsSection(props: {
  raw: string
  active: boolean
}) {
  const { t } = useTranslation()
  let parsed: unknown
  try {
    parsed = JSON.parse(props.raw)
  } catch {
    parsed = null
  }
  const config = registrationLimitsSchema.safeParse(parsed)
  if (!config.success) return <p role='alert'>{t('Failed to load settings')}</p>
  return (
    <RegistrationLimitsForm
      key={props.raw}
      defaults={config.data}
      active={props.active}
    />
  )
}

function RegistrationLimitsForm(props: {
  defaults: RegistrationLimits
  active: boolean
}) {
  const { t } = useTranslation()
  const update = useUpdateOption()
  const form = useForm<RegistrationLimits>({
    resolver: zodResolver(registrationLimitsSchema),
    defaultValues: props.defaults,
    mode: 'onChange',
  })
  const { isDirty, isValid } = form.formState
  const save = form.handleSubmit((values) => {
    if (!isDirty || update.isPending) return
    update.mutate(
      { key: 'RegistrationLimits', value: JSON.stringify(values) },
      { onSuccess: () => form.reset(values) }
    )
  })
  const fields: [keyof RegistrationLimits, string][] = [
    ['network_day', t('Attempts per subnet (IPv4 /24, IPv6 /64) in 24 hours')],
    ['site_minute', t('Site-wide attempts per minute')],
    ['ip_short', t('Attempts per IP in 10 minutes')],
    ['ip_day', t('Attempts per IP in 24 hours')],
    ['email_hour', t('Attempts per email address per hour')],
    ['created_ip', t('Accounts per IP in 24 hours')],
    ['created_browser', t('Accounts per browser cookie in 24 hours')],
    ['created_site', t('Site-wide accounts in 24 hours')],
  ]
  return (
    <SettingsSection title={t('Registration limits')}>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Public password registration uses rolling windows. Failed attempts count. Account limits count only created accounts.'
        )}
      </p>
      {!props.active && (
        <p role='status' className='text-destructive text-sm'>
          {t(
            'Redis registration limits are inactive. Saved limits will apply when enabled.'
          )}
        </p>
      )}
      <FormNavigationGuard when={isDirty} />
      <Form {...form}>
        <SettingsForm onSubmit={save} noValidate>
          <SettingsPageFormActions
            onSave={save}
            onReset={() => form.reset()}
            isSaving={update.isPending}
            isResetDisabled={!isDirty}
            isSaveDisabled={!isDirty || !isValid}
          />
          {fields.map(([name, label]) => (
            <FormField
              key={name}
              control={form.control}
              name={name}
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{label}</FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      type='number'
                      min={1}
                      max={100000}
                      step={1}
                      required
                      disabled={update.isPending}
                      value={field.value ?? ''}
                      onChange={(event) =>
                        field.onChange(
                          event.target.value === ''
                            ? null
                            : event.target.valueAsNumber
                        )
                      }
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
          ))}
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
