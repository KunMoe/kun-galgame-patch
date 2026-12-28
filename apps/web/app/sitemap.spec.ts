import { afterEach, describe, expect, it, vi } from 'vitest'
import { buildSitemapUrls } from '../server/utils/kunSitemapSources'

const answers: Record<string, unknown> = {
  '/sitemap': {
    code: 0,
    data: {
      galgames: [{ id: 7, updated: '2026-12-01T02:03:04Z' }],
      resources: [{ id: 9, updated: '2026-12-02T02:03:04Z' }]
    }
  },
  '/doc/posts': {
    code: 0,
    data: { items: [{ slug: 'notice/a', date: '' }] }
  }
}

const serve = (overrides: Record<string, unknown> = {}) => {
  const asked: string[] = []
  vi.stubGlobal('$fetch', async (url: string) => {
    const path = url.replace('http://api', '')
    asked.push(path)
    return { ...answers, ...overrides }[path]
  })
  return asked
}

describe('buildSitemapUrls', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('names every page out of two requests', async () => {
    const asked = serve()
    const urls = await buildSitemapUrls('http://api')
    expect(asked.sort()).toEqual(['/doc/posts', '/sitemap'])
    expect(urls.map((u) => [u.loc, u.lastmod])).toEqual([
      ['/galgame/7', '2026-12-01T02:03:04Z'],
      ['/resource/9', '2026-12-02T02:03:04Z'],
      ['/doc/notice/a', undefined]
    ])
  })

  it('fails rather than pass a partial list off as the whole', async () => {
    serve({ '/sitemap': { code: 50000, message: 'down', data: null } })
    await expect(buildSitemapUrls('http://api')).rejects.toThrow('50000')
  })
})
