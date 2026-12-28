<script setup lang="ts">
withDefaults(
  defineProps<{
    title: string
    cover: AgentCardCover | null
    fit?: 'cover' | 'contain'
  }>(),
  { fit: 'cover' }
)
</script>

<template>
  <div class="bg-default-100 relative size-full overflow-hidden">
    <KunImage
      v-if="cover"
      :src="cover.src"
      :alt="title"
      :thumbhash="cover.thumbhash ?? undefined"
      :object-fit="fit"
      :class-name="cn('size-full', cover.blurred && 'blur-md')"
    />
    <span
      v-else
      class="text-default-400 flex size-full items-center justify-center text-lg font-semibold"
      aria-hidden="true"
    >
      {{ (Array.from(title.trim())[0] ?? '?').toUpperCase() }}
    </span>
  </div>
</template>
