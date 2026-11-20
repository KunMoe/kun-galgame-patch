<script setup lang="ts">
const { state, close } = useAgentPreview()
const route = useRoute()

const isOpen = computed({
  get: () => state.value.isOpen,
  set: (open) => {
    if (!open) close()
  }
})
const card = computed(() => state.value.card)
const href = computed(() => (card.value ? agentCardHref(card.value) : null))
const title = computed(
  () => `${agentCardKindLabel(card.value?.kind ?? '') || '条目'}预览`
)

watch(() => route.fullPath, close)
onBeforeUnmount(close)

const openDetail = async () => {
  if (!href.value) return
  const to = href.value
  close()
  await navigateTo(to)
}
</script>

<template>
  <KunDrawer
    v-model="isOpen"
    placement="right"
    responsive
    size="lg"
    :title="title"
  >
    <div v-if="card" class="flex h-full flex-col">
      <div class="scrollbar-hide flex-1 overflow-y-auto pb-4">
        <AgentWorkPreviewBody
          v-if="agentCardIsWork(card)"
          :key="card.id"
          :card="card"
        />
        <AgentResourcePreviewBody
          v-else-if="agentCardLayout(card) === 'resource'"
          :key="agentCardKey(card)"
          :card="card"
        />
        <AgentEntityPreviewBody v-else :key="agentCardKey(card)" :card="card" />
      </div>
      <div v-if="href" class="border-default-200 shrink-0 border-t pt-4">
        <KunButton class-name="w-full justify-center" @click="openDetail">
          查看详情
          <KunIcon name="lucide:arrow-right" />
        </KunButton>
      </div>
    </div>
  </KunDrawer>
</template>
