<script setup lang="ts">
import { X } from 'lucide-vue-next'
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { isTopModal, modalStack, pushModal, removeModal } from '../lib/modalStack'

// 全局栈跟踪所有打开的对话框：Escape 只关闭最上面的一个，
// 在最后一个关闭前，body 一直保持滚动锁定。
const token = Symbol('modal')

const props = withDefaults(
  defineProps<{
    open: boolean
    title: string
    description?: string
    wide?: boolean
    /** 更宽的工作面板：像素化、局部重绘这类需要双栏预览的对话框。 */
    xwide?: boolean
    /** `raised` 会浮在其他对话框之上，用于面板之上的确认操作。 */
    layer?: 'base' | 'raised'
  }>(),
  { wide: false, xwide: false, layer: 'base' },
)

/**
 * 对话框按打开顺序自动叠高：后打开的蒙版一定盖住前一个面板。
 * 之前所有弹窗共用同一组 z-index，嵌套时背景按钮仍能被点到。
 */
const stackIndex = computed(() => Math.max(0, modalStack.value.indexOf(token)))
const overlayZ = computed(
  () => 40 + stackIndex.value * 20 + (props.layer === 'raised' ? 20 : 0),
)
const overlayStyle = computed(() => ({ zIndex: overlayZ.value }))
const panelStyle = computed(() => ({ zIndex: overlayZ.value + 1 }))
const panelWidth = computed(() =>
  props.xwide
    ? 'w-[min(97vw,1180px)]'
    : props.wide
      ? 'w-[min(96vw,900px)]'
      : 'w-[min(94vw,620px)]',
)

const emit = defineEmits<{ 'update:open': [boolean] }>()

const panel = ref<HTMLElement | null>(null)
/** 打开前的焦点，关闭后还原；嵌套对话框会还原到上一层。 */
let lastFocused: HTMLElement | null = null
let active = false

function focusableElements(): HTMLElement[] {
  const root = panel.value
  if (!root) return []
  return Array.from(
    root.querySelectorAll<HTMLElement>(
      'a[href], area[href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), button:not([disabled]), iframe, object, embed, [tabindex]:not([tabindex="-1"]), [contenteditable]',
    ),
  )
}

function close() {
  emit('update:open', false)
}

function restoreFocus() {
  const target = lastFocused
  lastFocused = null
  if (target && target !== document.body && target.isConnected) target.focus()
}

function onKeydown(event: KeyboardEvent) {
  if (!isTopModal(token)) return
  if (event.key === 'Escape') {
    event.preventDefault()
    close()
    return
  }
  if (event.key !== 'Tab') return
  // 只有最上面一层接管 Tab；下层对话框不会把焦点漏到背后。
  const items = focusableElements()
  if (items.length === 0) {
    event.preventDefault()
    panel.value?.focus()
    return
  }
  const focused = document.activeElement as HTMLElement | null
  const first = items[0]!
  const last = items[items.length - 1]!
  if (event.shiftKey) {
    if (focused === first || focused === panel.value || !panel.value?.contains(focused)) {
      event.preventDefault()
      last.focus()
    }
  } else if (focused === last || !panel.value?.contains(focused)) {
    event.preventDefault()
    first.focus()
  }
}

function detach() {
  const wasActive = active
  active = false
  removeModal(token)
  document.removeEventListener('keydown', onKeydown)
  if (wasActive) restoreFocus()
}

watch(
  () => props.open,
  (open) => {
    if (typeof document === 'undefined') return
    if (open) {
      if (!active) {
        lastFocused =
          document.activeElement instanceof HTMLElement ? document.activeElement : null
        active = true
      }
      pushModal(token)
      document.addEventListener('keydown', onKeydown)
      void nextTick(() => {
        if (isTopModal(token)) panel.value?.focus()
      })
    } else {
      detach()
    }
    document.body.style.overflow = modalStack.value.length ? 'hidden' : ''
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  if (typeof document === 'undefined') return
  detach()
  document.body.style.overflow = modalStack.value.length ? 'hidden' : ''
})
</script>

<template>
  <Teleport to="body">
    <template v-if="props.open">
      <div
        class="fixed inset-0 bg-black/65 backdrop-blur-[2px]"
        :style="overlayStyle"
        @click="close"
      />
      <div
        ref="panel"
        role="dialog"
        aria-modal="true"
        tabindex="-1"
        class="fixed top-1/2 left-1/2 flex max-h-[90vh] -translate-x-1/2 -translate-y-1/2 flex-col overflow-hidden rounded-2xl border border-line bg-panel shadow-[0_24px_80px_rgba(0,0,0,0.55)] outline-none"
        :class="panelWidth"
        :style="panelStyle"
      >
        <div class="flex shrink-0 items-start justify-between gap-4 border-b border-line px-5 py-4">
          <div class="min-w-0">
            <h2 class="text-base font-semibold text-ink">{{ props.title }}</h2>
            <p v-if="props.description" class="mt-0.5 text-xs text-muted">{{ props.description }}</p>
          </div>
          <button type="button" class="pb-icon-btn size-8 shrink-0" @click="close">
            <X :size="15" />
          </button>
        </div>
        <div class="min-h-0 flex-1 overflow-y-auto px-5 py-4">
          <slot />
        </div>
        <div
          v-if="$slots.footer"
          class="flex shrink-0 items-center justify-end gap-2 border-t border-line bg-panel-2/60 px-5 py-3"
        >
          <slot name="footer" />
        </div>
      </div>
    </template>
  </Teleport>
</template>
