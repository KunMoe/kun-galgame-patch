import { createHmac } from 'node:crypto'
import { kunMoyuMoe } from '~/config/moyu-moe'
import {
  SUPPORTED_LANGUAGE_MAP,
  SUPPORTED_PLATFORM_MAP,
  SUPPORTED_TYPE_MAP
} from '~/constants/resource'
import { isShareableWork, type OgCardKind } from '~/shared/utils/ogCard'

type Names = Partial<
  Record<'zh-cn' | 'zh-tw' | 'ja-jp' | 'en-us' | 'display_name', string>
>

interface Covers {
  effective_portrait_hash?: string
  effective_banner_hash?: string
}

interface Work extends Covers {
  name?: Names
  content_limit: string
  type?: string[]
  language?: string[]
  count?: { resource?: number }
  galgame?: Covers | null
}

interface EntityWork extends Work {
  voices?: { name?: Names }[]
  roles?: { role_name: string }[]
}

interface ResourceDetail {
  resource?: {
    name: string
    size: string
    type: string[]
    language: string[]
    platform: string[]
  }
  patch?: Work | null
}

interface EntityDetail {
  name?: Names
  figure_hash?: string
  image_hash?: string
  photo_hash?: string
  works?: EntityWork[]
}

interface OfficialDetail {
  official?: {
    name: string
    category: string
    galgame_count?: number | string
    logo_hash?: string
  }
}

export interface OgCard {
  template: string
  fields: Record<string, unknown>
  // Shown instead of the card while no share-card key is set.
  image?: string
}

export type ReadApi = <T>(path: string) => Promise<T | null>

const COMPANY_LABEL: Record<string, string> = {
  game_brand: '游戏品牌',
  bunko: '文库',
  publisher: '发行商',
  anime_studio: '动画工作室',
  doujin_circle: '同人社团',
  group: '团体'
}

// og.nextmoe.dev answers 400 to a field over its limit; it does not trim.
const text = (
  value: string | null | undefined,
  max: number
): string | undefined => {
  const whole = (value ?? '').trim()
  if (whole.length <= max) return whole || undefined
  let kept = ''
  for (const char of whole) {
    if (kept.length + char.length > max - 1) break
    kept += char
  }
  return `${kept}…`
}

const labels = (
  keys: string[] | null | undefined,
  map: Record<string, string>
): string[] =>
  (keys ?? [])
    .filter((key) => key !== 'other')
    .map((key) => map[key] ?? '')
    .filter(Boolean)

const namesOf = (names: Names | undefined) => {
  const pick = (order: (keyof Names)[], not = '') =>
    order.map((lang) => names?.[lang]).find((v) => v && v !== not) ?? ''
  const primary = pick(['zh-cn', 'zh-tw', 'ja-jp', 'en-us', 'display_name'])
  return {
    primary,
    secondary: pick(['ja-jp', 'zh-cn', 'zh-tw', 'en-us'], primary)
  }
}

const imageUrl = (hash: string | undefined): string => {
  const id = hash?.trim() ?? ''
  return /^[0-9a-f]{64}$/.test(id)
    ? `${kunMoyuMoe.domain.imageBed}/${id.slice(0, 2)}/${id.slice(2, 4)}/${id}.webp`
    : ''
}

const coversOf = (work: Work) => {
  const banner = imageUrl(
    work.galgame?.effective_banner_hash || work.effective_banner_hash
  )
  const portrait = imageUrl(
    work.galgame?.effective_portrait_hash || work.effective_portrait_hash
  )
  return { banner, cover: portrait || banner }
}

export const signedOgUrl = (
  card: OgCard,
  base: string,
  key: string
): string => {
  const fields = Object.fromEntries(
    Object.entries(card.fields).filter(
      ([, v]) => v !== undefined && v !== '' && !(Array.isArray(v) && !v.length)
    )
  )
  const d = Buffer.from(JSON.stringify(fields)).toString('base64url')
  const sig = createHmac('sha256', key)
    .update(`${card.template}\n${d}`)
    .digest('base64url')
  // Only an `ogk_<id>.<secret>` key has a public half; splitting an older key
  // would publish it.
  const keyId = key.startsWith('ogk_') ? `&k=${key.split('.')[0]}` : ''
  return `${base}/v1/og/${card.template}?d=${d}${keyId}&sig=${sig}`
}

export const siteOgCard = (): OgCard => ({
  template: 'site',
  fields: {
    name: kunMoyuMoe.titleShort,
    slogan: '开源、免费、零门槛的 Galgame 补丁资源下载站'
  }
})

const galgame = async (read: ReadApi, id: number): Promise<OgCard | null> => {
  const work = await read<Work>(`/patch/${id}`)
  if (!work?.name || !isShareableWork(work)) return null
  const { primary, secondary } = namesOf(work.name)
  const { banner, cover } = coversOf(work)
  const count = work.count?.resource ?? 0
  return {
    template: 'patch',
    fields: {
      title: text(primary, 200),
      originalName: text(secondary, 200),
      cover,
      platforms: [
        ...(count > 0 ? [`${count} 个补丁资源`] : []),
        ...labels(work.type, SUPPORTED_TYPE_MAP).slice(0, 2)
      ],
      language: text(
        labels(work.language, SUPPORTED_LANGUAGE_MAP).join('、'),
        40
      )
    },
    image: banner
  }
}

const resource = async (read: ReadApi, id: number): Promise<OgCard | null> => {
  const detail = await read<ResourceDetail>(`/resource/${id}`)
  const work = detail?.patch
  const file = detail?.resource
  if (!work || !file || !isShareableWork(work) || file.type.includes('r18')) {
    return null
  }
  const { primary } = namesOf(work.name)
  const { banner, cover } = coversOf(work)
  return {
    template: 'patch',
    fields: {
      title: text(primary, 200),
      originalName: text(file.name, 200),
      cover,
      platforms: [
        ...labels(file.type, SUPPORTED_TYPE_MAP).slice(0, 2),
        ...labels(file.platform, SUPPORTED_PLATFORM_MAP).slice(0, 2)
      ],
      language: text(
        labels(file.language, SUPPORTED_LANGUAGE_MAP).join('、'),
        40
      ),
      size: text(file.size, 40)
    },
    image: banner
  }
}

const character = async (read: ReadApi, id: number): Promise<OgCard | null> => {
  const detail = await read<EntityDetail>(`/galgame/character/${id}`)
  if (!detail) return null
  const { primary, secondary } = namesOf(detail.name)
  const work = detail.works?.[0]
  const voice = namesOf(work?.voices?.[0]?.name).primary
  return {
    template: 'character',
    fields: {
      name: text(primary, 120),
      originalName: text(secondary, 120),
      portrait: imageUrl(detail.figure_hash) || imageUrl(detail.image_hash),
      work: text(namesOf(work?.name).primary, 200),
      voice: voice && text(`CV. ${voice}`, 80)
    }
  }
}

const staff = async (read: ReadApi, id: number): Promise<OgCard | null> => {
  const detail = await read<EntityDetail>(`/galgame/staff/${id}`)
  if (!detail) return null
  const { primary, secondary } = namesOf(detail.name)
  const works = detail.works ?? []
  const roles = new Set(
    works.flatMap((work) => (work.roles ?? []).map((r) => r.role_name))
  )
  return {
    template: 'person',
    fields: {
      name: text(primary, 120),
      originalName: text(secondary, 120),
      photo: imageUrl(detail.photo_hash),
      works: works
        .map((work) => text(namesOf(work.name).primary, 120))
        .filter(Boolean)
        .slice(0, 3),
      badges: [...roles]
        .map((role) => text(role, 24))
        .filter(Boolean)
        .slice(0, 4)
    }
  }
}

const official = async (read: ReadApi, id: number): Promise<OgCard | null> => {
  const detail = await read<OfficialDetail>(
    `/official/_?official_id=${id}&limit=1`
  )
  const company = detail?.official
  if (!company) return null
  return {
    template: 'label',
    fields: {
      name: text(company.name, 120),
      logo: imageUrl(company.logo_hash),
      workCount: Number(company.galgame_count) || undefined,
      badges: [COMPANY_LABEL[company.category]].filter(Boolean)
    }
  }
}

export const OG_CARD_BUILDERS: Record<
  OgCardKind,
  (read: ReadApi, id: number) => Promise<OgCard | null>
> = { galgame, resource, character, staff, official }
