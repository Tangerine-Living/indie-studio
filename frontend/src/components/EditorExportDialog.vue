<script setup lang="ts">
/** 图集保存对话框：列数、生成图像的尺寸以及标签。 */
import { computed, ref, watch } from 'vue'
import AppModal from './AppModal.vue'
import { sheetSize as sheetLayout } from '../editor/sheet'
import type { EditorDoc } from '../editor/document'

const props = defineProps<{
  open: boolean
  doc: EditorDoc | null
  saving: boolean
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  save: [columns: number]
  setTags: [event: Event]
}>()

const columns = ref(1)

/** 对话框打开时，建议一个接近正方形的布局。 */
function suggestion() {
  const count = frameCount.value
  if (count <= 8) return count
  return Math.ceil(Math.sqrt(count))
}

watch(
  () => props.open,
  (open) => {
    if (open) columns.value = suggestion()
  },
)

const frameCount = computed(() => props.doc?.frameCount ?? 0)
const totalDuration = computed(() => (props.doc?.frameDurations ?? []).reduce((sum, ms) => sum + ms, 0))

const sheetSize = computed(() => {
  const doc = props.doc
  if (!doc) return null
  return sheetLayout(doc.width, doc.height, doc.frameCount, columns.value)
})
</script>

<template>
  <AppModal
    :open="open"
    title="保存精灵表版本"
    description="把全部帧打包成一张 PNG，并附逐帧图与 Aseprite / TexturePacker JSON。"
    @update:open="emit('update:open', $event)"
  >
    <div class="grid grid-cols-2 gap-3">
      <label class="flex flex-col gap-1">
        <span class="pb-label">列数</span>
        <input v-model.number="columns" type="number" min="1" class="pb-input font-mono" />
      </label>
      <div class="rounded border border-line bg-panel-2/40 px-2 py-1.5 font-mono text-[11px] text-muted">
        <div>帧 {{ frameCount }} · {{ doc?.fps ?? 8 }} FPS · {{ totalDuration }} ms</div>
        <div v-if="sheetSize">图片 {{ sheetSize.width }} × {{ sheetSize.height }} px</div>
      </div>
    </div>
    <label class="mt-3 flex flex-col gap-1">
      <span class="pb-label">动画标签（逗号分隔）</span>
      <input
        :value="(doc?.tags ?? []).join(', ')"
        class="pb-input"
        placeholder="idle, walk"
        @change="emit('setTags', $event)"
      />
      <span class="mt-1 text-[11px] text-faint">
        写入 frameTags 与 animations，留空为 default
      </span>
    </label>
    <p class="mt-3 text-xs text-faint">时长取自时间轴；多帧画布保存的就是这张精灵表。</p>

    <template #footer>
      <button
        type="button"
        class="pb-btn h-8 px-3 py-1 text-xs"
        @click="emit('update:open', false)"
      >
        取消
      </button>
      <button
        type="button"
        class="pb-btn pb-btn-primary h-8 px-3 py-1 text-xs"
        :disabled="saving || frameCount < 1"
        @click="emit('save', Math.max(1, Math.trunc(columns)))"
      >
        {{ saving ? '保存中…' : '保存精灵表' }}
      </button>
    </template>
  </AppModal>
</template>
