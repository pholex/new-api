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
import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Button } from '@/components/ui/button'
import { handleServerError } from '@/lib/handle-server-error'
import { ROLE } from '@/lib/roles'
import { AuthOperationError } from '@/lib/secure-verification'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import { emailFirstKey } from '../api'
import { isUserDeleted, USER_STATUS } from '../constants'
import type { User } from '../types'
import { useUsers } from './users-provider'

export function FirstKeyAction({ user }: { user: User }) {
  const { t } = useTranslation()
  const isRoot = useAuthStore(
    (state) => state.auth.user?.role === ROLE.SUPER_ADMIN
  )
  const { setOpen, setCurrentRow } = useUsers()
  if (
    !isRoot ||
    user.api_key_count !== 0 ||
    user.status !== USER_STATUS.ENABLED ||
    isUserDeleted(user)
  ) {
    return null
  }
  if (!user.email?.trim()) {
    return (
      <span className='text-muted-foreground text-xs'>{t('No email')}</span>
    )
  }
  return (
    <Button
      variant='link'
      size='xs'
      onClick={() => {
        setCurrentRow(user)
        setOpen('first-key')
      }}
    >
      {t('Create for user')}
    </Button>
  )
}

export function UsersFirstKeyDialog({ user }: { user: User }) {
  const { t } = useTranslation()
  const { setOpen, triggerRefresh, requestVerification, verificationActive } =
    useUsers()
  const [pending, setPending] = useState(false)
  const client = useQueryClient()
  const email = user.email
  const recipient = t(
    'Create an API key for {{username}} (#{{id}}) and send the full key to {{email}}?',
    {
      username: user.username,
      id: user.id,
      email,
    }
  )

  async function handleConfirm() {
    if (!email || pending) return
    setPending(true)
    try {
      const proof = await requestVerification({
        scope: 'admin.user.first_key.email',
        context: { user_id: user.id, email },
        title: t('Create API key for user'),
        description: recipient,
      })
      if (!proof) return
      requireServerSuccess(
        await emailFirstKey(user.id, email, proof.proof_token)
      )
      toast.success(t('API key created and email accepted for delivery'))
      void client.invalidateQueries({ queryKey: ['users'] })
      setOpen(null)
      triggerRefresh()
    } catch (error) {
      handleServerError(
        AuthOperationError.from(error),
        t('Failed to create and email API key')
      )
      triggerRefresh()
      setOpen(null)
    } finally {
      setPending(false)
    }
  }

  return (
    <ConfirmDialog
      open={!verificationActive}
      onOpenChange={(open) => {
        if (!open && !pending) setOpen(null)
      }}
      title={t('Create API key for user')}
      desc={
        <div className='space-y-2 break-words'>
          <p>{recipient}</p>
          <p>
            {t(
              'This key uses the default group and the user’s balance. It has no expiration date or separate spending limit.'
            )}
          </p>
        </div>
      }
      confirmText={pending ? t('Sending...') : t('Create and email')}
      isLoading={pending}
      disabled={!email || user.api_key_count !== 0}
      handleConfirm={handleConfirm}
    />
  )
}
