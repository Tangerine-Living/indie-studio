<script setup lang="ts">
/**
 * 应用内取色器。桌面外壳的 WebView2 会打开系统取色
 * 对话框用于 `<input type="color">`，但该对话框常常不会把所选颜色回传，
 * 所以这里的所有取色控件都由应用自己绘制
 * 即 HSV 色块、色相滑轨、十六进制输入框，以及可选的吸管
 * 工具，用于从画布取色。
 */
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { Pipette } from 'lucide-vue-next'

const props = defineProps<{
  modelValue: string
  title?: string
  /** 显示吸管按钮；从画布取色由父组件负责。 */
  pickable?: boolean
  /** 分区标题用的小色块；默认尺寸用于面板。 */
  compact?: boolean
}>()

const emit = defineEmits<{
  'update:modelValue': [value: string]
  pick: []
}>()

const open = ref(false)
const root = ref<HTMLElement | null>(null)
const square = ref<HTMLElement | null>(null)

interface Hsv {
  h: number
  s: number
  v: number
}

function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value))
}

/** #rgb / #rrggbb 转 HSV；无法解析时回退为白色。 */
function hexToHsv(hex: string): Hsv {
  let value = hex.trim().replace('#', '')
  if (value.length === 3) value = value[0] + value[0] + value[1] + value[1] + value[2] + value[2]
  const n = Number.parseInt(value.slice(0, 6), 16)
  if (value.length !== 6 || Number.isNaN(n)) return { h: 0, s: 0, v: 1 }
  const r = ((n >> 16) & 255) / 255
  const g = ((n >> 8) & 255) / 255
  const b = (n & 255) / 255
  const max = Math.max(r, g, b)
  const min = Math.min(r, g, b)
  const delta = max - min
  let h = 0
  if (delta > 0) {
    if (max === r) h = ((g - b) / delta) % 6
    else if (max === g) h = (b - r) / delta + 2
    else h = (r - g) / delta + 4
    h *= 60
    if (h < 0) h += 360
  }
  return { h, s: max === 0 ? 0 : delta / max, v: max }
}

function hsvToHex({ h, s, v }: Hsv): string {
  const c = v * s
  const x = c * (1 - Math.abs(((h / 60) % 2) - 1))
  const m = v - c
  const [r, g, b] =
    h < 60
      ? [c, x, 0]
      : h < 120
        ? [x, c, 0]
        : h < 180
          ? [0, c, x]
          : h < 240
            ? [0, x, c]
            : h < 300
              ? [x, 0, c]
              : [c, 0, x]
  const part = (value: number) =>
    Math.round((value + m) * 255)
      .toString(16)
      .padStart(2, '0')
  return `#${part(r)}${part(g)}${part(b)}`
}

const hsv = ref<Hsv>(hexToHsv(props.modelValue))
// 颜色为无彩色时保留色相，拖动明度不会重置它。
watch(
  () => props.modelValue,
  (value) => {
    const next = hexToHsv(value)
    if (next.s > 0.001) hsv.value = next
    else hsv.value = { ...next, h: hsv.value.h }
  },
)

const hex = computed(() => hsvToHex(hsv.value))
const hueColor = computed(() => hsvToHex({ h: hsv.value.h, s: 1, v: 1 }))

function commit() {
  const value = hex.value
  if (value.toLowerCase() !== props.modelValue.toLowerCase()) emit('update:modelValue', value)
}

function onSquarePointer(event: PointerEvent) {
  const box = square.value
  if (!box) return
  const rect = box.getBoundingClientRect()
  const s = clamp((event.clientX - rect.left) / rect.width, 0, 1)
  const v = 1 - clamp((event.clientY - rect.top) / rect.height, 0, 1)
  hsv.value = { ...hsv.value, s, v }
  commit()
}

function startSquareDrag(event: PointerEvent) {
  onSquarePointer(event)
  const move = (next: PointerEvent) => onSquarePointer(next)
  const stop = () => {
    window.removeEventListener('pointermove', move)
    window.removeEventListener('pointerup', stop)
  }
  window.addEventListener('pointermove', move)
  window.addEventListener('pointerup', stop)
}

function setHue(event: Event) {
  hsv.value = { ...hsv.value, h: Number((event.target as HTMLInputElement).value) }
  commit()
}

function setHexInput(event: Event) {
  const raw = (event.target as HTMLInputElement).value.trim()
  const parsed = hexToHsv(raw)
  hsv.value = parsed
  commit()
}

function toggle() {
  open.value = !open.value
}

/** 取色发生在画布上，所以面板要先让开。 */
function startPick() {
  open.value = false
  emit('pick')
}

function onDocumentPointer(event: PointerEvent) {
  if (!open.value) return
  if (root.value && !root.value.contains(event.target as Node)) open.value = false
}

function onKey(event: KeyboardEvent) {
  if (event.key === 'Escape') open.value = false
}

watch(open, (value) => {
  if (value) {
    document.addEventListener('pointerdown', onDocumentPointer, true)
    window.addEventListener('keydown', onKey)
  } else {
    document.removeEventListener('pointerdown', onDocumentPointer, true)
    window.removeEventListener('keydown', onKey)
  }
})

onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', onDocumentPointer, true)
  window.removeEventListener('keydown', onKey)
})
</script>

<template>
  <div ref="root" class="relative inline-flex items-center gap-1">
    <button
      type="button"
      class="shrink-0 rounded border border-line"
      :class="compact ? 'size-5' : 'h-8 w-10'"
      :style="{ background: modelValue }"
      :title="title ?? modelValue"
      @click="toggle()"
    />
    <span class="font-mono" :class="compact ? 'text-[10px]' : 'text-[11px]'">{{ modelValue }}</span>

    <div
      v-if="open"
      class="absolute left-0 z-50 w-[196px] rounded-lg border border-line bg-panel p-2 shadow-xl"
      :class="compact ? 'top-7' : 'top-9'"
    >
      <div
        ref="square"
        class="relative h-28 w-full cursor-crosshair rounded"
        :style="{
          background: `linear-gradient(to top, #000, transparent), linear-gradient(to right, #fff, ${hueColor})`,
        }"
        @pointerdown.prevent="startSquareDrag($event)"
      >
        <span
          class="pointer-events-none absolute size-3 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-white shadow"
          :style="{ left: `${hsv.s * 100}%`, top: `${(1 - hsv.v) * 100}%` }"
        />
      </div>

      <input
        type="range"
        min="0"
        max="360"
        :value="Math.round(hsv.h)"
        class="mt-2 h-2 w-full cursor-pointer appearance-none rounded"
        style="background: linear-gradient(to right, #f00, #ff0, #0f0, #0ff, #00f, #f0f, #f00)"
        title="色相"
        @input="setHue"
      />

      <div class="mt-2 flex items-center gap-1.5">
        <input
          :value="hex"
          class="pb-input h-7 min-w-0 flex-1 font-mono text-[11px]"
          maxlength="7"
          spellcheck="false"
          @change="setHexInput"
          @keydown.enter.prevent="setHexInput($event)"
        />
        <span
          class="size-6 shrink-0 rounded border border-black/40"
          :style="{ background: hex }"
        />
        <button
          v-if="pickable"
          type="button"
          class="pb-icon-btn size-6 shrink-0"
          title="从画布上取色"
          @click="startPick()"
        >
          <Pipette :size="12" />
        </button>
      </div>
    </div>
  </div>
</template>
