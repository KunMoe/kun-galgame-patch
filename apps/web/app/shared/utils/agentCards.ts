import type { KunUIColor } from '@kungal/ui-core'

// /patch/<n> is the legacy namespace and resolves to a different game than
// /galgame/<n> for thousands of ids, so a work is never linked through it.
const PAGES: Record<string, string> = {
  work: '/galgame',
  character: '/galgame/character',
  person: '/galgame/staff',
  company: '/galgame/official',
  series: '/galgame/series',
  tag: '/galgame/tag',
  'moyu:galgame': '/galgame',
  'moyu:resource': '/resource'
}

const KIND_LABELS: Record<string, string> = {
  work: '作品',
  character: '角色',
  person: '人物',
  company: '会社',
  series: '系列',
  tag: '标签',
  'moyu:galgame': '作品',
  'moyu:resource': '补丁资源'
}

const ID = /^[1-9]\d*$/

export const agentCardKey = (c: Pick<AgentEntityCard, 'kind' | 'id'>) =>
  `${c.kind}-${c.id}`

export const agentCardTitle = (c: AgentEntityCard) =>
  c.localized?.['zh-Hans']?.value ||
  c.localized?.zh?.value ||
  c.localized?.['zh-Hant']?.value ||
  c.title

export const agentCardKindLabel = (kind: string) => KIND_LABELS[kind] ?? ''

export const agentCardIsWork = (c: Pick<AgentEntityCard, 'kind'>) =>
  c.kind === 'work' || c.kind === 'moyu:galgame'

export type AgentCardLayout = 'poster' | 'entity' | 'resource'

export const agentCardLayout = (
  c: Pick<AgentEntityCard, 'kind'>
): AgentCardLayout => {
  if (c.kind === 'moyu:resource') return 'resource'
  if (c.kind === 'person' || c.kind === 'company') return 'entity'
  return 'poster'
}

export const agentCardFact = (c: AgentEntityCard, label: string) =>
  c.facts?.find((f) => f.label === label)?.value ?? ''

const RESOURCE_CHIPS: [string, KunUIColor][] = [
  ['类型', 'primary'],
  ['语言', 'secondary'],
  ['平台', 'success'],
  ['AI 模型', 'danger']
]

export const agentResourceChips = (c: AgentEntityCard) =>
  RESOURCE_CHIPS.flatMap(([label, color]) =>
    agentCardFact(c, label)
      .split('、')
      .filter(Boolean)
      .map((value) => ({ key: `${label}-${value}`, label, value, color }))
  )

export const agentCardPreviewable = (c: AgentEntityCard) =>
  c.kind in KIND_LABELS && ID.test(c.id)

export const agentCardHref = (c: Pick<AgentEntityCard, 'kind' | 'id'>) => {
  const page = PAGES[c.kind]
  return page && ID.test(c.id) ? `${page}/${c.id}` : null
}

const RATING_SOURCES: Record<string, string> = {
  bangumi: 'Bangumi',
  vndb: 'VNDB'
}

const scoredRatings = (c: AgentEntityCard) =>
  (c.ratings ?? [])
    .filter((r) => r.score > 0 && r.source in RATING_SOURCES)
    .sort(
      (a, b) =>
        Object.keys(RATING_SOURCES).indexOf(a.source) -
        Object.keys(RATING_SOURCES).indexOf(b.source)
    )

export const agentCardRating = (c: AgentEntityCard) => {
  const r = scoredRatings(c).at(0)
  return r
    ? { label: RATING_SOURCES[r.source]!, score: r.score.toFixed(1) }
    : null
}

export const agentCardRatingsText = (c: AgentEntityCard) =>
  scoredRatings(c)
    .map(
      (r) =>
        `${RATING_SOURCES[r.source]} ${r.score.toFixed(1)}（${r.votes} 人）`
    )
    .join(' · ')

export const agentTagChips = (cards: AgentEntityCard[]) =>
  cards
    .filter((c) => c.kind === 'tag' && ID.test(c.id))
    .map((c) => ({
      id: c.id,
      name: agentCardTitle(c),
      href: `/galgame/tag/${c.id}`
    }))
