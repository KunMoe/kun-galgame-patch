type Switches = Partial<Pick<AgentPreferences, 'memory' | 'history'>>

export const useAgentMemory = () => {
  const api = useApi()
  const state = useState('moyu-agent-memory', () => ({
    isOpen: false,
    loading: false,
    prefs: null as AgentPreferences | null,
    items: [] as AgentMemory[],
    max: 0
  }))

  const fail = (r: { message: string }) => {
    useKunMessage(r.message, 'warn')
    return false
  }

  const loadItems = async () => {
    const r = await api.get<AgentMemoryList>('/agent/memories')
    if (r.code !== 0) return fail(r)
    state.value.items = r.data.items ?? []
    state.value.max = r.data.max
    return true
  }

  const load = async () => {
    state.value.loading = true
    const [p] = await Promise.all([
      api.get<AgentPreferences>('/agent/preferences'),
      loadItems()
    ])
    state.value.loading = false
    if (p.code !== 0) return fail(p)
    state.value.prefs = p.data
  }

  const open = () => {
    state.value.isOpen = true
    void load()
  }

  const close = () => {
    state.value.isOpen = false
  }

  const setPrefs = async (change: Switches) => {
    const prev = state.value.prefs
    if (prev) state.value.prefs = { ...prev, ...change }
    const r = await api.patch<AgentPreferences>('/agent/preferences', change)
    if (r.code !== 0) {
      state.value.prefs = prev
      return fail(r)
    }
    state.value.prefs = r.data
    return true
  }

  const add = async (content: string) => {
    const r = await api.post<AgentMemory>('/agent/memories', { content })
    if (r.code !== 0) return fail(r)
    await loadItems()
    return true
  }

  const update = async (id: string, content: string) => {
    const r = await api.patch<AgentMemory>(`/agent/memories/${id}`, {
      content
    })
    if (r.code !== 0) return fail(r)
    state.value.items = state.value.items.map((m) => (m.id === id ? r.data : m))
    return true
  }

  const remove = async (id: string) => {
    const r = await api.delete(`/agent/memories/${id}`)
    if (r.code !== 0) return fail(r)
    state.value.items = state.value.items.filter((m) => m.id !== id)
    return true
  }

  const clear = async () => {
    const r = await api.delete('/agent/memories')
    if (r.code !== 0) return fail(r)
    state.value.items = []
    return true
  }

  return { state, open, close, setPrefs, add, update, remove, clear }
}
