<script setup lang="ts">
/**
 * 列表页共用的标题行：标题、元信息与右侧操作。
 * 素材库、生成台、设定、数值表、任务、导出此前各写一遍，
 * 字号、间距与按钮高度不完全一致。
 */
import { useSlots } from 'vue'

defineProps<{ title: string }>()
const slots = useSlots()
</script>

<template>
  <div class="flex flex-wrap items-center justify-between gap-3">
    <div class="flex min-w-0 flex-wrap items-baseline gap-x-3 gap-y-1">
      <h2 class="pb-page-title">{{ title }}</h2>
      <span v-if="slots.meta" class="flex flex-wrap items-baseline gap-x-3 gap-y-1">
        <slot name="meta" />
      </span>
    </div>
    <div v-if="slots.actions" class="flex shrink-0 flex-wrap items-center gap-2">
      <slot name="actions" />
    </div>
  </div>
</template>
