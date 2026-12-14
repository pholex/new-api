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
import {
  SecureVerificationDialog,
  useSecureVerification,
} from '@/features/auth/secure-verification'
import { handleServerError } from '@/lib/handle-server-error'
import { AuthOperationError } from '@/lib/secure-verification'
import { createServerError } from '@/lib/server-error-message'

import { rotateApiKey } from '../api'
import { useApiKeys } from './api-keys-provider'

export function ApiKeysRotateDialog() {
  const { t } = useTranslation()
  const { open, setOpen, currentRow, clearKeyCache } = useApiKeys()
  const verification = useSecureVerification()
  const client = useQueryClient()
  const [pending, setPending] = useState(false)
  const title = t('Rotate API key')
  const description = t(
    'The current key for “{{name}}” (ID {{id}}) will stop working immediately. Quota, permissions and history will be preserved.',
    { name: currentRow?.name, id: currentRow?.id }
  )

  const rotate = async () => {
    if (!currentRow || pending) return
    const id = currentRow.id
    setPending(true)
    setOpen(null)
    try {
      const proof = await verification.requestVerification({
        scope: 'token.rotate',
        context: { token_id: id },
        title,
        description,
      })
      if (!proof) return
      try {
        const result = await rotateApiKey(id, proof.proof_token)
        if (!result.success) {
          throw createServerError(result, t('Failed to rotate API key.'))
        }
        toast.success(
          t('API key rotated. Copy the new key and update your clients.')
        )
      } finally {
        // A lost response can still mean the server committed the rotation.
        clearKeyCache()
        client.removeQueries({ queryKey: ['chat-active-key'] })
        void client.invalidateQueries({ queryKey: ['keys'] })
      }
    } catch (error) {
      handleServerError(AuthOperationError.from(error))
    } finally {
      setPending(false)
    }
  }
  return (
    <>
      <ConfirmDialog
        open={open === 'rotate'}
        onOpenChange={(visible) => {
          if (!visible) setOpen(null)
        }}
        title={title}
        desc={description}
        destructive
        handleConfirm={rotate}
        isLoading={pending}
      />
      <SecureVerificationDialog {...verification.dialogProps} />
    </>
  )
}
