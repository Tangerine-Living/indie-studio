<script setup lang="ts">
/**
 * 列表页共用的搜索框：同样的高度、图标位置与清除按钮。
 * 此前素材库、设定、数值表、任务各写一份，高度有 32px 和 36px 两种。
 */
import { Search, X } from 'lucide-vue-next'

withDefaults(
  defineProps<{
    /** 读屏用的字段名，也作为占位文案的补充。 */
    label: string
    placeholder?: string
  }>(),
  { placeholder: '搜索' },
)

const model = defineModel<string>({ default: '' })
</script>

<template>
  <div class="relative">
    <Search
      :size="13"
      class="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-faint"
    />
    <input
      v-model="model"
      type="search"
      class="pb-input h-9 w-full py-1 pr-7 pl-8 text-xs"
      :placeholder="placeholder"
      :aria-label="label"
    />
    <button
      v-if="model"
      type="button"
      class="absolute top-1/2 right-1.5 grid size-5 -translate-y-1/2 place-items-center rounded text-faint transition-colors hover:text-ink"
      :aria-label="`清除${label}`"
      @click="model = ''"
    >
      <X :size="11" />
    </button>
  </div>
</template>
