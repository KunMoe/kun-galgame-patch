<script setup lang="ts">
const props = defineProps<{ card: AgentEntityCard }>()

const DETAIL_FACTS = ['汉化组', '大小', '下载', '更新']

const { coverOf } = useAgentCoverGate()

const title = computed(() => agentCardTitle(props.card))
const name = computed(() =>
  props.card.subtitle !== title.value ? props.card.subtitle : ''
)
const cover = computed(() => coverOf(props.card))
const chips = computed(() => agentResourceChips(props.card))
const facts = computed(() =>
  DETAIL_FACTS.map((label) => ({
    label,
    value: agentCardFact(props.card, label)
  })).filter((f) => f.value)
)
const summary = computed(() => props.card.summary?.trim() ?? '')
</script>

<template>
  <div class="flex flex-col gap-5">
    <header class="flex gap-4">
      <div
        class="bg-default-100 rounded-kun-md relative aspect-[3/4] w-24 shrink-0 overflow-hidden sm:w-28"
      >
        <AgentCover :title="title" :cover="cover" />
      </div>
      <div class="flex min-w-0 flex-1 flex-col justify-center gap-1.5">
        <h3 class="text-lg leading-snug font-bold break-words">
          {{ title }}
        </h3>
        <p v-if="name" class="text-default-500 text-sm break-words">
          {{ name }}
        </p>
      </div>
    </header>

    <div v-if="chips.length" class="flex flex-wrap gap-1.5">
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

    <dl v-if="facts.length" class="flex flex-col gap-1.5 text-sm">
      <div v-for="f in facts" :key="f.label" class="flex gap-3">
        <dt class="text-default-400 w-16 shrink-0">{{ f.label }}</dt>
        <dd class="text-default-700 min-w-0 break-words">{{ f.value }}</dd>
      </div>
    </dl>

    <section v-if="summary" class="flex flex-col gap-1.5">
      <h4 class="text-default-500 text-xs font-medium">补丁说明</h4>
      <p
        class="text-default-700 text-sm leading-relaxed break-words whitespace-pre-line"
      >
        {{ summary }}
      </p>
    </section>

    <p class="text-default-400 text-xs">
      下载链接、提取码和解压密码请在补丁资源页面查看。
    </p>
  </div>
</template>
