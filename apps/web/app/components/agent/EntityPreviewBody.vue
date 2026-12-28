<script setup lang="ts">
const props = defineProps<{ card: AgentEntityCard }>()

const { coverOf } = useAgentCoverGate()

const title = computed(() => agentCardTitle(props.card))
const altName = computed(() =>
  props.card.title !== title.value ? props.card.title : ''
)
const cover = computed(() => coverOf(props.card))
const isPerson = computed(() => props.card.kind === 'person')
const isCompany = computed(() => props.card.kind === 'company')
const facts = computed(() =>
  (props.card.facts ?? []).filter((f) => f.label && f.value)
)
const summary = computed(() => props.card.summary?.trim() ?? '')
const summaryOpen = ref(false)
</script>

<template>
  <div class="flex flex-col gap-5">
    <header class="flex gap-4">
      <div
        :class="
          cn(
            'bg-default-100 relative shrink-0 overflow-hidden',
            isPerson && 'size-24 rounded-full sm:size-28',
            isCompany && 'rounded-kun-md size-24 sm:size-28',
            !isPerson &&
              !isCompany &&
              'rounded-kun-md aspect-[3/4] w-28 sm:w-32'
          )
        "
      >
        <AgentCover
          :title="title"
          :cover="cover"
          :fit="isCompany ? 'contain' : 'cover'"
        />
      </div>
      <div class="flex min-w-0 flex-1 flex-col justify-center gap-1.5">
        <h3 class="text-lg leading-snug font-bold break-words">
          {{ title }}
        </h3>
        <p v-if="altName" class="text-default-500 text-sm break-words">
          {{ altName }}
        </p>
        <p v-if="card.subtitle" class="text-default-500 text-xs break-words">
          {{ card.subtitle }}
        </p>
      </div>
    </header>

    <dl v-if="facts.length" class="flex flex-col gap-1.5 text-sm">
      <div v-for="(f, i) in facts" :key="i" class="flex gap-3">
        <dt class="text-default-400 w-16 shrink-0">{{ f.label }}</dt>
        <dd class="text-default-700 min-w-0 break-words">{{ f.value }}</dd>
      </div>
    </dl>

    <section v-if="summary" class="flex flex-col items-start gap-1">
      <p
        :class="
          cn(
            'text-default-700 text-sm leading-relaxed whitespace-pre-line',
            !summaryOpen && 'line-clamp-6'
          )
        "
      >
        {{ summary }}
      </p>
      <KunButton
        v-if="summary.length > 160"
        size="sm"
        variant="light"
        @click="summaryOpen = !summaryOpen"
      >
        {{ summaryOpen ? '收起' : '展开' }}
      </KunButton>
    </section>

    <p v-if="!facts.length && !summary" class="text-default-500 text-sm">
      暂时没有更多资料。
    </p>
  </div>
</template>
