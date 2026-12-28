<script setup lang="ts">
import {
  SUPPORTED_LANGUAGE_MAP,
  SUPPORTED_PLATFORM_MAP,
  SUPPORTED_TYPE_MAP
} from '~/constants/resource'

const props = defineProps<{ card: AgentEntityCard }>()

const MAX_TAGS = 12
const INTRO_LANGS: Language[] = ['zh-cn', 'zh-tw', 'ja-jp', 'en-us']

const api = useApi()
const { coverOf, showsWork, stance } = useAgentCoverGate()

const detail = ref<PatchDetail | null>(null)
const status = ref<'loading' | 'ready' | 'gated' | 'failed'>('loading')

onMounted(async () => {
  const r = await api.get<PatchDetail>(`/patch/${props.card.id}/detail`)
  if (r.code === 0 && r.data) {
    detail.value = r.data
    status.value = 'ready'
  } else {
    status.value =
      props.card.content_limit === 'nsfw' && stance.value === 'hide'
        ? 'gated'
        : 'failed'
  }
})

const title = computed(() =>
  detail.value
    ? getPreferredLanguageText(detail.value.name) || agentCardTitle(props.card)
    : agentCardTitle(props.card)
)
const altName = computed(() => {
  const ja = detail.value?.name['ja-jp']
  const fallback = props.card.title
  const alt = ja && ja !== title.value ? ja : fallback
  return alt !== title.value ? alt : ''
})
const graded = computed(
  () =>
    props.card.content_limit === 'nsfw' ||
    detail.value?.content_limit === 'nsfw'
)
const masked = computed(
  () => !showsWork({ content_limit: graded.value ? 'nsfw' : 'sfw' })
)
const cover = computed((): AgentCardCover | null => {
  if (masked.value) return null
  const src = resolveCoverUrl(detail.value)
  if (src)
    return {
      src,
      thumbhash: resolveCoverThumbhash(detail.value) || null,
      blurred: graded.value && stance.value === 'blur'
    }
  return coverOf(props.card)
})
const releaseDate = computed(
  () =>
    detail.value?.release_date?.slice(0, 10) || props.card.release_date || ''
)
const companies = computed(() =>
  detail.value?.officials.length
    ? detail.value.officials.map((o) => o.name)
    : (props.card.companies ?? [])
)
const externalRatings = computed(() => agentCardRatingsText(props.card))
const labels = (values: string[] | undefined, map: Record<string, string>) =>
  (values ?? []).map((v) => map[v] ?? v).join('、')
const patchFacts = computed(() => {
  const d = detail.value
  if (!d) return []
  return [
    { label: '补丁', value: d.count.resource ? `${d.count.resource} 个` : '' },
    { label: '类型', value: labels(d.type, SUPPORTED_TYPE_MAP) },
    { label: '语言', value: labels(d.language, SUPPORTED_LANGUAGE_MAP) },
    { label: '平台', value: labels(d.platform, SUPPORTED_PLATFORM_MAP) }
  ].filter((f) => f.value)
})
const tags = computed(() =>
  (detail.value?.tags ?? [])
    .filter((t) => t.spoiler_level === 0)
    .slice(0, MAX_TAGS)
    .map((t) => ({
      id: String(t.id),
      name: t.name,
      href: `/galgame/tag/${t.id}`
    }))
)
const intro = computed(() => {
  const md = detail.value?.introduction_markdown
  if (!md) return props.card.summary?.trim() ?? ''
  const lang = INTRO_LANGS.find((l) => md[l]?.trim())
  return lang ? markdownToText(md[lang]).trim() : ''
})
const introOpen = ref(false)
</script>

<template>
  <div class="flex flex-col gap-5">
    <header class="flex gap-4">
      <div
        class="bg-default-100 rounded-kun-md relative aspect-[3/4] w-28 shrink-0 overflow-hidden sm:w-32"
      >
        <AgentCover :title="title" :cover="cover" />
      </div>
      <div class="flex min-w-0 flex-1 flex-col justify-center gap-1.5">
        <h3 class="text-lg leading-snug font-bold break-words">
          {{ title }}
        </h3>
        <p v-if="altName" class="text-default-500 text-sm break-words">
          {{ altName }}
        </p>
        <dl class="text-default-500 flex flex-col gap-0.5 text-xs">
          <div v-if="releaseDate" class="flex gap-2">
            <dt class="text-default-400 shrink-0">发售</dt>
            <dd>{{ releaseDate }}</dd>
          </div>
          <div v-if="companies.length" class="flex gap-2">
            <dt class="text-default-400 shrink-0">会社</dt>
            <dd class="min-w-0 break-words">{{ companies.join('、') }}</dd>
          </div>
          <div v-if="externalRatings" class="flex gap-2">
            <dt class="text-default-400 shrink-0">外站</dt>
            <dd class="min-w-0 break-words">{{ externalRatings }}</dd>
          </div>
          <div v-if="detail?.view" class="flex gap-2">
            <dt class="text-default-400 shrink-0">浏览</dt>
            <dd>{{ detail.view }}</dd>
          </div>
        </dl>
      </div>
    </header>

    <div v-if="status === 'loading'" class="space-y-2">
      <div class="bg-default-100 rounded-kun-md h-4 w-full animate-pulse" />
      <div class="bg-default-100 rounded-kun-md h-4 w-5/6 animate-pulse" />
      <div class="bg-default-100 rounded-kun-md h-4 w-2/3 animate-pulse" />
    </div>

    <p v-else-if="status === 'gated'" class="text-default-500 text-sm">
      这部作品含成人内容，开启成人内容后可以在详情页查看。
    </p>

    <p v-else-if="status === 'failed'" class="text-default-500 text-sm">
      作品信息暂时读不到，可以直接打开详情页看看。
    </p>

    <template v-else>
      <dl v-if="patchFacts.length" class="flex flex-col gap-1.5 text-sm">
        <div v-for="f in patchFacts" :key="f.label" class="flex gap-3">
          <dt class="text-default-400 w-10 shrink-0">{{ f.label }}</dt>
          <dd class="text-default-700 min-w-0 break-words">{{ f.value }}</dd>
        </div>
      </dl>
      <p v-else class="text-default-500 text-sm">
        本站暂时还没有这部作品的补丁。
      </p>
      <AgentTagChips v-if="tags.length" :tags="tags" />
      <section v-if="intro && !masked" class="flex flex-col items-start gap-1">
        <p
          :class="
            cn(
              'text-default-700 text-sm leading-relaxed whitespace-pre-line',
              !introOpen && 'line-clamp-6'
            )
          "
        >
          {{ intro }}
        </p>
        <KunButton
          v-if="intro.length > 160"
          size="sm"
          variant="light"
          @click="introOpen = !introOpen"
        >
          {{ introOpen ? '收起' : '展开' }}
        </KunButton>
      </section>
    </template>
  </div>
</template>
