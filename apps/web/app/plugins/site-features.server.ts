export default defineNuxtPlugin(async () => {
  const { features } = useSiteFeatures()
  if (features.value) return

  const res = await useApi().get<{ agent_enabled: boolean }>('/site/features')
  if (res.code === 0 && res.data) features.value = res.data
})
