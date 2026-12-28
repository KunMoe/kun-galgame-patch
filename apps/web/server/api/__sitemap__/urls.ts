import { buildSitemapUrls } from '../../utils/kunSitemapSources'

// @nuxtjs/sitemap reads this at request time, once per chunk of the sitemap, and
// gives up on it after 5 seconds. swr keeps serving the last good list while the
// API is down.
export default defineCachedEventHandler(
  async () => {
    const cfg = useRuntimeConfig()
    return await buildSitemapUrls(cfg.apiBaseSsr || cfg.public.apiBase)
  },
  {
    name: 'sitemap-urls',
    getKey: () => 'all',
    swr: true,
    maxAge: 60 * 60 * 6,
    staleMaxAge: 60 * 60 * 24 * 7
  }
)
