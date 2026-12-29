import { OG_CARD_KINDS, type OgCardKind } from '~/shared/utils/ogCard'

export default defineEventHandler(async (event) => {
  const kind = getRouterParam(event, 'kind') as OgCardKind
  const id = Number(getRouterParam(event, 'id'))
  if (!OG_CARD_KINDS.includes(kind) || !Number.isInteger(id) || id < 1) {
    throw createError({ statusCode: 404, statusMessage: 'Not Found' })
  }
  return redirectToOgCard(
    event,
    await OG_CARD_BUILDERS[kind](readApiFor(event), id)
  )
})
