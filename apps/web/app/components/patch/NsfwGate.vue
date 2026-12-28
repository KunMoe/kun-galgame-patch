<script setup lang="ts">
const props = defineProps<{ galgameId: number }>()

const userStore = useUserStore()
const settingStore = useSettingStore()

const confirm = () => {
  settingStore.ackNsfw(props.galgameId)
  location.reload()
}
</script>

<template>
  <div
    class="mx-auto flex w-full max-w-xl flex-col items-center gap-6 px-4 py-16 text-center"
  >
    <template v-if="userStore.user.id <= 0">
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
    </template>

    <!-- A signed-in reader has no per-game confirm: their stance is an account
         setting, so the fix is one switch away. -->
    <template v-else>
      <div
        class="bg-warning/10 text-warning flex size-16 items-center justify-center rounded-full"
      >
        <KunIcon name="lucide:eye-off" class="size-8" />
      </div>
      <div class="space-y-2">
        <h1 class="text-2xl font-bold">该页面含有成人向内容</h1>
        <p class="text-default-500 text-sm leading-relaxed">
          您的账号当前设置为隐藏成人向内容。<br />
          在系统设置中切换为 "模糊" 或 "直接显示" 后即可查看。
        </p>
      </div>
    </template>

    <div class="flex flex-col gap-2 sm:flex-row">
      <KunButton
        v-if="userStore.user.id <= 0"
        color="danger"
        size="md"
        @click="confirm"
      >
        我已知晓，仍要查看
      </KunButton>
      <NuxtLink v-else to="/settings/system">
        <KunButton color="primary" size="md">前往设置</KunButton>
      </NuxtLink>
      <NuxtLink to="/">
        <KunButton variant="light" color="default" size="md">
          返回首页
        </KunButton>
      </NuxtLink>
    </div>
  </div>
</template>
