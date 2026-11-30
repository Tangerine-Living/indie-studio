<script setup lang="ts">
/** 顶栏：编辑器所在位置、保存状态、撤销/重做与缩放。 */
import { ArrowLeft, Keyboard, Redo2, Save, Scissors, Sparkles, Undo2 } from 'lucide-vue-next'
import ZoomControls from './ZoomControls.vue'

defineProps<{
  name: string
  width: number
  height: number
  layerCount: number
  frameCount: number
  dirty: boolean
  saving: boolean
  savedVersion: string | null
  canUndo: boolean
  canRedo: boolean
  zoom: number
  brushSize: number
  pixelPerfect: boolean
  /** 像素完美只对 1px 画笔手绘生效。 */
  perfectTool: boolean
}>()

const emit = defineEmits<{
  back: []
  undo: []
  redo: []
  zoomOut: []
  zoomIn: []
  fit: []
  slice: []
  save: []
  'update:brushSize': [size: number]
  'update:pixelPerfect': [value: boolean]
  shortcuts: []
}>()

/** 顶栏的笔刷滑杆与键盘的 [ ] 保持同样的 1–8 范围。 */
function onBrushSize(event: Event): void {
  const size = Math.min(8, Math.max(1, Math.trunc(Number((event.target as HTMLInputElement).value)) || 1))
  emit('update:brushSize', size)
}
</script>

<template>
  <header class="pb-editor-bar">
    <button type="button" class="pb-btn h-8 shrink-0 px-2 py-1 text-xs" title="返回素材库" @click="emit('back')">
      <ArrowLeft :size="14" />
      返回
    </button>
    <div class="min-w-0">
      <div class="truncate text-xs font-medium text-ink">{{ name }}</div>
      <div class="font-mono text-[10px] text-faint">
        {{ width }} × {{ height }} px · {{ layerCount }} 图层 · {{ frameCount }} 帧
      </div>
    </div>
    <span
      class="pb-chip ml-2 shrink-0 whitespace-nowrap"
      :class="dirty ? 'border-amber/40 text-amber' : 'text-faint'"
      :title="savedVersion ? `当前版本 v${savedVersion}` : '尚未保存过版本'"
    >
      {{ saving ? '保存中' : dirty ? '未保存' : savedVersion ? `v${savedVersion}` : '未保存' }}
    </span>

    <div class="ml-auto flex shrink-0 items-center gap-1.5">
      <div class="mr-1 hidden items-center gap-1.5 rounded-md border border-line bg-panel-2/60 px-2 py-1 lg:flex">
        <span class="text-[10px] text-faint">笔刷</span>
        <input
          type="range"
          min="1"
          max="8"
          step="1"
          class="w-16 accent-[var(--color-accent)]"
          :value="brushSize"
          title="笔刷大小（[ / ]）"
          @input="onBrushSize"
        />
        <span class="w-6 text-center font-mono text-[10px] text-ink">{{ brushSize }}px</span>
        <button
          type="button"
          class="pb-icon-btn size-6 disabled:opacity-35"
          :class="pixelPerfect && perfectTool ? 'pb-tool-active' : ''"
          :disabled="!perfectTool"
          :title="
            perfectTool
              ? '像素完美手绘：去掉斜线折角处多余的像素'
              : '像素完美只在 1px 画笔手绘时生效'
          "
          @click="emit('update:pixelPerfect', !pixelPerfect)"
        >
          <Sparkles :size="13" />
        </button>
      </div>
      <button
        type="button"
        class="pb-btn h-8 shrink-0 px-2 py-1 text-xs"
        :disabled="!canUndo"
        title="撤销 (Ctrl+Z)"
        @click="emit('undo')"
      >
        <Undo2 :size="14" />
      </button>
      <button
        type="button"
        class="pb-btn h-8 shrink-0 px-2 py-1 text-xs"
        :disabled="!canRedo"
        title="重做 (Ctrl+Shift+Z)"
        @click="emit('redo')"
      >
        <Redo2 :size="14" />
      </button>
      <ZoomControls
        :zoom="zoom"
        @zoom-out="emit('zoomOut')"
        @zoom-in="emit('zoomIn')"
        @fit="emit('fit')"
      />
      <button
        type="button"
        class="pb-icon-btn h-8 shrink-0"
        title="编辑器快捷键（可重绑）"
        @click="emit('shortcuts')"
      >
        <Keyboard :size="14" />
      </button>
      <button
        type="button"
        class="pb-btn h-8 shrink-0 whitespace-nowrap px-2 py-1 text-xs"
        title="按检测到的网格切成精灵表或瓦片图集"
        @click="emit('slice')"
      >
        <Scissors :size="14" />
        切片
      </button>
      <button
        type="button"
        class="pb-btn h-8 shrink-0 whitespace-nowrap py-1 text-xs"
        :disabled="saving || !dirty"
        :title="
          frameCount > 1 ? '把全部帧打包成精灵表保存为版本 (Ctrl+S)' : '把当前帧保存为新的不可变版本 (Ctrl+S)'
        "
        @click="emit('save')"
      >
        <Save :size="14" />
        {{ saving ? '保存中' : frameCount > 1 ? '保存动画' : '保存版本' }}
      </button>
    </div>
  </header>
</template>
