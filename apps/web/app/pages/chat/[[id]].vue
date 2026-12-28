<script setup lang="ts">
import { kunMoyuMoe } from '~/config/moyu-moe'

definePageMeta({ key: 'chat', pageTransition: false })

if (!useSiteFeatures().agentEnabled.value) {
  throw createError({ statusCode: 404, statusMessage: 'Page Not Found' })
}

const route = useRoute()
const userStore = useUserStore()
const agent = useAgentStore()
const { open: openAuthModal } = useAuthModal()
useKunDisableSeo('AI 帮找')

const openId = computed(() =>
  typeof route.params.id === 'string' && route.params.id
    ? route.params.id
    : null
)
const history = useAgentHistoryDrawer()
watch(
  () => route.fullPath,
  () => (history.value = false)
)

onMounted(() => {
  if (userStore.isLoggedIn) void agent.init()
})
watch(
  () => userStore.isLoggedIn,
  (loggedIn) => {
    if (loggedIn) void agent.init()
  }
)
</script>

<template>
  <div class="h-[calc(100dvh-6rem)] min-h-[420px] w-full">
    <div v-if="!userStore.isLoggedIn" class="mt-10 space-y-3 text-center">
      <KunNull description="登录后即可让 AI 帮你找 Galgame 和补丁" />
      <KunButton color="primary" @click="openAuthModal()">登录</KunButton>
    </div>
    <ClientOnly v-else>
      <div
        v-if="agent.status === 'disabled'"
        class="text-default-500 flex h-full items-center justify-center text-sm"
      >
        本站的 AI 助手暂未开放。
      </div>
      <div
        v-else-if="agent.status === 'down'"
        class="text-default-500 flex h-full items-center justify-center text-sm"
      >
        AI 助手暂不可用，请稍后刷新页面再试。
      </div>
      <KunChatLayout
        v-else-if="agent.status === 'ready'"
        show-conversation
        sidebar-width="18rem"
      >
        <template #sidebar>
          <AgentSidebar :open-id="openId" />
        </template>
        <AgentPane :id="openId" />
      </KunChatLayout>
      <div v-else class="flex h-full items-center justify-center">
        <KunLoading />
      </div>

      <template v-if="agent.status === 'ready'">
        <KunDrawer
          v-model="history"
          placement="left"
          :responsive="false"
          :with-container="false"
          :is-show-close-button="false"
          size="sm"
          aria-label="对话历史"
        >
          <div class="flex items-center gap-2 px-3 pt-3">
            <NuxtLink
              to="/chat"
              class="flex min-w-0 items-center gap-2"
              :aria-label="`${kunMoyuMoe.titleShort} AI 帮找`"
              @click="history = false"
            >
              <img src="/favicon.webp" alt="" class="size-7 rounded-lg" />
              <span class="text-foreground truncate font-bold">
                {{ kunMoyuMoe.titleShort }}
              </span>
            </NuxtLink>
            <KunButton
              variant="light"
              color="default"
              size="sm"
              is-icon-only
              aria-label="关闭"
              class-name="ml-auto shrink-0"
              @click="history = false"
            >
              <KunIcon name="lucide:x" class="size-4" />
            </KunButton>
          </div>
          <AgentSidebar :open-id="openId" class="min-h-0 flex-1" />
        </KunDrawer>
        <AgentPreview />
        <AgentMemoryModal />
      </template>
    </ClientOnly>
  </div>
</template>
