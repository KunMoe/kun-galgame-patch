// useApi is a thin wrapper over $fetch that always targets the Go API base.
//
// The backend uses a server-side Redis session keyed by the `kun_session`
// httpOnly cookie (see apps/api/internal/middleware/auth.go). There is no
// client-managed access_token — we rely on `credentials: 'include'` so the
// browser attaches the session cookie automatically. OAuth token refresh is
// performed by the server in the background when the upstream token nears
// expiry, so the client has no refresh endpoint to call.
//
// On 401/auth-expired, we surface the error response to the caller; the
// caller (typically a page or store) decides whether to redirect to login.
type ApiBody = Record<string, unknown> | FormData

interface ApiOptions {
  method?: 'GET' | 'POST' | 'PUT' | 'DELETE' | 'PATCH'
  body?: ApiBody
  headers?: Record<string, string>
}

interface ApiResponse<T> {
  code: number
  message: string
  data: T
}

interface ApiError {
  code: number
  message: string
  data?: unknown
}

export const useApi = () => {
  const config = useRuntimeConfig()
  // Dual base: SSR (in-container) uses the docker service URL (apiBaseSsr);
  // the browser uses the host-port public URL. apiBaseSsr is empty outside
  // docker → falls back to public.apiBase.
  const baseUrl =
    (import.meta.server && config.apiBaseSsr
      ? (config.apiBaseSsr as string)
      : config.public.apiBase) || 'http://127.0.0.1:5214/api/v1'

  // `credentials: 'include'` only attaches the session cookie in the BROWSER.
  // During SSR (Nuxt server) there is no cookie jar, so an auth-gated
  // useAsyncData fetch would 401 and the page would hydrate from an empty
  // payload — making logged-in content (messages, chat rooms, ...) render
  // then "disappear" on refresh. Capture the incoming request's Cookie
  // header at setup time and forward it on server-side requests so SSR and
  // CSR agree. Must be read here (composable/setup scope), not inside the
  // async closure.
  //
  // CF-Connecting-IP rides along too: on SSR the API's peer is
  // this container, so without it every server-rendered page counted against
  // one per-IP rate-limit bucket.
  const ssrHeaders = import.meta.server
    ? useRequestHeaders(['cookie', 'cf-connecting-ip'])
    : {}

  // NSFW preference is encoded as the `content_limit` query parameter on
  // every request, per docs/galgame_wiki/00-handbook §16. We append it
  // here (not via header) because wiki's spec explicitly forbids custom
  // headers / JSON-as-header for the NSFW gate. Endpoints that don't care
  // about content_limit ignore the extra query — the API doesn't 400 on
  // unknown params, and the moyu backend only reads it where applicable.
  //
  // Resolution priority (first match wins):
  //   1. The reader's content stance — their NextMoe account's when signed in,
  //      this browser's cookie when not. 'blur' and 'show' both send 'all':
  //      masking a cover is something the browser does to a row it already has.
  //      This is the ONLY way listing pages (home / galgame / resource /
  //      ranking / user-tabs / taxonomy) ever return NSFW content; being
  //      logged-in does NOT flip lists on by itself — per product rule,
  //      "页面上的各种游戏列表只有用户打开显示全部内容才会显示".
  //   2. Detail-page routes (/galgame/<id> or /resource/<id>) for an ANONYMOUS
  //      reader who already confirmed this game in PatchNsfwGate → 'all'. What
  //      they confirm is a game, and a resource id is not one: the resource's
  //      page asks the API which game it is from. A signed-in reader has no
  //      such bypass any more: their stance is an account setting that follows
  //      them everywhere, so 'hide' means hidden on a detail URL too.
  //   3. Default 'sfw' — SEO safe-by-default for anonymous crawlers, and
  //      the default for every list/index/tool surface regardless of
  //      login state.
  //
  // The detail-route regex is intentionally narrow: only game/resource
  // detail pages get the bypass. /galgame/tag/<id>, /galgame/official/<id>
  // and /user/<id> + their child tabs are list-semantics (show many galgames
  // under a tag/label/user) and stay sfw-default — the catalog's own taxonomy
  // detail faces filter server-side under the same nsfw gate.
  //
  // Captured at setup time so a single request closure sees one snapshot;
  // toggling the stance after the request has started doesn't retroactively
  // mutate the in-flight URL. useKunNsfwStance reloads the page when a switch
  // changes this value, and the per-patch confirm flow does the same.
  const setting = useSettingStore()
  const userStore = useUserStore()
  const tagBlockStore = useTagBlockStore()
  const route = useRoute()

  const openedResource = useOpenedResource()

  const hasConfirmed = () => {
    const [, page] = /^\/(galgame|resource)\/\d+/.exec(route.path) ?? []
    if (!page || userStore.user.id > 0) return false
    const id = Number(route.params.id)
    return page === 'galgame'
      ? setting.isNsfwAcked(id)
      : openedResource.value === id
  }

  const contentLimit = (() => {
    const stance = resolveNsfwStance(setting.data, userStore.user)
    if (stance !== 'hide') return stanceToContentLimit(stance)
    return hasConfirmed() ? 'all' : 'sfw'
  })()

  const appendContentLimit = (endpoint: string): string => {
    if (/[?&]content_limit=/.test(endpoint)) return endpoint
    const sep = endpoint.includes('?') ? '&' : '?'
    return `${endpoint}${sep}content_limit=${contentLimit}`
  }

  // `include_empty`: the "显示设置 → 显示无补丁资源的游戏" display pref
  // (settingStore). Appended GLOBALLY — like content_limit — so every moyu
  // galgame-list surface (home / galgame / ranking / user patches / favorites /
  // contributions) honors it; non-list endpoints ignore the extra query.
  //
  // Read LIVE here (NOT snapshotted like contentLimit above) on purpose: the
  // 显示设置 panel lives only on /galgame, and toggling it there calls refresh()
  // — reading the store at request time lets that refetch pick up the new value
  // without the full location.reload() the NSFW switcher needs. Other pages
  // remount on navigation and read the current value at mount anyway.
  //
  // Only sent when enabled: when off (the default) we omit it, and each backend
  // list endpoint defaults to hiding resource-less games (utils.IncludeEmptyGalgames).
  //
  // Search is EXEMPT — it must always surface ALL galgames regardless of the
  // toggle. Most critically the publish-time picker (/galgame/search/publish):
  // when you add the FIRST patch to a game it has resource_count = 0, so a
  // resource-presence filter there would make it unfindable. The site search
  // (/search, /search/overview, /search/quick) and the edit-flow
  // /tag|/official/search proxies are likewise keyword-discovery, not browse
  // lists. (None of them read the param today — we drop it here so the contract
  // is explicit and a future lane can't accidentally honor it.) The regex
  // matches a `/search` path segment: `/search`, `/x/search`, `/search/y`.
  const appendIncludeEmpty = (endpoint: string): string => {
    if (!setting.data.showGalgamesWithoutResource) return endpoint
    if (/\/search(\/|\?|$)/.test(endpoint)) return endpoint
    const sep = endpoint.includes('?') ? '&' : '?'
    return `${endpoint}${sep}include_empty=true`
  }

  // The reader's blocked tags, read live like include_empty so a list refetched
  // right after a block picks it up. GET only: no write takes them.
  const appendTagBlocks = (endpoint: string, method: string): string => {
    if (method !== 'GET') return endpoint
    const query = tagBlockQuery(
      resolveTagBlocks(tagBlockStore.$state, userStore.user.id)
    )
    if (!query) return endpoint
    const sep = endpoint.includes('?') ? '&' : '?'
    return `${endpoint}${sep}${query}`
  }

  // Centralized auto-logout on a definitively-unauthenticated response.
  //
  // Without this the ONLY thing that reacts to a dead server-side session is
  // User.vue's onMounted /auth/me check — which runs once per full page load,
  // NOT on SPA navigation (the top bar lives in the layout and never
  // re-mounts). So a session that expires while the tab stays open would leave
  // the top bar / admin gates / message bell showing the old identity until the
  // next hard refresh, while every auth-gated action silently 401s. Reacting
  // here means ANY request that comes back unauthenticated immediately wipes
  // the persisted identity, so the whole UI flips to logged-out at once.
  //
  // Policy mirrors User.vue EXACTLY: only 40100 (no/expired cookie) and 40101
  // (session dead) wipe the store. Any OTHER non-zero code (5xx, network blip,
  // transient OAuth refresh failure that KEEPS the cookie for the next-request
  // retry) must NOT log out — that was the "登录之后过一会自动退出" bug. The
  // backend answers 40101 only for a session that is really over (gone, logged
  // out, or its refresh token refused as invalid_grant); a refresh that fails
  // for any other reason is a 5xx or 429 and keeps the session.
  //
  // Client-only (store mutation + DOM toast must not run during SSR, where they
  // would desync hydration), and a no-op once already logged out — so a
  // concurrent fan-out of 401s fires exactly one logout + one toast.
  const handleAuthExpiry = (code: number) => {
    if (!import.meta.client) return
    if (code !== 40100 && code !== 40101) return
    if (userStore.user.id <= 0) return
    userStore.logout()
    useKunMessage('登录状态已失效，请重新登录', 'warn')
  }

  // 40399 = the catalog refused a submission/claim because this session's OAuth
  // token predates the `catalog:edit` scope (see apps/api/pkg/errors). The
  // session is otherwise perfectly good, so this must NOT log the user out and
  // must NOT redirect — it only tells them the one thing that fixes it, on a
  // long-lived toast because "log out and back in" is an instruction to follow,
  // not a flash to notice.
  const handleCatalogReauth = (code: number, message?: string) => {
    if (!import.meta.client) return
    if (code !== 40399) return
    useKunMessage(
      message ||
        '登录凭证尚未包含鲲 Galgame 论坛数据的投稿权限，请退出登录后重新登录一次',
      'warn',
      15000
    )
  }

  const request = async <T>(
    endpoint: string,
    options: ApiOptions = {}
  ): Promise<ApiResponse<T>> => {
    const { method = 'GET', body, headers = {} } = options
    const url = `${baseUrl}${appendTagBlocks(appendIncludeEmpty(appendContentLimit(endpoint)), method)}`
    const isForm = body instanceof FormData

    try {
      const res = await $fetch<ApiResponse<T>>(url, {
        method,
        // SSR-only ceiling. A stalled server-side $fetch with no timeout never
        // settles → the awaiting Nitro render hangs forever, pinning its whole
        // render context in the heap and leaking the in/out sockets. Over days
        // these accumulate until the event loop GC-thrashes at 100% CPU.
        // import.meta.server is a build-time constant, so the client bundle
        // keeps its no-timeout behavior (long uploads etc. are unaffected).
        timeout: import.meta.server ? 10000 : undefined,
        body: isForm ? body : body ? JSON.stringify(body) : undefined,
        headers: {
          ...(isForm ? {} : { 'Content-Type': 'application/json' }),
          ...ssrHeaders,
          ...headers
        },
        credentials: 'include'
      })
      // OAuth code 10014 = account banned. Per docs/oauth/api-reference.md
      // the frontend must NOT redirect to /login (re-login hits the same
      // error). Send the user to the dedicated banned-account page instead.
      if (res.code === 10014 && import.meta.client) {
        navigateTo({
          path: '/account-banned',
          query: res.message ? { reason: res.message } : {}
        })
      }
      handleAuthExpiry(res.code)
      handleCatalogReauth(res.code, res.message)
      return res
    } catch (error: unknown) {
      const fetchError = error as { statusCode?: number; data?: ApiError }
      const code = fetchError.data?.code ?? fetchError.statusCode ?? -1
      if (code === 10014 && import.meta.client) {
        navigateTo({
          path: '/account-banned',
          query: fetchError.data?.message
            ? { reason: fetchError.data.message }
            : {}
        })
      }
      handleAuthExpiry(code)
      handleCatalogReauth(code, fetchError.data?.message)
      return {
        code,
        message: fetchError.data?.message ?? 'Request failed',
        // The envelope's own Data, not null: a rejection may carry a body worth
        // reading — a deleted work's page answers 410 with why and when. Every
        // other error path still sends null, so this only ever widens what a
        // caller may find.
        data: (fetchError.data?.data ?? null) as T
      }
    }
  }

  return {
    url: (endpoint: string) => `${baseUrl}${appendContentLimit(endpoint)}`,
    get: <T>(endpoint: string) => request<T>(endpoint, { method: 'GET' }),
    post: <T>(
      endpoint: string,
      body?: ApiBody,
      headers?: Record<string, string>
    ) => request<T>(endpoint, { method: 'POST', body, headers }),
    put: <T>(endpoint: string, body?: Record<string, unknown>) =>
      request<T>(endpoint, { method: 'PUT', body }),
    // The admin deletes send a JSON `{ reason }` body; body is optional so
    // body-less callers are unaffected.
    delete: <T>(endpoint: string, body?: Record<string, unknown>) =>
      request<T>(endpoint, { method: 'DELETE', body }),
    patch: <T>(endpoint: string, body?: Record<string, unknown>) =>
      request<T>(endpoint, { method: 'PATCH', body })
  }
}
