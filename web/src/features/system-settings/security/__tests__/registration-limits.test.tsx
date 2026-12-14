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
import { RegistrationLimitsSection } from '../registration-limits'

const config = {
  ip_short: 3,
  ip_day: 5,
  network_day: 2,
  site_minute: 2,
  email_hour: 3,
  created_ip: 2,
  created_browser: 2,
  created_site: 20,
}

afterEach(() => {
  cleanup()
  document.querySelector('[data-testid="registration-actions"]')?.remove()
  vi.restoreAllMocks()
})

async function setup(active = true, raw = JSON.stringify(config)) {
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const actions = document.createElement('div')
  document.body.append(actions)
  actions.dataset.testid = 'registration-actions'
  const router = createRouter({
    history: createMemoryHistory(),
    routeTree: createRootRoute({
      component: () => (
        <SettingsPageProvider actionsContainer={actions}>
          <RegistrationLimitsSection active={active} raw={raw} />
        </SettingsPageProvider>
      ),
    }),
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )

  await router.load()
  return put
}

test('saves both attempt limits together and preserves all other thresholds', async () => {
  const put = await setup()
  const network = await screen.findByRole('spinbutton', {
    name: /Attempts per subnet/,
  })
  const site = screen.getByRole('spinbutton', {
    name: 'Site-wide attempts per minute',
  })
  expect(network).toHaveValue(2)
  expect(site).toHaveValue(2)
  const save = screen.getByRole('button', { name: 'Save Changes' })
  expect(save).toBeDisabled()
  fireEvent.change(network, { target: { value: '6' } })
  fireEvent.change(site, { target: { value: '4' } })
  await waitFor(() => expect(save).toBeEnabled())
  fireEvent.click(save)
  await waitFor(() => expect(put).toHaveBeenCalledOnce())
  const [url, body] = put.mock.calls[0]
  expect(url).toBe('/api/option/')
  expect(body).toMatchObject({ key: 'RegistrationLimits' })
  expect(JSON.parse((body as { value: string }).value)).toEqual({
    ...config,
    network_day: 6,
    site_minute: 4,
  })
  await waitFor(() => expect(save).toBeDisabled())
})

test('shows inactive limits, rejects invalid input and resets to saved values', async () => {
  const put = await setup(false)
  const input = await screen.findByRole('spinbutton', {
    name: /Attempts per subnet/,
  })
  expect(screen.getByRole('status')).toHaveTextContent('inactive')
  for (const value of ['0', '1.5', '100001', '']) {
    fireEvent.change(input, { target: { value } })
    await waitFor(() => expect(input).toHaveAttribute('aria-invalid', 'true'))
    expect(screen.getByRole('button', { name: 'Save Changes' })).toBeDisabled()
  }
  fireEvent.click(screen.getByRole('button', { name: 'Reset' }))
  await waitFor(() => expect(input).toHaveValue(2))
  expect(put).not.toHaveBeenCalled()
})

test('blocks saving when the server returns an incomplete policy', async () => {
  await setup(true, '{}')
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Failed to load settings'
  )
  expect(screen.queryByRole('spinbutton')).toBeNull()
})

test('keeps edits available for retry if the server rejects a save', async () => {
  const put = await setup()
  put.mockResolvedValueOnce({
    data: { success: false, message: 'Invalid parameters' },
  })
  const site = await screen.findByRole('spinbutton', {
    name: 'Site-wide attempts per minute',
  })
  const save = screen.getByRole('button', { name: 'Save Changes' })
  fireEvent.change(site, { target: { value: '7' } })
  await waitFor(() => expect(save).toBeEnabled())
  fireEvent.click(save)
  await waitFor(() => expect(put).toHaveBeenCalledOnce())
  await waitFor(() => expect(save).toBeEnabled())
  expect(site).toHaveValue(7)
  fireEvent.click(save)
  await waitFor(() => expect(put).toHaveBeenCalledTimes(2))
  await waitFor(() => expect(save).toBeDisabled())
})
