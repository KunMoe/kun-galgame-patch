import { kunMoyuMoe } from '~/config/moyu-moe'
import type {
  ActiveHeadEntry,
  UseHeadOptions,
  UseSeoMetaInput
} from '@unhead/vue'
import type { NuxtApp } from '#app/nuxt'

interface NuxtUseHeadOptions extends UseHeadOptions {
  nuxt?: NuxtApp
}

/**
 * title, description, ogType?, ogImage? required
 *
 * ogCard names the page's share card; ogImage is then what it falls back to
 * while no share-card key is set.
 */
export const useKunSeoMeta = (
  {
    ogCard,
    ...input
  }: Omit<
    UseSeoMetaInput,
    | 'ogUrl'
    | 'ogTitle'
    | 'ogDescription'
    | 'twitterCard'
    | 'twitterTitle'
    | 'twitterDescription'
    | 'twitterImage'
    | 'twitterImageAlt'
  > & { ogCard?: OgCardRef },
  options?: NuxtUseHeadOptions,
  // Override the canonical + og:url path (defaults to the current route).
  canonicalPath?: string
  // eslint-disable-next-line @typescript-eslint/no-invalid-void-type
): ActiveHeadEntry<UseSeoMetaInput> | void => {
  const title = `${input.title?.toString()} - ${kunMoyuMoe.title}`
  const description = input.description?.toString()
  const route = useRoute()

  const pageUrl = `${kunMoyuMoe.domain.main}${canonicalPath ?? route.path}`
  const usesCard = useOgCards().value && (!!ogCard || !input.ogImage)
  const image = usesCard
    ? `${kunMoyuMoe.domain.main}${ogCardPath(ogCard)}`
    : input.ogImage || kunMoyuMoe.images[0]?.url || '/kungalgame.webp'

  useSeoMeta(
    {
      title,
      description,
      keywords: kunMoyuMoe.keywords.toString(),
      ogUrl: pageUrl,
      ogType: input.ogType || 'website',
      ogTitle: title,
      ogDescription: description,
      twitterCard: 'summary_large_image',
      twitterTitle: title,
      twitterDescription: description,
      twitterImage: image,
      twitterImageAlt: title,
      ...input,
      ogImage: image,
      ogImageAlt: title,
      ...(usesCard && OG_CARD_SIZE)
    },
    options
  )

  useHead({
    link: [{ rel: 'canonical', href: pageUrl }]
  })
}
