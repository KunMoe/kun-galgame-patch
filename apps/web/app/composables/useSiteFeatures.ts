interface SiteFeatures {
  agent_enabled: boolean
}

export const useSiteFeatures = () => {
  const features = useState<SiteFeatures | null>(
    'moyu-site-features',
    () => null
  )
  return {
    features,
    agentEnabled: computed(() => features.value?.agent_enabled ?? false)
  }
}
