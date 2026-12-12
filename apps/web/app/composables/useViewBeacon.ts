const DWELL_MS = 5_000

// `endpoint` answers null while the page shows nothing worth recording.
export const useViewBeacon = (endpoint: () => string | null) => {
  const api = useApi()
  const userStore = useUserStore()
  let timer: ReturnType<typeof setTimeout> | undefined
  let sent = ''

  const stop = () => {
    clearTimeout(timer)
    timer = undefined
  }

  const arm = () => {
    stop()
    const path = endpoint()
    if (!path || path === sent || userStore.user.id <= 0) return
    if (document.visibilityState !== 'visible') return
    timer = setTimeout(() => {
      sent = path
      api.put(path).catch(() => {})
    }, DWELL_MS)
  }

  onMounted(() => {
    document.addEventListener('visibilitychange', arm)
    arm()
  })
  watch(endpoint, arm)
  onBeforeUnmount(() => {
    stop()
    document.removeEventListener('visibilitychange', arm)
  })
}
