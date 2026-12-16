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
import { act, render, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { HeroGlobe } from '../hero-globe'

const { createCanvas, dispose, renderScene } = vi.hoisted(() => ({
  createCanvas: vi.fn(() => document.createElement('canvas')),
  dispose: vi.fn(),
  renderScene: vi.fn(),
}))

// Keep the real Vanta animation and Three.js scene, replacing the GPU in jsdom.
vi.mock('three', async (importOriginal) => ({
  ...(await importOriginal<typeof import('three')>()),
  WebGLRenderer: class {
    domElement = createCanvas()
    render = renderScene
    dispose = dispose
    setClearColor = vi.fn()
    setPixelRatio = vi.fn()
    setSize = vi.fn()
  },
}))

let motion: EventTarget & { matches: boolean }

beforeEach(() => {
  motion = Object.assign(new EventTarget(), { matches: false })
  vi.stubGlobal('matchMedia', () => motion)
  vi.stubGlobal('WebGLRenderingContext', class {})
})

afterEach(() => {
  vi.unstubAllGlobals()
})

it('renders a decorative, non-interactive globe and releases the GPU on unmount', async () => {
  const { container, unmount } = render(<HeroGlobe />)
  await waitFor(() => expect(renderScene).toHaveBeenCalled())
  const canvas = container.querySelector('canvas')
  expect(canvas?.closest('[aria-hidden="true"]')).toHaveClass(
    'pointer-events-none',
    'absolute',
    '-z-10'
  )

  unmount()
  expect(canvas).not.toBeInTheDocument()
  expect(dispose).toHaveBeenCalledOnce()
})

it('keeps the background static until motion is allowed and stops when reduced motion returns', async () => {
  motion.matches = true
  const { container } = render(<HeroGlobe />)
  await act(() => vi.dynamicImportSettled())
  expect(container.querySelector('canvas')).toBeNull()

  act(() => {
    motion.matches = false
    motion.dispatchEvent(new Event('change'))
  })
  await waitFor(() =>
    expect(container.querySelector('canvas')).toBeInTheDocument()
  )

  act(() => {
    motion.matches = true
    motion.dispatchEvent(new Event('change'))
  })
  expect(container.querySelector('canvas')).toBeNull()
  expect(dispose).toHaveBeenCalledOnce()
})

it('skips the renderer when WebGL is unavailable', async () => {
  vi.stubGlobal('WebGLRenderingContext', undefined)
  render(<HeroGlobe />)
  await act(() => vi.dynamicImportSettled())
  expect(createCanvas).not.toHaveBeenCalled()
})

it('leaves the static background unobstructed if WebGL initialization fails', async () => {
  createCanvas.mockImplementationOnce(() => {
    throw new Error('Unable to create WebGL context')
  })
  const { container } = render(<HeroGlobe />)
  await act(() => vi.dynamicImportSettled())
  expect(createCanvas).toHaveBeenCalled()
  expect(container.querySelector('canvas')).toBeNull()
})

it('does not start rendering if navigation occurs during the lazy import', async () => {
  const { unmount } = render(<HeroGlobe />)
  unmount()
  await act(() => vi.dynamicImportSettled())
  expect(createCanvas).not.toHaveBeenCalled()
})
