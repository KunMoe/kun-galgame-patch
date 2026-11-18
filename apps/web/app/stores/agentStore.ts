import { defineStore } from 'pinia'
import {
  agentPartsFromWire,
  applyAgentFrame,
  readAgentStream
} from '~/shared/utils/agentStream'
import { graftTurn } from '~/shared/utils/agentThread'
import { agentFileWire, type AgentFilePart } from '~/shared/utils/agentUpload'
import { useAgentConversations } from './agentConversations'

interface SendOptions {
  parentId?: string
  webSearch?: boolean
}

const RECONNECTS = 3

const fromWire = (w: AgentWireMessage): AgentMessage => ({
  id: w.id,
  parent_id: w.parent_id,
  role: w.role,
  parts: agentPartsFromWire(w.parts),
  status: w.status,
  run_id: w.run_id,
  sibling_ids: w.sibling_ids?.length ? w.sibling_ids : [w.id],
  feedback: w.feedback ?? null
})

export const useAgentStore = defineStore('moyu-agent', () => {
  const api = useApi()
  const config = useRuntimeConfig()
  const list = useAgentConversations(api)

  const persona = ref<AgentPersona | null>(null)
  const quota = ref<AgentQuota | null>(null)
  const status = ref<'idle' | 'ready' | 'down' | 'disabled'>('idle')
  const threads = reactive(new Map<string, AgentMessage[]>())
  const running = reactive(new Map<string, string>())
  const webSearch = ref(false)

  const controllers = new Map<string, AbortController>()

  const webSearchAvailable = computed(
    () => !!persona.value?.web_search_available
  )

  const failed = (code: number) => {
    if (code === 40300) status.value = 'disabled'
    else if (code === 50331) status.value = 'down'
  }

  const warn = (r: { code: number; message: string }) => {
    failed(r.code)
    useKunMessage(r.message, 'warn')
    if (r.code === 40200) void refreshQuota()
  }

  const init = async () => {
    if (status.value === 'ready') return
    const [p, q] = await Promise.all([
      api.get<AgentPersona>('/agent/persona'),
      api.get<AgentQuota>('/agent/quota'),
      list.refresh()
    ])
    if (p.code !== 0) return failed(p.code)
    persona.value = p.data
    if (q.code === 0) quota.value = q.data
    status.value = 'ready'
  }

  const refreshQuota = async () => {
    const q = await api.get<AgentQuota>('/agent/quota')
    if (q.code === 0) quota.value = q.data
  }

  const threadOf = (id: string) => {
    if (!threads.has(id)) threads.set(id, [])
    return threads.get(id)!
  }

  const open = async (id: string, head?: string) => {
    if (running.has(id)) return
    const r = await api.get<AgentConversationDetail>(
      `/agent/conversations/${id}${head ? `?head=${encodeURIComponent(head)}` : ''}`
    )
    if (r.code !== 0) return r
    threads.set(id, (r.data.messages ?? []).map(fromWire))
    const last = threads.get(id)!.at(-1)
    const live = r.data.active_run_id
    if (live && last?.role === 'assistant' && last.run_id === live) {
      last.parts = []
      last.status = 'streaming'
      void stream(id, live, last)
    }
    return r
  }

  const stream = async (convId: string, runId: string, msg: AgentMessage) => {
    const ctrl = new AbortController()
    controllers.set(convId, ctrl)
    running.set(convId, runId)
    const url = `${config.public.apiBase}/agent/runs/${runId}/stream`
    let lastId: string | undefined
    let finished = false
    const onEvent = (id: string | undefined, data: string) => {
      if (id) lastId = id
      if (data === '[DONE]') {
        finished = true
        return
      }
      const frame = JSON.parse(data) as Record<string, unknown>
      const d = frame.data as Record<string, unknown> | undefined
      if (frame.type === 'data-quota' && quota.value) {
        if (typeof d?.free_left === 'number')
          quota.value.free_left = d.free_left
      } else if (frame.type === 'data-title' && typeof d?.title === 'string') {
        list.patch(convId, { title: d.title })
      }
      applyAgentFrame(msg, frame)
    }
    let gone = false
    for (let attempt = 0; !finished && attempt <= RECONNECTS; attempt++) {
      try {
        if (
          (await readAgentStream(url, lastId, ctrl.signal, onEvent)) === 'gone'
        ) {
          gone = true
          break
        }
      } catch (err) {
        if (ctrl.signal.aborted) break
        if (attempt === RECONNECTS) {
          msg.status = 'failed'
          msg.error = (err as Error).message
        } else {
          await new Promise((r) => setTimeout(r, 1000 * (attempt + 1)))
        }
      }
    }
    if (msg.status === 'streaming' && !gone) msg.status = 'complete'
    controllers.delete(convId)
    running.delete(convId)
    if (gone) await open(convId)
    await list.refresh()
    if (!list.find(convId)?.title) setTimeout(() => void list.refresh(), 4000)
  }

  const begin = (
    convId: string,
    anchorId: string | null,
    r: AgentSendResult,
    user: AgentMessage | null
  ) => {
    const assistant: AgentMessage = {
      id: r.assistant_message_id,
      parent_id: r.user_message_id,
      role: 'assistant',
      parts: [],
      status: 'streaming',
      run_id: r.run_id,
      sibling_ids: [r.assistant_message_id],
      feedback: null
    }
    const thread = threadOf(convId)
    graftTurn(thread, anchorId, user ? [user, assistant] : [assistant])
    list.patch(convId, {
      updated_at: new Date().toISOString(),
      active_run_id: r.run_id
    })
    void stream(convId, r.run_id, thread.at(-1)!)
  }

  const postRun = async (path: string, body: Record<string, unknown>) => {
    const key = crypto.randomUUID()
    const post = () =>
      api.post<AgentSendResult>(path, body, { 'Idempotency-Key': key })
    const r = await post()
    return r.code === -1 ? post() : r
  }

  const send = async (
    convId: string,
    text: string,
    files: AgentFilePart[],
    opts: SendOptions = {}
  ) => {
    const parentId = opts.parentId ?? threads.get(convId)?.at(-1)?.id
    const textParts = text ? [{ type: 'text', text }] : []
    const r = await postRun(`/agent/conversations/${convId}/messages`, {
      parts: [...textParts, ...files.map(agentFileWire)],
      ...(parentId ? { parent_id: parentId } : {}),
      web_search:
        webSearchAvailable.value && (opts.webSearch ?? webSearch.value)
    })
    if (r.code !== 0) {
      warn(r)
      return false
    }
    begin(convId, parentId ?? null, r.data, {
      id: r.data.user_message_id,
      parent_id: parentId && parentId !== '0' ? parentId : null,
      role: 'user',
      parts: [...agentPartsFromWire(textParts), ...files],
      status: 'complete',
      run_id: r.data.run_id,
      sibling_ids: [r.data.user_message_id],
      feedback: null
    })
    return true
  }

  const regenerate = async (convId: string, userMessageId: string) => {
    if (running.has(convId)) return false
    const r = await postRun(`/agent/conversations/${convId}/regenerate`, {
      message_id: userMessageId,
      web_search: webSearchAvailable.value && webSearch.value
    })
    if (r.code !== 0) {
      warn(r)
      return false
    }
    begin(convId, userMessageId, r.data, null)
    return true
  }

  const switchTo = async (convId: string, messageId: string) => {
    if (running.has(convId)) return
    const r = await open(convId, messageId)
    if (!r || r.code !== 0) {
      if (r) useKunMessage(r.message, 'warn')
      return
    }
    void api.patch(`/agent/conversations/${convId}`, {
      head_message_id: messageId
    })
  }

  const feedback = async (msg: AgentMessage, rating: AgentFeedback) => {
    const prev = msg.feedback
    const next = prev === rating ? null : rating
    msg.feedback = next
    const r = await api.put(`/agent/messages/${msg.id}/feedback`, {
      rating: next ?? 'none'
    })
    if (r.code !== 0) {
      msg.feedback = prev
      useKunMessage(r.message, 'warn')
    }
  }

  const cancel = async (convId: string) => {
    const runId = running.get(convId)
    if (!runId) return
    const r = await api.post(`/agent/runs/${runId}/cancel`)
    if (r.code !== 0) useKunMessage(r.message, 'warn')
  }

  const create = async () => {
    const r = await api.post<AgentConversation>('/agent/conversations', {
      mode: 'assistant'
    })
    if (r.code !== 0) {
      warn(r)
      return null
    }
    list.put(r.data)
    threads.set(r.data.id, [])
    return r.data.id
  }

  const update = async (
    id: string,
    change: { title?: string; starred?: boolean }
  ) => {
    const r = await api.patch<AgentConversation>(
      `/agent/conversations/${id}`,
      change
    )
    if (r.code !== 0) {
      useKunMessage(r.message, 'warn')
      return false
    }
    list.put(r.data)
    return true
  }

  const remove = async (id: string) => {
    const r = await api.delete(`/agent/conversations/${id}`)
    if (r.code !== 0) {
      useKunMessage(r.message, 'warn')
      return false
    }
    controllers.get(id)?.abort()
    list.drop(id)
    threads.delete(id)
    return true
  }

  return {
    persona,
    quota,
    status,
    conversations: list.recent,
    starred: list.starred,
    cursor: list.cursor,
    loadingMore: list.loadingMore,
    findConversation: list.find,
    threads,
    running,
    webSearch,
    webSearchAvailable,
    init,
    loadMore: list.loadMore,
    refreshQuota,
    open,
    create,
    send,
    regenerate,
    switchTo,
    feedback,
    cancel,
    update,
    remove
  }
})
