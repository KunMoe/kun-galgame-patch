import { createHmac } from 'node:crypto'
import { describe, expect, it } from 'vitest'
import {
  OG_CARD_BUILDERS,
  signedOgUrl,
  type ReadApi
} from '../../../server/utils/ogCard'

const answer =
  (body: unknown): ReadApi =>
  async <T>() =>
    body as T

const work = {
  id: 28,
  name: { 'zh-cn': '金辉恋曲四重奏', 'ja-jp': '金色ラブリッチェ' },
  content_limit: 'sfw',
  type: ['save', 'manual', 'fix', 'mod', 'other'],
  language: ['zh-Hans', 'other', 'ja'],
  count: { resource: 6 },
  effective_banner_hash: 'a'.repeat(64)
}

describe('galgame card', () => {
  it('says what patches the game has', async () => {
    const card = await OG_CARD_BUILDERS.galgame(answer(work), 28)
    expect(card).toMatchObject({
      template: 'patch',
      fields: {
        title: '金辉恋曲四重奏',
        originalName: '金色ラブリッチェ',
        platforms: ['6 个补丁资源', '全 CG 存档', '人工翻译补丁']
      }
    })
    expect(card?.fields.language).not.toContain('其')
    expect(card?.image).toContain('a'.repeat(64))
  })

  it('has none for adult or missing games', async () => {
    for (const body of [
      { ...work, content_limit: 'nsfw' },
      { ...work, type: ['manual', 'r18'] },
      { moved_to: 29 },
      null
    ]) {
      expect(await OG_CARD_BUILDERS.galgame(answer(body), 28)).toBeNull()
    }
  })
})

describe('resource card', () => {
  const file = {
    name: '汉化',
    type: ['manual'],
    platform: ['windows'],
    language: ['zh-Hans'],
    size: '1.2 GB'
  }

  it('names the game and the file', async () => {
    const card = await OG_CARD_BUILDERS.resource(
      answer({ resource: file, patch: work }),
      1
    )
    expect(card?.fields).toMatchObject({
      title: '金辉恋曲四重奏',
      originalName: '汉化',
      size: '1.2 GB'
    })
  })

  it('has none when the file or its game is for adults', async () => {
    const adultFile = { resource: { ...file, type: ['r18'] }, patch: work }
    const adultGame = {
      resource: file,
      patch: { ...work, content_limit: 'nsfw' }
    }
    for (const body of [
      adultFile,
      adultGame,
      { resource: file, patch: null }
    ]) {
      expect(await OG_CARD_BUILDERS.resource(answer(body), 1)).toBeNull()
    }
  })
})

describe('entity cards', () => {
  it('reads the addresses the pages read', async () => {
    const asked: string[] = []
    const read: ReadApi = async (path) => {
      asked.push(path)
      return null
    }
    for (const build of Object.values(OG_CARD_BUILDERS)) {
      expect(await build(read, 7)).toBeNull()
    }
    expect(asked).toEqual([
      '/patch/7',
      '/resource/7',
      '/galgame/character/7',
      '/galgame/staff/7',
      '/official/_?official_id=7&limit=1'
    ])
  })

  it('describes a company', async () => {
    const official = {
      name: 'ケロQ',
      category: 'game_brand',
      galgame_count: 12
    }
    expect(
      (await OG_CARD_BUILDERS.official(answer({ official }), 7))?.fields
    ).toMatchObject({ name: 'ケロQ', workCount: 12, badges: ['游戏品牌'] })
    expect(
      await OG_CARD_BUILDERS.official(answer({ moved_to: 8 }), 7)
    ).toBeNull()
  })
})

describe('signedOgUrl', () => {
  const card = {
    template: 'patch',
    fields: { title: '标题', originalName: undefined, platforms: [] }
  }

  it('signs the template and the payload, and leaves empty fields out', () => {
    const url = new URL(
      signedOgUrl(card, 'https://og.example', 'ogk_id.secret')
    )
    const d = url.searchParams.get('d') ?? ''
    expect(Buffer.from(d, 'base64url').toString()).toBe('{"title":"标题"}')
    expect(url.searchParams.get('k')).toBe('ogk_id')
    expect(url.searchParams.get('sig')).toBe(
      createHmac('sha256', 'ogk_id.secret')
        .update(`patch\n${d}`)
        .digest('base64url')
    )
  })

  it('never puts a secret in the address', () => {
    for (const [key, secret] of [
      ['ogk_id.secret', 'secret'],
      ['old-key', 'old-key'],
      ['old.key', 'old.key']
    ] as const) {
      expect(signedOgUrl(card, 'https://og.example', key)).not.toContain(secret)
    }
  })

  it('keeps every field within the length the renderer accepts', async () => {
    const long = { ...work, name: { 'zh-cn': '🎉'.repeat(150) } }
    const title = (await OG_CARD_BUILDERS.galgame(answer(long), 1))?.fields
      .title as string
    expect(title.length).toBeLessThanOrEqual(200)
    expect(title.endsWith('🎉…')).toBe(true)
  })
})
