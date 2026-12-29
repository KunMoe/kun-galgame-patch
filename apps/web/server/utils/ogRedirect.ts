import type { H3Event } from 'h3'
import { kunMoyuMoe } from '~/config/moyu-moe'

export const readApiFor = (event: H3Event): ReadApi => {
  const config = useRuntimeConfig(event)
  const base = config.apiBaseSsr || config.public.apiBase
  const ip = getRequestHeader(event, 'cf-connecting-ip')
  return async <T>(path: string) => {
    const res = await $fetch<{ code: number; data: T }>(`${base}${path}`, {
      headers: ip ? { 'cf-connecting-ip': ip } : undefined,
      timeout: 8000
    }).catch(() => null)
    return res?.code === 0 ? res.data : null
  }
}

// The address stays the same for the life of a page while the card behind it
// changes with the title, so the redirect is short-lived and the card is not.
export const redirectToOgCard = (event: H3Event, card: OgCard | null) => {
  const { ogBaseUrl, ogSiteKey } = useRuntimeConfig(event)
  const target = ogSiteKey
    ? signedOgUrl(card ?? siteOgCard(), ogBaseUrl.replace(/\/$/, ''), ogSiteKey)
    : card?.image || `${kunMoyuMoe.domain.main}/kungalgame.webp`
  setResponseHeader(
    event,
    'Cache-Control',
    'public, max-age=600, stale-while-revalidate=86400'
  )
  return sendRedirect(event, target, 302)
}
