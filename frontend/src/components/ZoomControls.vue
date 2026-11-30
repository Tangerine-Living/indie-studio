<script setup lang="ts">
/**
 * 统一的视图缩放控件：像素编辑、地图、地图拼接与局部重绘共用。
 * 三处此前各写一份，图标一致但尺寸、边框与百分比写法各不相同
 * （`1×` 与 `100%`），同一个动作看起来像三个不同的东西。
 */
import { ZoomIn, ZoomOut } from 'lucide-vue-next'
import ViewFitIcon from './ViewFitIcon.vue'

withDefaults(
  defineProps<{
    /** 缩放倍率；1 表示 100%。 */
    zoom: number
    /** 已经处于适应窗口状态时禁用「适应窗口」。 */
    fitDisabled?: boolean
    /** 紧凑尺寸用于对话框内的工具行。 */
    compact?: boolean
  }>(),
  { fitDisabled: false, compact: false },
)

const emit = defineEmits<{ zoomOut: []; zoomIn: []; fit: [] }>()

/** 小于 10% 时保留一位小数，避免缩成 `0%` 看不出差别。 */
function percent(zoom: number): string {
  const value = zoom * 100
  return value < 10 ? `${value.toFixed(1)}%` : `${Math.round(value)}%`
}
</script>

<template>
  <div class="pb-segmented" role="group" aria-label="视图缩放">
    <button
      type="button"
      class="pb-icon-btn border-0 bg-transparent"
      :class="compact ? 'size-6' : 'size-7'"
      title="缩小 (-)"
      @click="emit('zoomOut')"
    >
      <ZoomOut :size="compact ? 13 : 14" />
    </button>
    <span
      class="text-center font-mono tabular-nums text-muted"
      :class="compact ? 'w-10 text-[10px]' : 'w-11 text-[10px]'"
    >
      {{ percent(zoom) }}
    </span>
    <button
      type="button"
      class="pb-icon-btn border-0 bg-transparent"
      :class="compact ? 'size-6' : 'size-7'"
      title="放大 (+)"
      @click="emit('zoomIn')"
    >
      <ZoomIn :size="compact ? 13 : 14" />
    </button>
    <button
      type="button"
      class="pb-icon-btn border-0 bg-transparent"
      :class="compact ? 'size-6' : 'size-7'"
      :disabled="fitDisabled"
      title="适应窗口 (F)"
      @click="emit('fit')"
    >
      <ViewFitIcon :size="compact ? 13 : 14" />
    </button>
  </div>
</template>
