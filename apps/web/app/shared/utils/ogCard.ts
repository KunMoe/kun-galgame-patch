export const OG_CARD_KINDS = [
  'galgame',
  'resource',
  'character',
  'staff',
  'official'
] as const

export type OgCardKind = (typeof OG_CARD_KINDS)[number]

export interface OgCardRef {
  kind: OgCardKind
  id: number
}

// Our own address, not og.nextmoe.dev's: that one is signed, and the key must
// never reach a browser. server/routes/og redirects from here.
export const ogCardPath = (card?: OgCardRef): string =>
  card ? `/og/${card.kind}/${card.id}` : '/og/site'

export const isShareableWork = (work: {
  content_limit: string
  type?: string[]
}): boolean => work.content_limit === 'sfw' && !work.type?.includes('r18')

// Last on purpose: the auto-import scanner loses whatever is exported after an
// object literal with a comma in it.
export const OG_CARD_SIZE = { ogImageWidth: 1200, ogImageHeight: 630 }
