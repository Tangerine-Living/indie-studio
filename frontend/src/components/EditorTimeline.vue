<script setup lang="ts">
/** 编辑器底部的播放、时序与帧缩略图。 */
import { Blend, Eye, EyeOff, Pause, Play, Plus, Trash2 } from 'lucide-vue-next'
import type { ComponentPublicInstance } from 'vue'
import { uniformFrameDuration } from '../editor/document'
import type { EditorDoc, Layer } from '../editor/document'

defineProps<{
  doc: EditorDoc | null
  frameCount: number
  activeFrame: number
  frameList: number[]
  /** 时间轴高度；由编辑器顶部的拖动手柄调整。 */
  height: number
  onion: boolean
  playing: boolean
  /** 顶层在前的图层列表，构成矩阵的行。 */
  layerList: Layer[]
  activeLayerId: string
  /** 父组件提供的“图层+帧”缩略图 ref 回调。 */
  layerThumbRef: (
    layerId: string,
    frame: number,
  ) => (el: Element | ComponentPublicInstance | null) => void
}>()

const emit = defineEmits<{
  togglePlayback: []
  setFps: [event: Event]
  setFrameDuration: [event: Event]
  toggleOnion: []
  duplicateFrame: []
  deleteFrame: []
  selectFrame: [index: number]
  selectCell: [layerId: string, frame: number]
  toggleLayerVisible: [layerId: string]
}>()
</script>

<template>
  <section
    class="flex shrink-0 flex-col border-t border-line bg-panel/60"
    :style="{ height: `${height}px` }"
  >
    <div class="flex h-9 shrink-0 items-center gap-2 border-b border-line/70 px-3">
      <button
        type="button"
        class="pb-icon-btn"
        :class="playing ? 'bg-accent/10 text-accent' : ''"
        :disabled="frameCount < 2"
        :title="playing ? '暂停 (Enter)' : '播放 (Enter)'"
        @click="emit('togglePlayback')"
      >
        <Pause v-if="playing" :size="14" />
        <Play v-else :size="14" />
      </button>
      <template v-if="frameCount > 1">
        <label
          class="flex items-center gap-1 text-[10px] text-faint"
          title="基准帧率；修改会重置为均匀逐帧时长"
        >
          <span class="font-mono">FPS</span>
          <input
            type="number"
            min="1"
            max="60"
            :value="doc?.fps ?? 8"
            class="h-6 w-12 rounded border border-line bg-panel-2/60 px-1 font-mono text-[11px] text-ink"
            @change="emit('setFps', $event)"
          />
        </label>
        <label
          class="flex items-center gap-1 text-[10px] text-faint"
          title="当前帧停留时长（毫秒）；播放按每帧各自的时长推进"
        >
          <span class="font-mono">帧 ms</span>
          <input
            type="number"
            min="10"
            max="10000"
            step="10"
            :value="doc?.frameDurations?.[activeFrame] ?? uniformFrameDuration(doc?.fps ?? 8)"
            class="h-6 w-14 rounded border border-line bg-panel-2/60 px-1 font-mono text-[11px] text-ink"
            @change="emit('setFrameDuration', $event)"
          />
        </label>
      </template>
      <span v-else class="text-[10px] text-faint" title="单帧素材没有帧率；加一帧或切片后出现">
        单帧素材
      </span>
      <button
        type="button"
        class="flex h-6 items-center gap-1 rounded border px-2 text-[10px] disabled:opacity-45"
        :class="
          onion && frameCount > 1
            ? 'border-accent/50 bg-accent/10 text-accent'
            : 'border-line bg-panel-2/40 text-muted hover:text-ink'
        "
        :disabled="frameCount < 2"
        :title="
          frameCount < 2
            ? '洋葱皮用于对照动画帧：先加一帧或把精灵表切开'
            : '洋葱皮：上一帧红色、下一帧青色半透明显示'
        "
        @click="emit('toggleOnion')"
      >
        <Blend :size="12" />
        洋葱皮
      </button>
      <span class="font-mono text-[10px] text-faint">
        第 {{ activeFrame + 1 }} / {{ frameCount }} 帧
      </span>
      <div class="ml-auto flex items-center gap-1">
        <button
          type="button"
          class="pb-icon-btn"
          title="复制当前帧到下一帧"
          @click="emit('duplicateFrame')"
        >
          <Plus :size="13" />
        </button>
        <button
          type="button"
          class="pb-icon-btn"
          :disabled="frameCount <= 1"
          title="删除当前帧"
          @click="emit('deleteFrame')"
        >
          <Trash2 :size="13" />
        </button>
      </div>
    </div>
    <div class="min-h-0 flex-1 overflow-auto">
      <div
        class="grid w-max"
        :style="{ gridTemplateColumns: `128px repeat(${frameCount}, 48px)` }"
      >
        <div
          class="sticky top-0 left-0 z-30 flex h-6 items-center border-r border-b border-line bg-panel px-1.5 text-[9px] text-faint"
        >
          图层 \ 帧
        </div>
        <button
          v-for="index in frameList"
          :key="`head-${index}`"
          type="button"
          class="sticky top-0 z-20 flex h-6 items-center justify-center border-r border-b border-line bg-panel font-mono text-[9px] transition-colors"
          :class="index === activeFrame ? 'text-accent' : 'text-faint hover:text-ink'"
          :title="`第 ${index + 1} 帧 · ${doc?.frameDurations?.[index] ?? ''}ms`"
          @click="emit('selectFrame', index)"
        >
          {{ index + 1 }}
        </button>

        <template v-for="layer in layerList" :key="layer.id">
          <div
            class="sticky left-0 z-10 flex h-10 items-center gap-1 border-r border-b border-line px-1.5"
            :class="layer.id === activeLayerId ? 'bg-accent/10' : 'bg-panel'"
          >
            <button
              type="button"
              class="min-w-0 flex-1 truncate text-left text-[10px]"
              :class="layer.id === activeLayerId ? 'text-accent' : 'text-muted hover:text-ink'"
              :title="`${layer.name} · 选中当前帧上的这个图层`"
              @click="emit('selectCell', layer.id, activeFrame)"
            >
              {{ layer.name }}
            </button>
            <button
              type="button"
              class="pb-icon-btn size-5 shrink-0"
              :title="layer.visible ? '隐藏图层' : '显示图层'"
              @click="emit('toggleLayerVisible', layer.id)"
            >
              <Eye v-if="layer.visible" :size="11" />
              <EyeOff v-else :size="11" />
            </button>
          </div>
          <button
            v-for="index in frameList"
            :key="`${layer.id}:${index}`"
            type="button"
            class="relative flex h-10 items-center justify-center overflow-hidden border-r border-b border-line bg-[#151a23] transition-colors"
            :class="
              layer.id === activeLayerId && index === activeFrame
                ? 'ring-1 ring-accent ring-inset'
                : 'hover:bg-panel-2/40'
            "
            :title="`${layer.name} · 第 ${index + 1} 帧`"
            @click="emit('selectCell', layer.id, index)"
          >
            <canvas
              :ref="layerThumbRef(layer.id, index)"
              class="h-7 w-auto max-w-9 [image-rendering:pixelated]"
            />
          </button>
        </template>
      </div>
    </div>
  </section>
</template>
