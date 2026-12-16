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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { useDataTable } from '@/components/data-table'
import { api } from '@/lib/api'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import type { Redemption } from '../../types'
import { DataTableRowActions } from '../data-table-row-actions'
import { RedemptionsDialogs } from '../redemptions-dialogs'
import { RedemptionsProvider } from '../redemptions-provider'

const code: Redemption = {
  id: 12,
  user_id: 1,
  name: 'Gift',
  key: 'private-code',
  quota: 500000001,
  status: 1,
  created_time: 1,
  redeemed_time: 0,
  expired_time: 0,
  used_user_id: 0,
}
const columns = [{ accessorKey: 'name' }]
const client = new QueryClient({
  defaultOptions: { queries: { retry: false } },
})

function RowActions({ data }: { data: Redemption[] }) {
  const { table } = useDataTable({ data, columns })
  return <DataTableRowActions row={table.getRowModel().rows[0]} />
}

async function openMenu(role: number, changes: Partial<Redemption> = {}) {
  useAuthStore.getState().auth.setUser({ id: 1, role, username: 'operator' })
  render(
    <QueryClientProvider client={client}>
      <RedemptionsProvider>
        <RowActions data={[{ ...code, ...changes }]} />
        <RedemptionsDialogs />
      </RedemptionsProvider>
    </QueryClientProvider>
  )
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: 'Open menu' }))
  await screen.findByRole('menuitem', { name: 'Delete' })
  return user
}

afterEach(() => {
  client.clear()
  useAuthStore.getState().auth.reset()
  vi.restoreAllMocks()
})

test.each([
  { role: ROLE.ADMIN, changes: {} },
  { role: ROLE.SUPER_ADMIN, changes: { status: 2 } },
  { role: ROLE.SUPER_ADMIN, changes: { status: 3 } },
  { role: ROLE.SUPER_ADMIN, changes: { expired_time: 1 } },
])(
  'hides assignment for ineligible rows or roles %o',
  async ({ role, changes }) => {
    await openMenu(role, changes)
    expect(screen.queryByText('Assign to user')).not.toBeInTheDocument()
  }
)

test('requires an explicit recipient and confirms only the selected ID and displayed amount', async () => {
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: {
      success: true,
      data: {
        items: url.includes('keyword=alice')
          ? [
              { id: 6, username: 'alice', status: 1 },
              {
                id: 7,
                username: 'alice-deleted',
                status: 1,
                DeletedAt: '2026-01-02',
              },
              { id: 8, username: 'alice-disabled', status: 2 },
            ]
          : [],
      },
    },
  }))
  const post = vi.spyOn(api, 'post').mockImplementation(async () => ({
    data: { success: true, data: code.quota },
  }))
  const user = await openMenu(ROLE.SUPER_ADMIN)
  await user.click(screen.getByText('Assign to user'))
  const confirm = await screen.findByRole('button', {
    name: 'Confirm assignment',
  })
  expect(confirm).toBeDisabled()
  expect(screen.getByText(/Gift/)).toHaveTextContent('$1,000.000002')
  expect(screen.queryByText(code.key)).not.toBeInTheDocument()
  const input = screen.getByRole('combobox', { name: 'User' })
  await user.type(input, 'alice')
  const option = await screen.findByRole('option', { name: 'alice (#6)' })
  expect(screen.getAllByRole('option')).toHaveLength(1)
  expect(get).toHaveBeenCalledWith(
    expect.stringMatching(/keyword=alice.*status=1/)
  )
  await user.click(option)
  expect(confirm).toBeEnabled()
  await user.clear(input)
  expect(confirm).toBeDisabled()
  await user.type(input, 'alice')
  await user.click(await screen.findByRole('option', { name: 'alice (#6)' }))
  expect(screen.getByText(/Credit .* to alice/)).toHaveTextContent(
    '$1,000.000002'
  )
  expect(post).not.toHaveBeenCalled()
  await user.click(confirm)
  await waitFor(() =>
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  )
  expect(post).toHaveBeenCalledExactlyOnceWith('/api/redemption/assign', {
    id: code.id,
    user_id: 6,
    expected_quota: code.quota,
  })
})
