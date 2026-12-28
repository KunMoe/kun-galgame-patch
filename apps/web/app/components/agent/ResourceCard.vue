<script setup lang="ts">
const props = defineProps<{ card: AgentEntityCard }>()

const MAX_CHIPS = 5

const { coverOf } = useAgentCoverGate()
const preview = useAgentPreview()

const title = computed(() => agentCardTitle(props.card))
const name = computed(() =>
  props.card.subtitle !== title.value ? props.card.subtitle : ''
)
const cover = computed(() => coverOf(props.card))
const chips = computed(() =>
  agentResourceChips(props.card)
    .filter((c) => c.label !== 'AI 模型')
    .slice(0, MAX_CHIPS)
)
const stats = computed(() =>
  [
    { icon: 'lucide:database', value: agentCardFact(props.card, '大小') },
    { icon: 'lucide:download', value: agentCardFact(props.card, '下载') },
    { icon: 'lucide:clock', value: agentCardFact(props.card, '更新') }
  ].filter((s) => s.value)
)
</script>

<template>
  <button
    type="button"
    :aria-label="`预览「${title}」的补丁资源`"
    class="group border-default-200 bg-content1 hover:bg-default-50 rounded-kun-md flex w-full min-w-0 cursor-pointer gap-3 border p-2 text-left"
    @click="preview.open(card)"
  >
    <div
      class="bg-default-100 rounded-kun-md relative aspect-[3/4] w-14 shrink-0 self-start overflow-hidden"
    >
      <AgentCover :title="title" :cover="cover" />
    </div>
    <div class="flex min-w-0 flex-1 flex-col gap-1">
      <p
        class="group-hover:text-primary line-clamp-1 text-sm leading-snug font-medium"
      >
        {{ title }}
      </p>
      <p v-if="name" class="text-default-500 line-clamp-1 text-xs">
        {{ name }}
      </p>
      <div v-if="chips.length" class="flex flex-wrap gap-1">
        <KunChip
          v-for="c in chips"
          :key="c.key"
          size="sm"
          variant="flat"
          :color="c.color"
        >
          {{ c.value }}
        </KunChip>
      </div>
      <div
        v-if="stats.length"
        class="text-default-400 mt-auto flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[11px]"
      >
        <span v-for="s in stats" :key="s.icon" class="flex items-center gap-1">
          <KunIcon :name="s.icon" class="size-3" />
          {{ s.value }}
        </span>
      </div>
    </div>
  </button>
</template>
