<script setup lang="ts">
const props = defineProps<{ card: AgentEntityCard }>()

const { coverOf } = useAgentCoverGate()
const preview = useAgentPreview()

const title = computed(() => agentCardTitle(props.card))
const cover = computed(() => coverOf(props.card))
const isPerson = computed(() => props.card.kind === 'person')
const previewable = computed(() => agentCardPreviewable(props.card))
const caption = computed(() =>
  [agentCardKindLabel(props.card.kind), props.card.subtitle]
    .filter(Boolean)
    .join(' · ')
)
</script>

<template>
  <component
    :is="previewable ? 'button' : 'div'"
    :type="previewable ? 'button' : undefined"
    :aria-label="previewable ? `预览「${title}」` : undefined"
    :class="
      cn(
        'group border-default-200 bg-content1 rounded-kun-md flex w-60 max-w-full min-w-0 items-center gap-2.5 border p-2 text-left',
        previewable && 'hover:bg-default-50 cursor-pointer'
      )
    "
    @click="previewable && preview.open(card)"
  >
    <div
      :class="
        cn(
          'bg-default-100 relative size-11 shrink-0 overflow-hidden',
          isPerson ? 'rounded-full' : 'rounded-kun-md'
        )
      "
    >
      <AgentCover
        :title="title"
        :cover="cover"
        :fit="isPerson ? 'cover' : 'contain'"
      />
    </div>
    <div class="min-w-0">
      <p
        :class="
          cn(
            'line-clamp-1 text-sm font-medium',
            previewable && 'group-hover:text-primary'
          )
        "
      >
        {{ title }}
      </p>
      <p v-if="caption" class="text-default-400 line-clamp-1 text-xs">
        {{ caption }}
      </p>
    </div>
  </component>
</template>
