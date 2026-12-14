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
import { Globe } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'

import { useUsageLogsContext } from './usage-logs-provider'

export function LogIp(props: { ip: string }) {
  const { t } = useTranslation()
  const { sensitiveVisible } = useUsageLogsContext()
  if (!sensitiveVisible) return <span>••••</span>

  return (
    <span className='inline-flex max-w-full items-center gap-1 font-mono text-xs'>
      <Globe className='size-3 shrink-0 text-amber-500' aria-hidden='true' />
      <span className='min-w-0 wrap-anywhere whitespace-normal'>
        {props.ip}
      </span>
      <CopyButton
        value={props.ip}
        className='size-5'
        iconClassName='size-3'
        aria-label={t('Copy {{field}}', { field: t('IP Address') })}
      />
    </span>
  )
}
