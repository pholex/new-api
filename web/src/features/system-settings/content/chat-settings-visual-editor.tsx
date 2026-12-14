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
import { useState } from 'react'

import { CHERRY_STUDIO_URL } from '@/features/chat/lib/chat-links'

import { SettingsSwitchField } from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { useUpdateOption } from '../hooks/use-update-option'

export function ChatSettingsVisualEditor({ enabled }: { enabled: boolean }) {
  const [checked, setChecked] = useState(enabled)
  const updateOption = useUpdateOption()

  return (
    <>
      <SettingsPageFormActions
        onSave={() =>
          updateOption.mutate({
            key: 'Chats',
            value: JSON.stringify(
              checked ? [{ 'Cherry Studio': CHERRY_STUDIO_URL }] : []
            ),
          })
        }
        isSaveDisabled={checked === enabled}
        isSaving={updateOption.isPending}
        saveLabel='Save chat settings'
      />
      <SettingsSwitchField
        controlId='cherry-studio-preset'
        label='Cherry Studio'
        checked={checked}
        onCheckedChange={setChecked}
        disabled={updateOption.isPending}
      />
    </>
  )
}
