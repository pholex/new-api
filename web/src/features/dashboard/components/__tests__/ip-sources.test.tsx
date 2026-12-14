import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { getSavedChartPreferences } from '../../lib'
import IPSources from '../ip-sources'

afterEach(() => {
  vi.restoreAllMocks()
  useAuthStore.getState().auth.setUser(null)
})

function renderSources(role = 1) {
  useAuthStore.getState().auth.setUser({ id: 1, username: 'alice', role })
  const router = createRouter({
    history: createMemoryHistory(),
    routeTree: createRootRoute({
      component: () => <IPSources preferences={getSavedChartPreferences()} />,
    }),
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
}

it('ranks sources by cost, switches to errors and links details to filtered logs', async () => {
  const user = userEvent.setup()
  const time = Math.floor(Date.now() / 1000)
  const row = {
    user_id: 1,
    username: 'alice',
    model_name: 'alpha',
    token_name: 'personal',
    created_at: time - (time % 3600),
    first_seen: time,
    last_seen: time,
    count: 1,
    errors: 0,
    quota: 10,
    token_used: 4,
  }
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        locations: {},
        rows: [
          { ...row, ip: '192.0.2.1' },
          { ...row, ip: '2001:db8::1', quota: 0, count: 0, errors: 2 },
        ],
      },
    },
  })
  renderSources(10)
  const table = await screen.findByRole('table')
  expect(within(table).getAllByRole('row')[1]).toHaveTextContent('192.0.2.1')
  await user.click(screen.getByRole('tab', { name: 'Errors' }))
  expect(within(table).getAllByRole('row')[1]).toHaveTextContent('2001:db8::1')
  await user.click(screen.getByRole('button', { name: '2001:db8::1' }))
  const dialog = await screen.findByRole('dialog')
  expect(dialog).toHaveTextContent('alice')
  expect(api.get).toHaveBeenCalledWith(
    '/api/data/ip-sources',
    expect.anything()
  )
  const link = within(dialog).getByRole('link', { name: '2001:db8::1' })
  const url = new URL((link as HTMLAnchorElement).href)
  expect(url.pathname).toBe('/usage-logs/common')
  expect(url.searchParams.get('ip')).toBe('2001:db8::1')
  expect(url.searchParams.get('model')).toBe('alpha')
})
it('shows an empty result when the range contains no records', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { locations: {}, rows: [] } },
  })
  renderSources()
  expect(await screen.findByText('No data')).toBeVisible()
})
it('shows a failed query instead of reporting zero usage', async () => {
  vi.spyOn(api, 'get').mockRejectedValue(new Error('offline'))
  renderSources()
  expect(await screen.findByText('offline')).toBeVisible()
  expect(screen.queryByRole('table')).not.toBeInTheDocument()
})

it('shows personal IP details without cross-user controls or a username in the log link', async () => {
  const user = userEvent.setup()
  const time = Math.floor(Date.now() / 1000)
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        locations: { '192.0.2.5': 'Example' },
        rows: [
          {
            ip: '192.0.2.5',
            user_id: 1,
            username: 'alice',
            token_name: 'personal',
            model_name: 'alpha',
            created_at: time,
            first_seen: time,
            last_seen: time,
            count: 1,
            quota: 1,
            token_used: 3,
            errors: 0,
          },
        ],
      },
    },
  })
  renderSources()
  await user.click(await screen.findByRole('button', { name: '192.0.2.5' }))
  expect(api.get).toHaveBeenCalledWith(
    '/api/data/ip-sources/self',
    expect.anything()
  )
  const dialog = await screen.findByRole('dialog')
  expect(dialog).toHaveTextContent('personal')
  expect(dialog).not.toHaveTextContent('alice')
  const link = within(dialog).getByRole('link', {
    name: '192.0.2.5',
  }) as HTMLAnchorElement
  expect(new URL(link.href).searchParams.has('username')).toBe(false)
  await user.click(within(dialog).getByRole('button', { name: 'Close' }))
  await screen.findByRole('tab', { name: 'IP Address' })
  expect(
    screen.queryByRole('tab', { name: 'Username' })
  ).not.toBeInTheDocument()
  expect(
    screen.queryByRole('columnheader', { name: 'Users' })
  ).not.toBeInTheDocument()
})
