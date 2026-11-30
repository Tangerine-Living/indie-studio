<script setup lang="ts">
/**
 * 扩边预览上的蒙版局部重绘：在图片上涂出要重画的区域，
 * 输出黑底白蒙版给生成服务。原地图区域锁定，不会被涂到。
 */
import { Eraser, Paintbrush, Trash2, Undo2 } from 'lucide-vue-next'
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'

const props = defineProps<{
  imageUrl: string
  width: number
  height: number
  /** 原地图像素范围；这块区域只作参考，不允许重绘。 */
  locked?: { x: number; y: number; w: number; h: number } | null
}>()

const emit = defineEmits<{
  mask: [value: string | null]
  coverage: [value: number]
}>()

const display = ref<HTMLCanvasElement | null>(null)
const mode = ref<'paint' | 'erase'>('paint')
const brush = ref(20)
const coverage = ref(0)
const ready = ref(false)

let image: HTMLImageElement | null = null
let imageLoadToken = 0
let maskCanvas: HTMLCanvasElement | null = null
let tintCanvas: HTMLCanvasElement | null = null
let painting = false
let last: { x: number; y: number } | null = null
const undoStack: ImageData[] = []
const undoCount = ref(0)
let renderHandle = 0

function schedulePaint(): void {
  if (renderHandle) return
  renderHandle = requestAnimationFrame(() => {
    renderHandle = 0
    paint()
  })
}

function paint(): void {
  const el = display.value
  if (!el || !maskCanvas || !tintCanvas) return
  const ctx = el.getContext('2d')
  const tctx = tintCanvas.getContext('2d')
  if (!ctx || !tctx) return
  ctx.imageSmoothingEnabled = false
  ctx.clearRect(0, 0, el.width, el.height)
  if (image) ctx.drawImage(image, 0, 0, el.width, el.height)
  tctx.clearRect(0, 0, tintCanvas.width, tintCanvas.height)
  tctx.drawImage(maskCanvas, 0, 0)
  tctx.globalCompositeOperation = 'source-in'
  tctx.fillStyle = 'rgba(255, 93, 93, 0.9)'
  tctx.fillRect(0, 0, tintCanvas.width, tintCanvas.height)
  tctx.globalCompositeOperation = 'source-over'
  ctx.save()
  ctx.globalAlpha = 0.5
  ctx.drawImage(tintCanvas, 0, 0)
  ctx.restore()

  const locked = props.locked
  if (locked) {
    ctx.save()
    ctx.fillStyle = 'rgba(8, 12, 18, 0.35)'
    ctx.fillRect(locked.x, locked.y, locked.w, locked.h)
    ctx.strokeStyle = 'rgba(110, 198, 232, 0.9)'
    ctx.lineWidth = 2
    ctx.setLineDash([6, 4])
    ctx.strokeRect(locked.x + 1, locked.y + 1, locked.w - 2, locked.h - 2)
    ctx.restore()
  }
}

function setup(): void {
  const el = display.value
  if (!el || !props.width || !props.height) return
  el.width = props.width
  el.height = props.height
  maskCanvas = document.createElement('canvas')
  maskCanvas.width = props.width
  maskCanvas.height = props.height
  tintCanvas = document.createElement('canvas')
  tintCanvas.width = props.width
  tintCanvas.height = props.height
  undoStack.length = 0
  undoCount.value = 0
  coverage.value = 0
  emit('mask', null)
  emit('coverage', 0)
  schedulePaint()
}

function loadImage(): void {
  const token = ++imageLoadToken
  ready.value = false
  painting = false
  image = null
  maskCanvas = null
  tintCanvas = null
  undoStack.length = 0
  undoCount.value = 0
  coverage.value = 0
  emit('mask', null)
  emit('coverage', 0)
  if (!props.imageUrl) return
  const el = new Image()
  el.onload = () => {
    if (token !== imageLoadToken) return
    image = el
    ready.value = true
    setup()
  }
  el.onerror = () => {
    if (token !== imageLoadToken) return
    image = null
    ready.value = false
  }
  el.src = props.imageUrl
}

function pointFrom(event: PointerEvent): { x: number; y: number } | null {
  const el = display.value
  if (!el) return null
  const rect = el.getBoundingClientRect()
  if (rect.width <= 0 || rect.height <= 0) return null
  return {
    x: ((event.clientX - rect.left) / rect.width) * el.width,
    y: ((event.clientY - rect.top) / rect.height) * el.height,
  }
}

function pushUndo(): void {
  const ctx = maskCanvas?.getContext('2d')
  if (!maskCanvas || !ctx) return
  undoStack.push(ctx.getImageData(0, 0, maskCanvas.width, maskCanvas.height))
  if (undoStack.length > 20) undoStack.shift()
  undoCount.value = undoStack.length
}

function paintAt(point: { x: number; y: number }, from?: { x: number; y: number } | null): void {
  const ctx = maskCanvas?.getContext('2d')
  if (!maskCanvas || !ctx) return
  ctx.globalCompositeOperation = mode.value === 'erase' ? 'destination-out' : 'source-over'
  ctx.strokeStyle = '#fff'
  ctx.fillStyle = '#fff'
  ctx.lineWidth = brush.value
  ctx.lineCap = 'round'
  ctx.lineJoin = 'round'
  if (from) {
    ctx.beginPath()
    ctx.moveTo(from.x, from.y)
    ctx.lineTo(point.x, point.y)
    ctx.stroke()
  } else {
    ctx.beginPath()
    ctx.arc(point.x, point.y, brush.value / 2, 0, Math.PI * 2)
    ctx.fill()
  }
  // 原地图区域永远不可重绘；最后一步清掉误涂。
  if (props.locked) {
    ctx.globalCompositeOperation = 'destination-out'
    ctx.fillRect(props.locked.x, props.locked.y, props.locked.w, props.locked.h)
  }
  ctx.globalCompositeOperation = 'source-over'
}

function updateMask(): void {
  const ctx = maskCanvas?.getContext('2d')
  if (!maskCanvas || !ctx) return
  const data = ctx.getImageData(0, 0, maskCanvas.width, maskCanvas.height).data
  let painted = 0
  for (let i = 3; i < data.length; i += 16) if (data[i] > 0) painted += 1
  coverage.value = painted / Math.max(1, Math.floor((maskCanvas.width * maskCanvas.height) / 4))
  if (coverage.value <= 0.0001) {
    emit('mask', null)
  } else {
    const output = document.createElement('canvas')
    output.width = maskCanvas.width
    output.height = maskCanvas.height
    const octx = output.getContext('2d')
    if (octx) {
      octx.fillStyle = '#000'
      octx.fillRect(0, 0, output.width, output.height)
      octx.drawImage(maskCanvas, 0, 0)
      emit('mask', output.toDataURL('image/png'))
    }
  }
  emit('coverage', coverage.value)
  schedulePaint()
}

function onPointerDown(event: PointerEvent): void {
  if (event.button !== 0 || !ready.value) return
  const point = pointFrom(event)
  if (!point) return
  ;(event.currentTarget as HTMLCanvasElement).setPointerCapture(event.pointerId)
  painting = true
  pushUndo()
  last = point
  paintAt(point)
  schedulePaint()
}

function onPointerMove(event: PointerEvent): void {
  if (!painting) return
  const point = pointFrom(event)
  if (!point) return
  paintAt(point, last)
  last = point
  schedulePaint()
}

function onPointerUp(event: PointerEvent): void {
  if (!painting) return
  const el = event.currentTarget as HTMLCanvasElement | null
  if (el?.hasPointerCapture(event.pointerId)) el.releasePointerCapture(event.pointerId)
  painting = false
  last = null
  updateMask()
}

function undo(): void {
  const ctx = maskCanvas?.getContext('2d')
  const previous = undoStack.pop()
  undoCount.value = undoStack.length
  if (!ctx || !previous) return
  ctx.putImageData(previous, 0, 0)
  updateMask()
}

function clear(): void {
  const ctx = maskCanvas?.getContext('2d')
  if (!ctx || !maskCanvas) return
  pushUndo()
  ctx.clearRect(0, 0, maskCanvas.width, maskCanvas.height)
  updateMask()
}

watch(() => [props.imageUrl, props.width, props.height] as const, loadImage)
onMounted(loadImage)
onBeforeUnmount(() => {
  ++imageLoadToken
  if (renderHandle) cancelAnimationFrame(renderHandle)
})
</script>

<template>
  <div class="space-y-2">
    <div class="flex flex-wrap items-center gap-2">
      <div class="flex rounded-lg border border-line bg-panel-2 p-0.5">
        <button
          type="button"
          class="flex items-center gap-1 rounded-md px-2 py-1 text-[11px]"
          :class="mode === 'paint' ? 'bg-panel-3 text-ink' : 'text-muted hover:text-ink'"
          @click="mode = 'paint'"
        >
          <Paintbrush :size="12" /> 涂抹
        </button>
        <button
          type="button"
          class="flex items-center gap-1 rounded-md px-2 py-1 text-[11px]"
          :class="mode === 'erase' ? 'bg-panel-3 text-ink' : 'text-muted hover:text-ink'"
          @click="mode = 'erase'"
        >
          <Eraser :size="12" /> 擦除
        </button>
      </div>
      <label class="flex items-center gap-1 text-[10px] text-faint">
        笔刷
        <input v-model.number="brush" type="range" min="4" max="80" step="1" class="w-24 accent-[#f2b84b]" />
        <span class="w-6 font-mono">{{ brush }}</span>
      </label>
      <button type="button" class="pb-btn h-7 px-2 text-[11px]" :disabled="undoCount === 0" @click="undo()">
        <Undo2 :size="12" /> 撤销
      </button>
      <button type="button" class="pb-btn h-7 px-2 text-[11px]" @click="clear()">
        <Trash2 :size="12" /> 清空
      </button>
      <span class="font-mono text-[10px]" :class="coverage > 0 ? 'text-ink' : 'text-faint'">
        已涂 {{ (coverage * 100).toFixed(1) }}%
      </span>
    </div>

    <div class="transparency flex max-h-[52vh] justify-center overflow-hidden rounded-lg border border-line p-2">
      <canvas
        ref="display"
        class="block max-h-[48vh] w-auto max-w-full cursor-crosshair touch-none select-none [image-rendering:pixelated]"
        @pointerdown="onPointerDown"
        @pointermove="onPointerMove"
        @pointerup="onPointerUp"
        @pointercancel="onPointerUp"
        @pointerleave="onPointerUp"
        @contextmenu.prevent
      />
    </div>
    <p class="text-[10px] leading-relaxed text-faint">
      虚线框内的原地图不会参与重绘；只涂框外要修改的区域。生成后可再次预览、放弃或采用。
    </p>
  </div>
</template>