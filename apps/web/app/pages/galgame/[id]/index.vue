<script setup lang="ts">
import {
  GALGAME_AGE_LIMIT_DETAIL,
  GALGAME_AGE_LIMIT_MAP
} from '~/constants/galgame'
import {
  SUPPORTED_TYPE_MAP,
  SUPPORTED_LANGUAGE_MAP,
  SUPPORTED_PLATFORM_MAP
} from '~/constants/resource'
import { kunMoyuMoe } from '~/config/moyu-moe'

const route = useRoute()
const api = useApi()
const userStore = useUserStore()
const settingStore = useSettingStore()

const galgameId = computed(() => Number(route.params.id))

const coversOpen = ref(false)

type PatchHeaderOrMove = PatchHeader & {
  moved_to?: number
  deleted?: WorkDeletion
}

const { data: header } = await useAsyncData<PatchHeaderOrMove | null>(
  () => `patch-${galgameId.value}`,
  async () => {
    const res = await api.get<PatchHeaderOrMove | WorkDeletion>(
      `/patch/${galgameId.value}`
    )
    if (res.code === 0) return res.data as PatchHeaderOrMove
    if (res.code === WORK_DELETED_CODE) {
      return { deleted: res.data as WorkDeletion } as PatchHeaderOrMove
    }
    return null
  }
)

// When catalog merges a work away, this page answers with the successor ALONE,
// in place of the record -- the same shape /galgame/official/:id already 301s
// on. Reading it as a record rendered a header with no id and threw a 500,
// because the merge erases the claim naming the work and patch_redirect is the
// only place the successor is still written down.
const movedTo = (v: PatchHeaderOrMove | null | undefined) => v?.moved_to ?? 0
// Carry the query and hash across. A comment notice links
// /galgame/<id>?tab=comment#comment-<n>, and hopping to the bare path dropped
// the reader on the info tab of a page they were sent to a comment on.
const hopTo = (to: number) =>
  navigateTo(
    { path: `/galgame/${to}`, query: route.query, hash: route.hash },
    { redirectCode: 301, replace: true }
  )

const moved = movedTo(header.value)
if (moved > 0) await hopTo(moved)
watch(header, (v) => {
  const to = movedTo(v)
  if (to > 0) hopTo(to)
})

const deletion = computed(() => header.value?.deleted ?? null)
if (deletion.value) {
  const event = useRequestEvent()
  if (event) setResponseStatus(event, 410)
}

const patch = computed(() =>
  header.value?.moved_to || header.value?.deleted ? null : header.value
)

useViewBeacon(() => (patch.value ? `/history/work/${patch.value.id}` : null))

const chipUserId = computed(
  () => patch.value?.creator?.id ?? patch.value?.user?.id ?? 0
)
const { data: chipUserInfo } = await useAsyncData<UserInfo | null>(
  () => `patch-chip-user-${chipUserId.value}`,
  async () => {
    if (!chipUserId.value) return null
    const res = await api.get<UserInfo>(`/user/${chipUserId.value}/floating`)
    return res.code === 0 ? res.data : null
  },
  { watch: [chipUserId] }
)
const creatorDescription = computed(
  () => `已发布 ${chipUserInfo.value?.resource_count ?? 0} 个游戏补丁`
)

const { stance } = useKunNsfwStance()

const shouldShowNsfwConfirm = computed(() => {
  if (patch.value) return false
  if (userStore.user.id > 0) return false
  if (stance.value !== 'hide') return false
  if (settingStore.isNsfwAcked(galgameId.value)) return false
  return true
})

// A signed-in reader has no per-page ack: their stance is an account setting,
// so the fix is one switch away rather than a confirm on this page. Like the
// anonymous branch above, this cannot tell "hidden by the gate" from "does not
// exist" — the API answers the same 404 for both — so the wording hedges.
const shouldShowStancePrompt = computed(
  () => !patch.value && userStore.user.id > 0 && stance.value === 'hide'
)

const isNsfwPatch = computed(() => patch.value?.content_limit !== 'sfw')

const confirmNsfw = () => {
  settingStore.ackNsfw(galgameId.value)
  if (import.meta.client) location.reload()
}

const displayName = computed(() =>
  patch.value ? getPreferredLanguageText(patch.value.name) : ''
)

const heroSrc = computed(
  () => resolveCoverUrl(patch.value) || '/kungalgame-trans.webp'
)

const heroThumbhash = computed(() => resolveCoverThumbhash(patch.value))

const releaseDate = computed(
  () => patch.value?.release_date?.slice(0, 10) ?? ''
)

const isOnSite = computed(() => patch.value?.is_on_forum !== false)
const hasResources = computed(() => (patch.value?.count?.resource ?? 0) > 0)

const isR18Patch = patch.value?.type?.includes('r18') ?? false
if (
  patch.value &&
  patch.value.content_limit === 'sfw' &&
  !isR18Patch &&
  patch.value.indexed
) {
  const p = patch.value
  const base = displayName.value || `补丁 ${galgameId.value}`
  const cover = resolveBannerUrl(p) || undefined

  const canonicalPath = `/galgame/${galgameId.value}`
  const canonicalUrl = `${kunMoyuMoe.domain.main}${canonicalPath}`

  const jaName = p.name['ja-jp']
  const title = jaName && jaName !== base ? `${base} | ${jaName}` : base

  const typeLabels = p.type.map((t) => SUPPORTED_TYPE_MAP[t]).filter(Boolean)
  const langLabels = p.language
    .map((l) => SUPPORTED_LANGUAGE_MAP[l])
    .filter(Boolean)
  const platLabels = p.platform
    .map((pl) => SUPPORTED_PLATFORM_MAP[pl])
    .filter(Boolean)
  const description =
    `《${base}》补丁资源下载。` +
    `${typeLabels.length ? `提供${typeLabels.slice(0, 5).join('、')}` : '提供汉化补丁等资源'}` +
    `${platLabels.length ? `，支持 ${platLabels.join('、')}` : ''}` +
    `${langLabels.length ? `，语言 ${langLabels.join('、')}` : ''}。` +
    `开源免费、CDN 加速下载。`

  useKunSeoMeta(
    {
      title,
      description,
      ogType: 'article',
      ...(cover && { ogImage: cover }),
      articlePublishedTime: new Date(p.created).toISOString(),
      articleModifiedTime: new Date(p.resource_update_time).toISOString()
    },
    undefined,
    canonicalPath
  )

  const alternateNames = (['ja-jp', 'en-us', 'zh-cn', 'zh-tw'] as const)
    .map((l) => p.name[l])
    .filter((n): n is string => !!n && n !== base)
  const videoGameLd: Record<string, unknown> = {
    '@context': 'https://schema.org',
    '@type': 'VideoGame',
    name: base,
    url: canonicalUrl,
    datePublished: p.release_date || new Date(p.created).toISOString(),
    dateModified: new Date(p.resource_update_time).toISOString(),
    ...(alternateNames.length && { alternateName: alternateNames }),
    ...(cover && { image: cover }),
    ...(p.galgame?.original_language && {
      inLanguage: p.galgame.original_language
    }),
    ...(platLabels.length && { gamePlatform: platLabels }),
    ...(typeLabels.length && { keywords: typeLabels.join(', ') }),
    interactionStatistic: [
      {
        '@type': 'InteractionCounter',
        interactionType: { '@type': 'WatchAction' },
        userInteractionCount: p.view
      },
      {
        '@type': 'InteractionCounter',
        interactionType: { '@type': 'LikeAction' },
        userInteractionCount: p.count.favorite_by
      }
    ]
  }
  const breadcrumbLd: Record<string, unknown> = {
    '@context': 'https://schema.org',
    '@type': 'BreadcrumbList',
    itemListElement: [
      {
        '@type': 'ListItem',
        position: 1,
        name: '首页',
        item: kunMoyuMoe.domain.main
      },
      {
        '@type': 'ListItem',
        position: 2,
        name: 'Galgame 补丁',
        item: `${kunMoyuMoe.domain.main}/galgame`
      },
      { '@type': 'ListItem', position: 3, name: base, item: canonicalUrl }
    ]
  }
  useHead({
    script: [
      {
        id: 'schema-org-video-game',
        type: 'application/ld+json',
        innerHTML: JSON.stringify(videoGameLd)
      },
      {
        id: 'schema-org-breadcrumb',
        type: 'application/ld+json',
        innerHTML: JSON.stringify(breadcrumbLd)
      }
    ]
  })
} else {
  useKunDisableSeo(displayName.value || `补丁 ${galgameId.value}`)
}

onMounted(async () => {
  if (!isOnSite.value) return
  await api.put(`/patch/${galgameId.value}/view`).catch(() => {})
})

provide('patch', patch)

// One page, four panels. Three of them were routes — /patch/:id/introduction,
// /resource and /comment — and the tab now rides a query so a link can still
// name one. `intro` is the default and carries no query, which keeps the
// canonical URL a bare /galgame/<id>.
const TABS = [
  { value: 'intro', textValue: 'Galgame 信息' },
  { value: 'resource', textValue: '补丁资源下载' },
  { value: 'rating', textValue: '玩家评分' },
  { value: 'comment', textValue: '游戏评论' }
]

const router = useRouter()
const currentTab = computed({
  get: () => {
    const asked = String(route.query.tab ?? '')
    return TABS.some((t) => t.value === asked) ? asked : 'intro'
  },
  set: (value: string) => {
    const query = { ...route.query }
    if (value === 'intro') delete query.tab
    else query.tab = value
    router.replace({ query })
  }
})

const resourceLoading = ref(false)
const ratingLoading = ref(false)
const commentLoading = ref(false)
</script>

<template>
  <div v-if="patch" class="mx-auto w-full max-w-7xl space-y-6 px-3 py-4">
    <div class="flex flex-col gap-6 sm:flex-row">
      <div class="mx-auto w-40 shrink-0 space-y-2 sm:mx-0 sm:w-44 lg:w-52">
        <KunNsfwMask
          :nsfw="isNsfwPatch"
          rounded="rounded-2xl"
          label="封面含成人向内容"
        >
          <KunLightboxGallery>
            <KunLightboxGalleryItem
              :src="heroSrc"
              :alt="displayName"
              as="div"
              class="border-default/20 bg-default-100 w-full overflow-hidden rounded-2xl border shadow-lg"
            >
              <KunImage
                :src="heroSrc"
                :alt="displayName"
                loading="eager"
                fetchpriority="high"
                aspect-ratio="3/4"
                object-fit="cover"
                :thumbhash="heroThumbhash"
                class-name="block w-full"
                image-class-name="transition-transform duration-300 hover:scale-[1.03]"
              />
            </KunLightboxGalleryItem>
          </KunLightboxGallery>
        </KunNsfwMask>

        <KunButton
          variant="light"
          color="default"
          size="sm"
          class-name="w-full"
          @click="coversOpen = true"
        >
          <KunIcon name="lucide:images" class="size-4" />
          查看所有封面
        </KunButton>
        <GalgameCovers v-model="coversOpen" :galgame-id="galgameId" />
      </div>

      <div class="flex min-w-0 flex-1 flex-col gap-4">
        <div class="space-y-2">
          <div class="flex flex-wrap items-center gap-2">
            <h1
              class="text-2xl leading-tight font-bold break-words sm:text-3xl"
            >
              {{ displayName }}
            </h1>
            <KunTooltip
              :text="GALGAME_AGE_LIMIT_DETAIL[patch.content_limit]"
              position="right"
            >
              <KunChip
                :color="patch.content_limit === 'sfw' ? 'success' : 'danger'"
                variant="flat"
              >
                {{ GALGAME_AGE_LIMIT_MAP[patch.content_limit] }}
              </KunChip>
            </KunTooltip>
          </div>

          <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
            <template v-for="(value, key) in patch.name" :key="key">
              <span
                v-if="value && value !== displayName"
                class="text-default-500 text-xs"
              >
                {{ value }}
              </span>
            </template>
          </div>

          <KunPatchAttribute
            :types="patch.type"
            :languages="patch.language"
            :platforms="patch.platform"
            size="sm"
          />

          <div
            v-if="releaseDate"
            class="text-default-500 flex items-center gap-1.5 text-sm"
          >
            <KunIcon name="lucide:calendar" class="size-4" />
            <span>{{ releaseDate }} 发售</span>
          </div>
        </div>

        <div class="space-y-4">
          <div
            class="border-default/20 flex flex-col items-start justify-between gap-4 border-t pt-4 sm:flex-row sm:items-center"
          >
            <KunUserChip
              :user="toKunUser(patch.creator ?? patch.user)"
              :description="creatorDescription"
            />
            <KunCardStats
              v-if="hasResources"
              :patch="{ ...patch, created: patch.created }"
              :disable-tooltip="false"
              :is-mobile="false"
            />
            <KunChip v-else color="default" variant="flat" size="sm">
              暂无补丁
            </KunChip>
          </div>

          <PatchHeaderActions :patch="patch" />
        </div>
      </div>
    </div>

    <KunTab
      v-model="currentTab"
      :items="TABS"
      variant="underlined"
      color="primary"
      size="md"
    />

    <KunTabPanels v-model="currentTab">
      <KunTabPanel value="intro">
        <PatchPanelIntroduction />
      </KunTabPanel>

      <!-- This site's own data is fetched when its tab is opened; the Galgame
           information above comes from the catalog read the page already
           made. -->
      <KunTabPanel value="resource" mount="lazy" :loading="resourceLoading">
        <PatchPanelResource @update:loading="resourceLoading = $event" />
      </KunTabPanel>

      <KunTabPanel value="rating" mount="lazy" :loading="ratingLoading">
        <PatchPanelRating @update:loading="ratingLoading = $event" />
      </KunTabPanel>

      <KunTabPanel value="comment" mount="lazy" :loading="commentLoading">
        <PatchPanelComment @update:loading="commentLoading = $event" />
      </KunTabPanel>
    </KunTabPanels>
  </div>

  <GalgameDeleted v-else-if="deletion" :deletion="deletion" />

  <div
    v-else-if="shouldShowNsfwConfirm"
    class="mx-auto flex w-full max-w-xl flex-col items-center gap-6 px-4 py-16 text-center"
  >
    <div
      class="bg-danger/10 text-danger flex size-16 items-center justify-center rounded-full"
    >
      <KunIcon name="lucide:shield-alert" class="size-8" />
    </div>
    <div class="space-y-2">
      <h1 class="text-2xl font-bold">该 Galgame 含有 NSFW 内容</h1>
      <p class="text-default-500 text-sm leading-relaxed">
        您需要点击下方按钮以确认查看。<br />
        登录后无需每次确认。
      </p>
    </div>
    <div class="flex flex-col gap-2 sm:flex-row">
      <KunButton color="danger" size="md" @click="confirmNsfw">
        我已知晓，仍要查看
      </KunButton>
      <NuxtLink to="/">
        <KunButton variant="light" color="default" size="md">
          返回首页
        </KunButton>
      </NuxtLink>
    </div>
  </div>

  <div
    v-else-if="shouldShowStancePrompt"
    class="mx-auto flex w-full max-w-xl flex-col items-center gap-6 px-4 py-16 text-center"
  >
    <div
      class="bg-warning/10 text-warning flex size-16 items-center justify-center rounded-full"
    >
      <KunIcon name="lucide:eye-off" class="size-8" />
    </div>
    <div class="space-y-2">
      <h1 class="text-2xl font-bold">该页面可能含有成人向内容</h1>
      <p class="text-default-500 text-sm leading-relaxed">
        您的账号当前设置为隐藏成人向内容。<br />
        在系统设置中切换为 "模糊" 或 "直接显示" 后即可查看。
      </p>
    </div>
    <div class="flex flex-col gap-2 sm:flex-row">
      <NuxtLink to="/settings/system">
        <KunButton color="primary" size="md">前往设置</KunButton>
      </NuxtLink>
      <NuxtLink to="/">
        <KunButton variant="light" color="default" size="md">
          返回首页
        </KunButton>
      </NuxtLink>
    </div>
  </div>

  <KunNull v-else description="Galgame 不存在" />
</template>
