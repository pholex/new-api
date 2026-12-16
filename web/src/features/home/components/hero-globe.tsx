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
import { useEffect, useRef } from 'react'
import type globe from 'vanta/dist/vanta.globe.min.js'

import { useTheme } from '@/context/theme-provider'
import { useMediaQuery } from '@/hooks/use-media-query'

export function HeroGlobe() {
  const container = useRef<HTMLDivElement>(null)
  const { resolvedTheme } = useTheme()
  const reducedMotion = useMediaQuery('(prefers-reduced-motion: reduce)')

  useEffect(() => {
    const el = container.current
    if (!el || reducedMotion || !window.WebGLRenderingContext) return

    let cancelled = false
    let effect: ReturnType<typeof globe> | undefined
    let observer: ResizeObserver | undefined

    async function start(target: HTMLDivElement) {
      try {
        const [THREE, { default: createGlobe }] = await Promise.all([
          import('three'),
          import('vanta/dist/vanta.globe.min.js'),
        ])
        if (cancelled) return

        const dark = resolvedTheme === 'dark'
        // Vanta divides the device pixel ratio by scale. Limit high-DPI GPU work.
        const scale = Math.max(1, window.devicePixelRatio / 1.5)
        effect = createGlobe({
          el: target,
          THREE,
          backgroundAlpha: 0,
          backgroundColor: dark ? 0x09090b : 0xffffff,
          color: 0x3762e3,
          color2: dark ? 0x93c5fd : 0x0f172a,
          scale,
          scaleMobile: scale,
        })
        // A language change can resize the hero without resizing the window.
        observer = new ResizeObserver(effect.resize)
        observer.observe(target)
      } catch {
        // The static gradient remains visible if loading or WebGL setup fails.
      }
    }

    void start(el)
    return () => {
      cancelled = true
      observer?.disconnect()
      if (effect) {
        // Vanta clears the scene and drops the renderer without disposing it.
        const renderer = effect.renderer
        effect.destroy()
        renderer.dispose()
      }
    }
  }, [reducedMotion, resolvedTheme])

  return (
    <div
      ref={container}
      aria-hidden
      className='pointer-events-none absolute inset-0 -z-10 max-h-160 mask-b-from-80% opacity-15 sm:opacity-30 lg:max-h-none lg:-translate-y-1/5 dark:opacity-25 sm:dark:opacity-40'
    />
  )
}
