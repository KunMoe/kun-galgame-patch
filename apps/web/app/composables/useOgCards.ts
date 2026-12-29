// Whether pages may point og:image at /og/...: only the server knows if a
// share-card key is set, so it decides and the payload carries the answer.
export const useOgCards = () =>
  useState(
    'og-cards',
    () => import.meta.server && !!useRuntimeConfig().ogSiteKey
  )
