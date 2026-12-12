<script setup lang="ts">
const enabled = defineModel<boolean | null>({ default: null })
const emit = defineEmits<{ cleared: [] }>()

const api = useApi()
const failed = ref(false)
const busy = ref(false)

onMounted(async () => {
  if (enabled.value !== null) return
  const res = await api.get<BrowsingHistorySetting>('/history/setting')
  if (res.code !== 0) {
    failed.value = true
    return
  }
  enabled.value = res.data.browsing_history !== 'off'
})

const toggle = async (next: boolean) => {
  if (busy.value || enabled.value === null) return
  if (!next) {
    const ok = await useKunAlert({
      title: '关闭浏览记录？',
      message:
        '关闭后会立即清空您在鲲 Galgame 补丁和其他 NextMoe 站点的全部浏览记录，之后也不再记录。',
      type: 'danger',
      confirmText: '关闭并清空'
    })
    if (!ok) return
  }
  busy.value = true
  const res = await api.put<BrowsingHistorySetting>('/history/setting', {
    browsing_history: next ? 'on' : 'off'
  })
  busy.value = false
  if (res.code !== 0) {
    useKunMessage(res.message || '设置失败，请稍后再试', 'error')
    return
  }
  enabled.value = res.data.browsing_history !== 'off'
  if (!enabled.value) emit('cleared')
  useKunMessage(
    enabled.value ? '已开启浏览记录' : '浏览记录已关闭并清空',
    'success'
  )
}

const clearEverySite = async () => {
  const ok = await useKunAlert({
    title: '清空所有站点的浏览记录？',
    message:
      '会删除您在鲲 Galgame 补丁和其他 NextMoe 站点上的全部浏览记录，无法恢复。之后仍会继续记录。',
    type: 'danger',
    confirmText: '全部清空'
  })
  if (!ok) return
  busy.value = true
  const res = await api.delete('/history?scope=all')
  busy.value = false
  if (res.code !== 0) {
    useKunMessage(res.message || '清空失败，请稍后再试', 'error')
    return
  }
  emit('cleared')
  useKunMessage('所有站点的浏览记录已清空', 'success')
}
</script>

<template>
  <div class="space-y-3">
    <KunSwitch
      :model-value="enabled ?? false"
      :disabled="enabled === null || busy"
      label="记录我的浏览记录"
      description="开启时，您登录后看过的游戏和补丁资源会出现在「浏览记录」里，只有您自己能看到，保留 90 天。关闭后会立即清空所有记录，之后也不再保存。这个开关在 NextMoe 各站通用。"
      :error="failed ? '设置读取失败，请刷新页面后重试' : ''"
      @update:model-value="toggle"
    />
    <div class="flex justify-end">
      <KunButton
        size="sm"
        variant="light"
        color="danger"
        :disabled="busy"
        @click="clearEverySite"
      >
        <KunIcon name="lucide:trash-2" class="size-4" />
        清空所有站点的浏览记录
      </KunButton>
    </div>
  </div>
</template>
