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
import { cleanup, render, screen, within } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'

import { About } from '..'

afterEach(cleanup)

function renderAbout(content: string, about_link?: string) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  client.setQueryData(['status'], {
    about_link,
    HeaderNavModules: JSON.stringify({ about: true }),
  })
  client.setQueryData(['about-content'], { success: true, data: content })
  const router = createRouter({
    routeTree: createRootRoute({ component: About }),
    history: createMemoryHistory(),
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
}

it('opens an external About URL in a separate tab from navigation and the direct route', async () => {
  const url = 'https://docs.example.com/guide?lang=en'
  renderAbout(` ${url} `, url)
  const main = await screen.findByRole('main')
  const action = within(main).getByRole('link')
  const links = screen
    .getAllByRole('link')
    .filter((link) => link.getAttribute('href') === url)
  expect(links).toContain(action)
  expect(links.some((link) => !main.contains(link))).toBe(true)
  for (const link of links) {
    expect(link.getAttribute('target')).toBe('_blank')
    expect(link.getAttribute('rel')).toBe('noopener noreferrer')
  }
  expect(document.querySelector('iframe')).toBeNull()
})

it('keeps Markdown on the internal About route', async () => {
  renderAbout('# Our team')
  await screen.findByRole('heading', { name: 'Our team' })
  expect(
    screen
      .getAllByRole('link')
      .some((link) => link.getAttribute('href') === '/about')
  ).toBe(true)
})

it('ignores non-web URLs from a cached status and keeps the About page internal', async () => {
  renderAbout('', 'javascript:alert(1)')
  await screen.findByRole('main')
  const links = screen
    .getAllByRole('link')
    .map((link) => link.getAttribute('href'))
  expect(links).toContain('/about')
  expect(links).not.toContain('javascript:alert(1)')
})
