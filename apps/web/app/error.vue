<script setup lang="ts">
import type { NuxtError } from '#app'

const props = defineProps<{ error: NuxtError }>()

const status = computed(() => props.error.statusCode ?? 500)

// Nuxt's own messages are English and name the path; only kunPageError's are
// written for the reader.
const text = computed(() => {
  const worded = /[\u4e00-\u9fff]/.test(props.error.message)
  if (worded) return props.error.message
  return status.value < 500 ? '页面不存在' : '页面加载失败，请稍后再试'
})

useKunDisableSeo(text.value)

const goHome = () => clearError({ redirect: '/' })
</script>

<template>
  <NuxtLayout>
    <div
      class="mx-auto flex w-full max-w-xl flex-col items-center justify-center gap-4 px-4 py-16 text-center"
    >
      <p class="text-default-400 text-5xl font-bold">{{ status }}</p>
      <h1 class="text-xl font-bold">{{ text }}</h1>
      <KunButton color="primary" size="md" @click="goHome">返回首页</KunButton>
    </div>
  </NuxtLayout>
</template>
