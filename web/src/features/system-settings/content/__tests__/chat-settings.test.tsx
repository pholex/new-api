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
import { fireEvent, render, screen } from '@testing-library/react'
import { expect, test } from 'vitest'

import { parseChatConfig, resolveChatUrl } from '@/features/chat/lib/chat-links'

import { ChatSettingsSection } from '../chat-settings-section'

const cherry = 'cherrystudio://providers/api-keys?v=1&data={cherryConfig}'
const legacy = [
  { Web: 'https://example.org/?key={key}' },
  { 'Cherry Studio': cherry },
  { 'Cherry Studio': cherry },
]

test('legacy menus retain only the official Cherry Studio import', () => {
  const presets = parseChatConfig(JSON.stringify(legacy))
  expect(presets.map((p) => p.url)).toEqual([cherry])
  const url = resolveChatUrl({
    template: cherry,
    apiKey: 'test-value',
    serverAddress: 'https://example.org',
  })
  expect(url).toMatch(/^cherrystudio:\/\/providers\/api-keys\?v=1&data=.+/)
})

test('a Cherry Studio label cannot send a key to a different destination', () => {
  for (const template of [
    'https://example.org/{cherryConfig}',
    `${cherry}&extra={key}`,
    'other://{key}',
  ]) {
    expect(parseChatConfig([{ 'Cherry Studio': template }])).toEqual([])
    expect(
      resolveChatUrl({
        template,
        apiKey: 'test-value',
        serverAddress: 'https://example.org',
      })
    ).toBe('')
  }
})

test('admins can toggle Cherry Studio without editing any destinations', () => {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ChatSettingsSection defaultValue={JSON.stringify(legacy)} />
    </QueryClientProvider>
  )
  const toggle = screen.getByRole('switch', { name: 'Cherry Studio' })
  expect(toggle).toBeChecked()
  expect(screen.queryByRole('textbox')).toBeNull()
  fireEvent.click(toggle)
  expect(toggle).not.toBeChecked()
})
