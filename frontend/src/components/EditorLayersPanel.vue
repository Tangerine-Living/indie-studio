<script setup lang="ts">
/** 图层栈：可见性、重命名、不透明度、排序与行内操作。 */
import { Eye, EyeOff, Layers, Merge, Plus, Copy, Trash2 } from 'lucide-vue-next'
import type { Layer } from '../editor/document'

defineProps<{
  layerList: Layer[]
  activeLayerId: string
  layerCount: number
  renamingLayerId: string | null
  draggingLayerId: string | null
  dropLayerId: string | null
  layerDragEnabled: boolean
  /** 当前图层下方是否有可供合并的图层。 */
  canMergeDown: boolean
}>()

const emit = defineEmits<{
  add: []
  select: [id: string]
  toggleVisible: [id: string]
  renameStart: [id: string]
  renameCommit: [id: string, event: Event]
  renameCancel: []
  duplicate: [id: string]
  mergeDown: [id: string]
  remove: [id: string]
  setOpacity: [id: string, event: Event]
  mousedown: [event: MouseEvent]
  dragStart: [id: string, event: DragEvent]
  dragOver: [id: string, event: DragEvent]
  drop: [id: string]
  dragEnd: []
}>()
</script>

<template>
  <div class="flex max-h-[46%] min-h-[132px] shrink-0 flex-col border-t border-line bg-panel/60 p-3">
    <div class="flex items-center justify-between">
      <div class="pb-label flex items-center gap-1">
        <Layers :size="12" />
        图层
      </div>
      <div class="flex items-center gap-0.5">
        <button type="button" class="pb-icon-btn" title="新建图层" @click="emit('add')">
          <Plus :size="13" />
        </button>
      </div>
    </div>
    <TransitionGroup
      tag="ul"
      name="layer"
      class="mt-1.5 min-h-0 flex-1 space-y-1 overflow-y-auto"
    >
      <li
        v-for="layer in layerList"
        :key="layer.id"
        class="layer-row"
        :draggable="layerDragEnabled"
        @mousedown="emit('mousedown', $event)"
        :class="draggingLayerId === layer.id ? 'opacity-45' : ''"
        @dragstart="emit('dragStart', layer.id, $event)"
        @dragover="emit('dragOver', layer.id, $event)"
        @drop.prevent="emit('drop', layer.id)"
        @dragend="emit('dragEnd')"
      >
        <div
          class="cursor-pointer rounded-md border px-2 py-1.5"
          :class="[
            layer.id === activeLayerId
              ? 'border-accent/50 bg-accent/10'
              : 'border-line bg-panel-2/40 hover:border-line',
            dropLayerId === layer.id ? 'ring-1 ring-accent' : '',
          ]"
          @click="emit('select', layer.id)"
        >
          <div class="flex items-center gap-1.5">
            <button
              type="button"
              class="shrink-0 text-muted hover:text-ink"
              :title="layer.visible ? '隐藏图层' : '显示图层'"
              @click.stop="emit('toggleVisible', layer.id)"
            >
              <Eye v-if="layer.visible" :size="12" />
              <EyeOff v-else :size="12" />
            </button>
            <input
              v-if="renamingLayerId === layer.id"
              class="min-w-0 flex-1 rounded border border-accent/60 bg-canvas px-1 text-[11px] text-ink"
              :value="layer.name"
              maxlength="40"
              autofocus
              @click.stop
              @blur="emit('renameCommit', layer.id, $event)"
              @keydown.enter.prevent="emit('renameCommit', layer.id, $event)"
              @keydown.esc.prevent="emit('renameCancel')"
            />
            <span
              v-else
              class="min-w-0 flex-1 truncate text-[11px] text-ink"
              title="双击重命名"
              @dblclick.stop="emit('renameStart', layer.id)"
            >
              {{ layer.name }}
            </span>
            <div
              v-if="layer.id === activeLayerId"
              class="ml-auto flex shrink-0 items-center gap-0.5"
            >
              <button
                type="button"
                class="pb-icon-btn size-5"
                title="复制图层"
                @click.stop="emit('duplicate', layer.id)"
              >
                <Copy :size="11" />
              </button>
              <button
                type="button"
                class="pb-icon-btn size-5 disabled:opacity-35"
                :disabled="!canMergeDown"
                title="向下合并（保留不透明度）"
                @click.stop="emit('mergeDown', layer.id)"
              >
                <Merge :size="11" />
              </button>
              <button
                type="button"
                class="pb-icon-btn size-5 text-danger disabled:opacity-35"
                :disabled="layerCount <= 1"
                title="删除图层"
                @click.stop="emit('remove', layer.id)"
              >
                <Trash2 :size="11" />
              </button>
            </div>
          </div>
          <div class="mt-1 flex items-center gap-1.5">
            <input
              type="range"
              min="0"
              max="100"
              :value="Math.round(layer.opacity * 100)"
              class="h-1 min-w-0 flex-1 cursor-pointer accent-[#6ec6e8]"
              title="图层不透明度"
              @click.stop
              @input="emit('setOpacity', layer.id, $event)"
            />
            <span class="w-8 shrink-0 text-right font-mono text-[9px] text-faint">
              {{ Math.round(layer.opacity * 100) }}%
            </span>
          </div>
        </div>
      </li>
    </TransitionGroup>
  </div>
</template>

<style>
/* 拖动或 Alt+↑/↓ 之后，行会滑到新位置（Vue FLIP）。 */
.layer-move {
  transition: transform 0.18s ease;
}
</style>
