<script setup lang="ts">
/** 画笔尺寸、填充形状、像素完美手绘与镜像绘制。 */
import { MIRROR_MODES } from '../editor/tools'
import type { MirrorMode } from '../editor/tools'

defineProps<{
  brushSize: number
  shapeFilled: boolean
  shapeTool: boolean
  pixelPerfect: boolean
  perfectTool: boolean
  symmetry: MirrorMode
}>()

const emit = defineEmits<{
  'update:brushSize': [size: number]
  'update:shapeFilled': [value: boolean]
  'update:pixelPerfect': [value: boolean]
  setSymmetry: [mode: MirrorMode]
}>()
</script>

<template>
  <section>
    <div class="pb-label">笔刷与形状</div>
    <div class="mt-1.5 flex items-center gap-1">
      <button
        v-for="size in [1, 2, 3, 4]"
        :key="size"
        type="button"
        class="flex h-7 flex-1 items-center justify-center rounded border text-[11px]"
        :class="
          brushSize === size
            ? 'border-accent/50 bg-accent/10 text-accent'
            : 'border-line bg-panel-2/40 text-muted hover:text-ink'
        "
        @click="emit('update:brushSize', size)"
      >
        {{ size }}px
      </button>
    </div>
    <div class="mt-2 grid grid-cols-2 gap-1">
      <button
        type="button"
        class="flex h-7 items-center justify-between gap-1 rounded border px-1.5 text-[11px] disabled:opacity-45"
        :class="
          shapeFilled && shapeTool
            ? 'border-accent/50 bg-accent/10 text-accent'
            : 'border-line bg-panel-2/40 text-muted hover:text-ink'
        "
        :disabled="!shapeTool"
        :title="shapeTool ? '矩形与椭圆画成实心还是空心' : '只在矩形 / 椭圆工具下生效'"
        @click="emit('update:shapeFilled', !shapeFilled)"
      >
        <span class="truncate">填充形状</span>
        <span class="shrink-0 font-mono text-[10px]">{{ shapeFilled ? '开' : '关' }}</span>
      </button>
      <button
        type="button"
        class="flex h-7 items-center justify-between gap-1 rounded border px-1.5 text-[11px] disabled:opacity-45"
        :class="
          pixelPerfect && perfectTool
            ? 'border-accent/50 bg-accent/10 text-accent'
            : 'border-line bg-panel-2/40 text-muted hover:text-ink'
        "
        :disabled="!perfectTool"
        :title="
          perfectTool ? '手绘时去掉斜线折角处多余的像素，线条更干净' : '只在 1px 画笔手绘时生效'
        "
        @click="emit('update:pixelPerfect', !pixelPerfect)"
      >
        <span class="truncate">像素完美手绘</span>
        <span class="shrink-0 font-mono text-[10px]">{{ pixelPerfect ? '开' : '关' }}</span>
      </button>
    </div>
    <div class="mt-2">
      <div class="mb-1 text-[10px] text-faint">对称绘制</div>
      <div class="pb-segmented w-full">
        <button
          v-for="mode in MIRROR_MODES"
          :key="mode.id"
          type="button"
          class="pb-segmented-item h-6 flex-1 text-center text-[10px]"
          :class="symmetry === mode.id ? 'pb-segmented-item-active !text-accent' : ''"
          :aria-pressed="symmetry === mode.id"
          :title="`对称：${mode.label}`"
          @click="emit('setSymmetry', mode.id)"
        >
          {{ mode.label }}
        </button>
      </div>
    </div>
  </section>
</template>
