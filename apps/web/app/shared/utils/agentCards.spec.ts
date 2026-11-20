import { describe, expect, it } from 'vitest'
import {
  agentCardFact,
  agentCardHref,
  agentCardLayout,
  agentCardIsWork,
  agentCardPreviewable,
  agentCardRating,
  agentCardRatingsText,
  agentCardTitle,
  agentResourceChips,
  agentTagChips
} from './agentCards'

const card = (over: Partial<AgentEntityCard>): AgentEntityCard => ({
  kind: 'work',
  id: '3032',
  title: '千恋＊万花',
  content_limit: 'sfw',
  ...over
})

describe('agentCardTitle', () => {
  it('prefers a Chinese localized name over the display title', () => {
    expect(
      agentCardTitle(
        card({
          localized: {
            ja: { value: 'センレンバンカ' },
            'zh-Hans': { value: '千恋万花' }
          }
        })
      )
    ).toBe('千恋万花')
    expect(
      agentCardTitle(card({ localized: { ja: { value: 'センレンバンカ' } } }))
    ).toBe('千恋＊万花')
  })
})

describe('agentCardHref', () => {
  it('opens each catalog kind on its moyu page', () => {
    expect(agentCardHref(card({}))).toBe('/galgame/3032')
    expect(agentCardHref(card({ kind: 'character', id: '39099' }))).toBe(
      '/galgame/character/39099'
    )
    expect(agentCardHref(card({ kind: 'person', id: '88794' }))).toBe(
      '/galgame/staff/88794'
    )
    expect(agentCardHref(card({ kind: 'company', id: '12' }))).toBe(
      '/galgame/official/12'
    )
    expect(agentCardHref(card({ kind: 'series', id: '7' }))).toBe(
      '/galgame/series/7'
    )
    expect(agentCardHref(card({ kind: 'tag', id: '5' }))).toBe('/galgame/tag/5')
  })

  it('never links a work through the legacy /patch namespace', () => {
    for (const kind of ['work', 'moyu:galgame']) {
      expect(agentCardHref(card({ kind, id: '148' }))).toBe('/galgame/148')
    }
  })

  it('opens moyu site cards as what they are', () => {
    const game = card({ kind: 'moyu:galgame', id: '148' })
    expect(agentCardPreviewable(game)).toBe(true)
    expect(agentCardIsWork(game)).toBe(true)

    const resource = card({ kind: 'moyu:resource', id: '9001' })
    expect(agentCardHref(resource)).toBe('/resource/9001')
    expect(agentCardIsWork(resource)).toBe(false)
  })

  it('links nothing for another site card or an unusable id', () => {
    const topic = card({ kind: 'kungal:topic', id: '88', url: '/topic/88' })
    expect(agentCardHref(topic)).toBeNull()
    expect(agentCardPreviewable(topic)).toBe(false)

    expect(agentCardHref(card({ id: 'x1' }))).toBeNull()
    expect(agentCardPreviewable(card({ id: '0' }))).toBe(false)
  })
})

describe('agentCardRating', () => {
  it('prefers Bangumi and skips unscored sources', () => {
    const c = card({
      ratings: [
        { source: 'vndb', score: 8.7, votes: 11510 },
        { source: 'bangumi', score: 8.9, votes: 6522 }
      ]
    })
    expect(agentCardRating(c)).toEqual({ label: 'Bangumi', score: '8.9' })
    expect(agentCardRatingsText(c)).toBe(
      'Bangumi 8.9（6522 人） · VNDB 8.7（11510 人）'
    )
    expect(
      agentCardRating(
        card({ ratings: [{ source: 'bangumi', score: 0, votes: 0 }] })
      )
    ).toBeNull()
  })
})

describe('agentTagChips', () => {
  it('links tags to the tag page and drops unusable ids', () => {
    expect(
      agentTagChips([
        card({ kind: 'tag', id: '5', title: '治愈' }),
        card({ kind: 'tag', id: 'x', title: '坏' }),
        card({})
      ])
    ).toEqual([{ id: '5', name: '治愈', href: '/galgame/tag/5' }])
  })
})

describe('agentCardLayout', () => {
  it('draws resources, people and companies apart from posters', () => {
    expect(agentCardLayout({ kind: 'moyu:resource' })).toBe('resource')
    expect(agentCardLayout({ kind: 'person' })).toBe('entity')
    expect(agentCardLayout({ kind: 'company' })).toBe('entity')
    for (const kind of ['work', 'moyu:galgame', 'character', 'series']) {
      expect(agentCardLayout({ kind })).toBe('poster')
    }
  })
})

describe('agentResourceChips', () => {
  it('splits the type, language, platform and model facts into chips', () => {
    const r = card({
      kind: 'moyu:resource',
      id: '9',
      facts: [
        { label: '类型', value: '人工翻译补丁、修正补丁' },
        { label: '语言', value: '简体中文' },
        { label: '平台', value: 'Windows、Android' },
        { label: '大小', value: '1.2 GB' }
      ]
    })
    expect(agentResourceChips(r).map((c) => [c.value, c.color])).toEqual([
      ['人工翻译补丁', 'primary'],
      ['修正补丁', 'primary'],
      ['简体中文', 'secondary'],
      ['Windows', 'success'],
      ['Android', 'success']
    ])
    expect(agentCardFact(r, '大小')).toBe('1.2 GB')
    expect(agentCardFact(r, 'AI 模型')).toBe('')
  })
})
