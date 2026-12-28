// Matches apps/api/internal/history: GET /history/work and /history/resource.
type BrowsingHistoryWork = GalgameCard & { viewed_at: string }

type BrowsingHistoryResource = PatchResource & { viewed_at: string }

interface BrowsingHistoryPage<T> {
  items: T[]
  next_cursor: string
}

interface BrowsingHistorySetting {
  browsing_history: 'on' | 'off'
}
