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
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { SpendGuardSection } from '../spend-guard'

afterEach(() => {
  cleanup()
  document.querySelector('[data-testid="guard-actions"]')?.remove()
  vi.restoreAllMocks()
})

async function setup(available = true) {
  const config = {
    platform_hour_cents: 4000,
    platform_day_cents: 12000,
    user_day_cents: 6000,
    key_hour_cents: 1000,
    key_day_cents: 3000,
    video_concurrency: 2,
    warning_percent: 80,
    critical_percent: 100,
    email: '',
  }
  vi.spyOn(api, 'get').mockImplementation(async (_, opts) => ({
    data: {
      success: true,
      data: {
        config,
        enabled: true,
        usage: available
          ? {
              platform_hour: 40000000,
              platform_day: 36000000,
              hour_reset: 1797177600,
              day_reset: 1797177600,
              ...((opts?.params as { token_id?: string } | undefined)?.token_id
                ? { key_hour: 2500000, key_day: 6000000 }
                : {}),
            }
          : null,
      },
    },
  }))
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const actions = document.createElement('div')
  document.body.append(actions)
  actions.dataset.testid = 'guard-actions'
  const router = createRouter({
    history: createMemoryHistory(),
    routeTree: createRootRoute({
      component: () => (
        <SettingsPageProvider actionsContainer={actions}>
          <SpendGuardSection />
        </SettingsPageProvider>
      ),
    }),
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  const input = await screen.findByRole('spinbutton', {
    name: 'Platform / hour',
  })
  return { put, input, config }
}

test('shows exhausted windows and keeps edits while looking up a key by ID', async () => {
  const { put, input, config } = await setup()
  expect(screen.getByText('Limit reached')).toBeVisible()
  expect(screen.getByText('30%')).toBeVisible()
  fireEvent.change(input, { target: { value: '45.25' } })
  fireEvent.change(screen.getByLabelText('Token ID'), {
    target: { value: '41' },
  })
  await screen.findByText('25%')
  expect(input).toHaveValue(45.25)
  fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))
  await waitFor(() => expect(put).toHaveBeenCalledOnce())
  const [url, body] = put.mock.calls[0]
  const payload = body as { key: string; value: string }
  expect(url).toBe('/api/option/')
  expect(payload.key).toBe('SpendGuardConfig')
  expect(JSON.parse(payload.value)).toEqual({
    ...config,
    platform_hour_cents: 4525,
  })
})
test('shows unavailable counters and rejects inverted alert thresholds', async () => {
  const { put } = await setup(false)
  expect(screen.getByText('Usage unavailable')).toBeVisible()
  expect(screen.queryByRole('progressbar')).toBeNull()
  fireEvent.change(screen.getByLabelText('Critical alert (%)'), {
    target: { value: '60' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))
  await screen.findByText('Critical must be higher than warning.')
  expect(put).not.toHaveBeenCalled()
})
