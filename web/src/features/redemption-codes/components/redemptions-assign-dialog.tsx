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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  Combobox,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
} from '@/components/ui/combobox'
import { searchUsers } from '@/features/users/api'
import { isUserDeleted, USER_STATUS } from '@/features/users/constants'
import { useDebounce } from '@/hooks/use-debounce'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'

import { assignRedemption } from '../api'
import type { Redemption } from '../types'
import { useRedemptions } from './redemptions-provider'

type Recipient = { id: number; label: string }

export function RedemptionsAssignDialog({ code }: { code: Redemption }) {
  const { t } = useTranslation()
  const { setOpen, triggerRefresh } = useRedemptions()
  const client = useQueryClient()
  const quota = formatQuotaWithCurrency(code.quota, {
    abbreviate: false,
    digitsLarge: 6,
    digitsSmall: 6,
  })
  const [recipient, setRecipient] = useState<Recipient | null>(null)
  const [input, setInput] = useState('')
  const query = input.trim()
  const keyword = useDebounce(query, 250)
  const users = useQuery({
    queryKey: ['users', 'redemption', keyword],
    enabled: !recipient && keyword === query,
    queryFn: async () => {
      const result = requireServerSuccess(
        await searchUsers({
          keyword,
          status: String(USER_STATUS.ENABLED),
          page_size: 20,
        })
      )
      return (result.data?.items ?? [])
        .filter(
          (user) => user.status === USER_STATUS.ENABLED && !isUserDeleted(user)
        )
        .map(({ id, username }) => ({ id, label: `${username} (#${id})` }))
    },
  })
  const assignment = useMutation({
    mutationFn: async (user: Recipient) =>
      requireServerSuccess(
        await assignRedemption(code.id, user.id, code.quota)
      ),
    onSuccess: () => {
      toast.success(t('Redemption code assigned'))
      setOpen(null)
      void client.invalidateQueries({ queryKey: ['users'] })
    },
    onError: (error) => {
      handleServerError(error, t('Failed to assign redemption code'))
      setOpen(null)
    },
    onSettled: triggerRefresh,
  })
  const loading = keyword !== query || users.isLoading
  let empty = t('No results found')
  if (users.isError) empty = t('Failed to load users')
  if (loading) empty = t('Loading...')
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => {
        if (!open && !assignment.isPending) setOpen(null)
      }}
      title={t('Assign to user')}
      desc={t(
        'Code #{{id}} ({{name}}) will be marked as used and {{quota}} will be credited immediately. This cannot be undone.',
        {
          id: code.id,
          name: code.name,
          quota,
        }
      )}
      confirmText={
        assignment.isPending ? t('Processing...') : t('Confirm assignment')
      }
      isLoading={assignment.isPending}
      disabled={!recipient}
      handleConfirm={() => {
        if (recipient && !assignment.isPending) assignment.mutate(recipient)
      }}
    >
      <Combobox<Recipient>
        items={loading ? [] : (users.data ?? [])}
        filter={null}
        value={recipient}
        disabled={assignment.isPending}
        inputValue={input}
        itemToStringLabel={(user) => user.label}
        isItemEqualToValue={(left, right) => left.id === right.id}
        onInputValueChange={(value, details) => {
          if (
            details.reason === 'input-change' ||
            details.reason === 'input-clear'
          ) {
            setRecipient(null)
            setInput(value)
          }
        }}
        onValueChange={(user) => {
          setRecipient(user)
          setInput(user?.label ?? '')
        }}
      >
        <ComboboxInput
          className='w-full'
          aria-label={t('User')}
          placeholder={t('Search by username, email or user ID')}
          showTrigger={false}
        />
        <ComboboxContent>
          <ComboboxEmpty>{empty}</ComboboxEmpty>
          <ComboboxList>
            {(user: Recipient) => (
              <ComboboxItem key={user.id} value={user}>
                {user.label}
              </ComboboxItem>
            )}
          </ComboboxList>
        </ComboboxContent>
      </Combobox>
      {recipient && (
        <p className='text-sm font-medium break-words'>
          {t('Credit {{quota}} to {{user}}', {
            quota,
            user: recipient.label,
          })}
        </p>
      )}
    </ConfirmDialog>
  )
}
