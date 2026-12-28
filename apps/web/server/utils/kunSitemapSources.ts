interface SitemapUrl {
  loc: string
  lastmod?: string
  changefreq: 'daily'
  priority: number
}

interface SitemapRow {
  id: number
  updated: string
}

interface Envelope<T> {
  code: number
  message: string
  data: T
}

const entry = (loc: string, updated: string, priority: number): SitemapUrl => ({
  loc,
  lastmod: updated || undefined,
  changefreq: 'daily',
  priority
})

// A failed read throws. Answering with what did arrive used to be cached for six
// hours as if it were the whole site.
export const buildSitemapUrls = async (
  apiBase: string
): Promise<SitemapUrl[]> => {
  const read = async <T>(path: string): Promise<T> => {
    const res = await $fetch<Envelope<T>>(`${apiBase}${path}`, {
      timeout: 15000
    })
    if (res.code !== 0) throw new Error(`${path}: ${res.code} ${res.message}`)
    return res.data
  }

  const [pages, docs] = await Promise.all([
    read<{ galgames: SitemapRow[]; resources: SitemapRow[] }>('/sitemap'),
    read<{ items: { slug: string; date: string }[] }>('/doc/posts')
  ])

  return [
    ...pages.galgames.map((r) => entry(`/galgame/${r.id}`, r.updated, 0.8)),
    ...pages.resources.map((r) => entry(`/resource/${r.id}`, r.updated, 0.6)),
    ...docs.items.map((r) => entry(`/doc/${r.slug}`, r.date, 0.7))
  ]
}
