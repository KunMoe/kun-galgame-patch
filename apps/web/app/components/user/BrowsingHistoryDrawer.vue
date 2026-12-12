<script setup lang="ts">
type Kind = 'work' | 'resource'

const open = useBrowsingHistoryDrawer()
const api = useApi()
const userStore = useUserStore()
const route = useRoute()

const tabs = [
  { value: 'work', textValue: '游戏' },
  { value: 'resource', textValue: '补丁资源' }
]
const active = ref<Kind>('work')
const enabled = ref<boolean | null>(null)

const createFeed = <T extends { id: number }>(kind: Kind) => {
  const items = shallowRef<T[]>([])
  const cursor = ref('')
  const loaded = ref(false)
  const loading = ref(false)
  const failed = ref(false)

  const reset = (done = false) => {
    items.value = []
    cursor.value = ''
    loaded.value = done
    failed.value = false
  }

  const load = async (more = false) => {
    if (loading.value || (more && !cursor.value)) return
    loading.value = true
    const query = more ? `?cursor=${encodeURIComponent(cursor.value)}` : ''
    const res = await api.get<BrowsingHistoryPage<T>>(
      `/history/${kind}${query}`
    )
    loading.value = false
    if (res.code !== 0) {
      if (more) useKunMessage(res.message || '加载失败', 'error')
      else failed.value = true
      return
    }
    const seen = new Set(more ? items.value.map((it) => it.id) : [])
    const fresh = res.data.items.filter((it) => !seen.has(it.id))
    items.value = more ? [...items.value, ...fresh] : fresh
    cursor.value = res.data.next_cursor
    loaded.value = true
    failed.value = false
  }

  return reactive({ items, cursor, loaded, loading, failed, load, reset })
}

const works = createFeed<BrowsingHistoryWork>('work')
const resources = createFeed<BrowsingHistoryResource>('resource')
const current = computed(() => (active.value === 'work' ? works : resources))

watch(open, (v) => {
  if (!v || userStore.user.id <= 0) return
  enabled.value = null
  works.reset()
  resources.reset()
  current.value.load()
})
watch(active, () => {
  if (open.value && !current.value.loaded) current.value.load()
})
watch(
  () => route.fullPath,
  () => (open.value = false)
)

const onCleared = () => {
  works.reset(true)
  resources.reset(true)
}

const clearing = ref(false)
const clearSite = async () => {
  const ok = await useKunAlert({
    title: '清空本站浏览记录？',
    message:
      '您在鲲 Galgame 补丁看过的游戏和补丁资源记录会被删除，无法恢复。之后仍会继续记录。',
    type: 'danger',
    confirmText: '清空'
  })
  if (!ok) return
  clearing.value = true
  const res = await api.delete('/history')
  clearing.value = false
  if (res.code !== 0) {
    useKunMessage(res.message || '清空失败，请稍后再试', 'error')
    return
  }
  onCleared()
  useKunMessage('本站浏览记录已清空', 'success')
}

const viewedText = (at: string) => `${formatTimeDifference(at)}浏览`
</script>

<template>
  <KunDrawer v-model="open" placement="right" size="lg" title="浏览记录">
    <KunNull
      v-if="userStore.user.id <= 0"
      description="登录后才能查看浏览记录"
    />
    <div v-else class="space-y-4">
      <UserBrowsingHistorySetting v-model="enabled" @cleared="onCleared" />

      <div class="flex items-center justify-between gap-2">
        <KunTab
          v-model="active"
          :items="tabs"
          variant="underlined"
          color="primary"
          size="sm"
        />
        <KunButton
          v-if="enabled"
          size="sm"
          variant="light"
          color="danger"
          :disabled="clearing"
          @click="clearSite"
        >
          <KunIcon name="lucide:trash-2" class="size-4" />
          清空本站
        </KunButton>
      </div>

      <KunNull
        v-if="enabled === false"
        description="浏览记录已关闭，不会保存您的浏览记录"
      />
      <KunLoading
        v-else-if="current.loading && !current.items.length"
        description="加载中..."
      />
      <KunNull
        v-else-if="current.failed"
        description="浏览记录暂时读取不到，请稍后再试"
      />
      <KunNull
        v-else-if="!current.items.length"
        description="还没有浏览记录，去逛逛吧"
      />
      <template v-else>
        <GalgameList v-if="active === 'work'" :items="works.items">
          <template #meta="{ item }">
            <p class="text-default-500 mt-1 text-xs">
              {{ viewedText(item.viewed_at) }}
            </p>
          </template>
        </GalgameList>
        <div v-else class="space-y-3">
          <div v-for="r in resources.items" :key="r.id" class="space-y-1">
            <ResourceCard :resource="r" />
            <p class="text-default-500 px-1 text-xs">
              {{ viewedText(r.viewed_at) }}
            </p>
          </div>
        </div>
        <div v-if="current.cursor" class="flex justify-center">
          <KunButton
            variant="flat"
            :disabled="current.loading"
            @click="current.load(true)"
          >
            {{ current.loading ? '加载中...' : '加载更多' }}
          </KunButton>
        </div>
      </template>
    </div>
  </KunDrawer>
</template>
