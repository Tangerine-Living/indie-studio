<script setup lang="ts">
/** 编辑器单键快捷键重绑：点键位后按新键，冲突时给出提示。 */
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RotateCcw } from 'lucide-vue-next'
import AppModal from './AppModal.vue'
import {
  DEFAULT_SHORTCUTS,
  SHORTCUT_ACTIONS,
  SHORTCUT_GROUPS,
  actionLabel,
  formatShortcutKey,
  normalizeShortcutKey,
  shortcutConflicts,
} from '../editor/shortcuts'
import type { ShortcutMap } from '../editor/shortcuts'

const props = defineProps<{ open: boolean; shortcuts: ShortcutMap }>()
const emit = defineEmits<{
  'update:open': [value: boolean]
  save: [value: ShortcutMap]
}>()

const draft = ref<ShortcutMap>({ ...props.shortcuts })
const recording = ref<string | null>(null)
const notice = ref('')

watch(
  () => props.open,
  (open) => {
    if (open) {
      draft.value = { ...props.shortcuts }
      recording.value = null
      notice.value = ''
    }
  },
)

watch(
  () => props.shortcuts,
  (next) => {
    if (!recording.value) draft.value = { ...next }
  },
  { deep: true },
)

const groups = computed(() =>
  SHORTCUT_GROUPS.map((group) => ({
    group,
    actions: SHORTCUT_ACTIONS.filter((action) => action.group === group),
  })),
)

const conflicts = computed(() => Object.keys(shortcutConflicts(draft.value)).length > 0)

function startRecord(id: string): void {
  recording.value = id
  notice.value = ''
}

function onKeydown(event: KeyboardEvent): void {
  if (!props.open || !recording.value) return
  // 录制期间捕获按键，阻止编辑器自身的快捷键与对话框的 Esc。
  event.preventDefault()
  event.stopPropagation()
  if (event.key === 'Escape') {
    recording.value = null
    notice.value = ''
    return
  }
  if (event.ctrlKey || event.metaKey || event.altKey) {
    notice.value = 'Ctrl / Alt 组合键是系统固定操作，不能在这里重绑'
    return
  }
  const key = normalizeShortcutKey(event.key)
  if (!key || ['shift', 'control', 'alt', 'meta'].includes(key)) return
  if (key === 'space') {
    notice.value = '空格固定用于平移画布，不能重绑'
    return
  }
  const taken = Object.entries(draft.value).find(
    ([id, value]) => id !== recording.value && value === key,
  )
  if (taken) {
    notice.value = `「${formatShortcutKey(key)}」已经用于「${actionLabel(taken[0])}」`
    return
  }
  draft.value = { ...draft.value, [recording.value]: key }
  recording.value = null
  notice.value = ''
}

function reset(): void {
  draft.value = { ...DEFAULT_SHORTCUTS }
  recording.value = null
  notice.value = ''
}

function save(): void {
  emit('save', { ...draft.value })
  emit('update:open', false)
}

onMounted(() => window.addEventListener('keydown', onKeydown, true))
onBeforeUnmount(() => window.removeEventListener('keydown', onKeydown, true))
</script>

<template>
  <AppModal
    :open="open"
    title="编辑器快捷键"
    description="点击右侧键位后按下新键；Ctrl 组合键、空格平移与 Esc 保持固定。"
    @update:open="emit('update:open', $event)"
  >
    <div class="grid gap-4 sm:grid-cols-2">
        <section v-for="group in groups" :key="group.group">
          <div class="pb-label mb-1.5">{{ group.group }}</div>
          <ul class="space-y-1">
            <li
              v-for="action in group.actions"
              :key="action.id"
              class="flex items-center justify-between gap-2 rounded border border-line bg-panel-2/40 px-2 py-1"
            >
              <span class="min-w-0 truncate text-[11px] text-muted">{{ action.label }}</span>
              <button
                type="button"
                class="min-w-14 shrink-0 rounded border px-2 py-0.5 font-mono text-[10px] transition-colors"
                :class="
                  recording === action.id
                    ? 'border-accent/60 bg-accent/15 text-accent'
                    : 'border-line bg-panel text-ink hover:border-accent/40'
                "
                :title="`点击后按下新的单键；当前：${formatShortcutKey(draft[action.id] ?? '')}`"
                @click="startRecord(action.id)"
              >
                {{ recording === action.id ? '按下新键…' : formatShortcutKey(draft[action.id] ?? '') }}
              </button>
            </li>
          </ul>
        </section>
    </div>

    <template #footer>
      <div class="flex w-full flex-wrap items-center gap-2">
      <p v-if="notice" class="text-[11px] text-amber">{{ notice }}</p>
      <p v-else-if="conflicts" class="text-[11px] text-amber">有按键重复绑定，请调整后再保存。</p>
      <p v-else class="text-[11px] text-faint">工具名下的小写字母就是默认键。</p>
        <div class="ml-auto flex items-center gap-2">
        <button type="button" class="pb-btn h-7 px-2 text-[11px]" @click="reset">
          <RotateCcw :size="12" />
          恢复默认
        </button>
          <button type="button" class="pb-btn h-7 px-2.5 text-[11px]" @click="emit('update:open', false)">
            取消
          </button>
          <button type="button" class="pb-btn pb-btn-primary h-7 px-2.5 text-[11px]" @click="save">
            保存
          </button>
        </div>
      </div>
    </template>
  </AppModal>
</template>