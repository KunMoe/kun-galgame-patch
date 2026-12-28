export const useAgentCoverGate = () => {
  const { stance } = useKunNsfwStance()

  const gate = (
    graded: boolean,
    cover: Omit<AgentCardCover, 'blurred'>
  ): AgentCardCover | null => {
    if (!graded) return { ...cover, blurred: false }
    if (stance.value === 'hide') return null
    return { ...cover, blurred: stance.value === 'blur' }
  }

  const coverOf = (c: AgentEntityCard): AgentCardCover | null => {
    const cover = c.cover
    if (typeof cover === 'string') {
      if (!cover) return null
      return gate(c.content_limit === 'nsfw', { src: cover, thumbhash: null })
    }
    if (!cover?.hash) return null
    const graded =
      c.content_limit === 'nsfw' ||
      cover.sexual === 'suggestive' ||
      cover.sexual === 'explicit'
    return gate(graded, {
      src: imageServiceUrl(cover.hash),
      thumbhash: cover.thumbhash
    })
  }

  const showsWork = (c: Pick<AgentEntityCard, 'content_limit'>) =>
    c.content_limit !== 'nsfw' || stance.value !== 'hide'

  return { stance, coverOf, showsWork }
}
