<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import type { GameMap } from '../domain/types'
import type { TileStamp } from './model'

const props = defineProps<{
  map: GameMap
  tilesetIndex: number
  images: ReadonlyMap<string, CanvasImageSource>
  selected: { set: number; tile: number }
  /** 当前图集里已框选的瓦片区，用于绘制选区。 */
  stamp?: TileStamp | null
}>()

const emit = defineEmits<{
  (e: 'select', stamp: TileStamp): void
}>()

const canvas = ref<HTMLCanvasElement | null>(null)
const dragging = ref(false)
const dragFrom = ref<{ col: number; row: number } | null>(null)
const dragTo = ref<{ col: number; row: number } | null>(null)
/** 点击时的屏幕坐标，用来区分“单击”与“拖动框选”。 */
let downAt: { x: number; y: number } | null = null
let extending = false
/** 瓦片显示尺寸由图集决定，用户不需要自己调；大图集滚动查看。 */
const sheet = computed(() => grid())
const displayTile = computed(() => Math.max(32, sheet.value?.set.tileSize ?? 32))

/** 当前图集的列数、行数与瓦片尺寸。 */
function grid() {
  const set = props.map.tilesets[props.tilesetIndex]
  if (!set) return null
  return { set, cols: set.columns, rows: Math.max(1, Math.ceil(set.tileCount / set.columns)) }
}

const checker = ref<CanvasPattern | null>(null)
function checkerPattern(ctx: CanvasRenderingContext2D): CanvasPattern | null {
  if (checker.value) return checker.value
  const tile = document.createElement('canvas')
  tile.width = 16
  tile.height = 16
  const paint = tile.getContext('2d')
  if (!paint) return null
  paint.fillStyle = '#121922'
  paint.fillRect(0, 0, 16, 16)
  paint.fillStyle = '#18212c'
  paint.fillRect(0, 0, 8, 8)
  paint.fillRect(8, 8, 8, 8)
  checker.value = ctx.createPattern(tile, 'repeat')
  return checker.value
}

function paint() {
  const el = canvas.value
  const g = grid()
  if (!el || !g) return
  const { set, cols, rows } = g
  const image = props.images.get(set.assetId)
  const ctx = el.getContext('2d')
  if (!ctx) return
  el.width = cols * set.tileSize
  el.height = rows * set.tileSize
  ctx.clearRect(0, 0, el.width, el.height)
  // 透明棋盘格底板：空瓦片不会被误认为画了深色底。
  const tilePattern = checkerPattern(ctx)
  ctx.fillStyle = tilePattern ?? '#121922'
  ctx.fillRect(0, 0, el.width, el.height)
  if (image) {
    ctx.imageSmoothingEnabled = false
    ctx.drawImage(image, 0, 0, el.width, el.height)
  }
  ctx.strokeStyle = 'rgba(160, 190, 220, 0.25)'
  ctx.lineWidth = 1
  for (let x = 1; x < cols; x += 1) {
    ctx.beginPath()
    ctx.moveTo(x * set.tileSize + 0.5, 0)
    ctx.lineTo(x * set.tileSize + 0.5, el.height)
    ctx.stroke()
  }
  for (let y = 1; y < rows; y += 1) {
    ctx.beginPath()
    ctx.moveTo(0, y * set.tileSize + 0.5)
    ctx.lineTo(el.width, y * set.tileSize + 0.5)
    ctx.stroke()
  }

  // 拖动中的矩形优先显示，松手后改由 stamp 绘制持久选区。
  const from = dragFrom.value
  const to = dragTo.value
  let x0 = 0
  let y0 = 0
  let w = 0
  let h = 0
  if (dragging.value && from && to) {
    x0 = Math.min(from.col, to.col)
    y0 = Math.min(from.row, to.row)
    w = Math.abs(from.col - to.col) + 1
    h = Math.abs(from.row - to.row) + 1
  } else if (props.stamp && props.stamp.set === props.tilesetIndex) {
    const stamp = props.stamp
    x0 = stamp.tile % cols
    y0 = Math.floor(stamp.tile / cols)
    w = Math.min(stamp.width, cols - x0)
    h = Math.min(stamp.height, rows - y0)
  } else if (props.selected.set === props.tilesetIndex) {
    // 选区来自别的图集：给整幅描边，说明当前图集的瓦片没有被选中。
    ctx.strokeStyle = 'rgba(110, 198, 232, 0.4)'
    ctx.lineWidth = 2
    ctx.strokeRect(1, 1, el.width - 2, el.height - 2)
    return
  }
  if (w <= 0 || h <= 0) return
  const size = set.tileSize
  ctx.fillStyle = 'rgba(110, 198, 232, 0.16)'
  ctx.fillRect(x0 * size, y0 * size, w * size, h * size)
  ctx.strokeStyle = '#6ec6e8'
  ctx.lineWidth = 2
  ctx.strokeRect(x0 * size + 1, y0 * size + 1, w * size - 2, h * size - 2)
}

/** 把任意格子夹进图集范围，末尾不满的行落到最后一个真实瓦片上。 */
function clampToGrid(col: number, row: number, g: NonNullable<ReturnType<typeof grid>>) {
  const c = Math.max(0, Math.min(g.cols - 1, col))
  const r = Math.max(0, Math.min(g.rows - 1, row))
  if (r * g.cols + c >= g.set.tileCount) {
    const last = g.set.tileCount - 1
    return { col: last % g.cols, row: Math.floor(last / g.cols) }
  }
  return { col: c, row: r }
}

/**
 * 指针所在的瓦片。拖到画布外时夹紧到边缘，选区仍能继续扩展；
 * 落在末尾不满的空位里则忽略。
 */
function cellFrom(event: PointerEvent, allowOutside: boolean): { col: number; row: number } | null {
  const el = canvas.value
  const g = grid()
  if (!el || !g) return null
  const box = el.getBoundingClientRect()
  const sx = ((event.clientX - box.left) / box.width) * el.width
  const sy = ((event.clientY - box.top) / box.height) * el.height
  const col = Math.floor(sx / g.set.tileSize)
  const row = Math.floor(sy / g.set.tileSize)
  if (col < 0 || col >= g.cols || row < 0 || row >= g.rows) {
    return allowOutside ? clampToGrid(col, row, g) : null
  }
  if (row * g.cols + col >= g.set.tileCount) return null
  return { col, row }
}

/** 当前选区的左上角，Shift+单击从这里开始扩展。 */
function anchorCell(): { col: number; row: number } | null {
  const stamp = props.stamp
  const g = grid()
  if (!stamp || !g || stamp.set !== props.tilesetIndex) return null
  return { col: stamp.tile % g.cols, row: Math.floor(stamp.tile / g.cols) }
}

/** 把两个角之间的矩形定成选区并交给父组件。 */
function commitSelection() {
  const from = dragFrom.value
  const to = dragTo.value
  const g = grid()
  if (!from || !to || !g) return
  const x0 = Math.min(from.col, to.col)
  const y0 = Math.min(from.row, to.row)
  const width = Math.abs(from.col - to.col) + 1
  const height = Math.abs(from.row - to.row) + 1
  const tiles: number[] = []
  for (let row = y0; row < y0 + height; row += 1) {
    for (let col = x0; col < x0 + width; col += 1) tiles.push(row * g.cols + col)
  }
  emit('select', { set: props.tilesetIndex, tile: y0 * g.cols + x0, width, height, tiles })
}

function onPointerDown(event: PointerEvent) {
  if (event.button !== 0) return
  const cell = cellFrom(event, false)
  if (!cell) return
  // Shift+单击从当前选区左上角扩展，免去在小画布上精确拖拽。
  const anchor = event.shiftKey ? anchorCell() : null
  extending = Boolean(anchor)
  dragging.value = true
  downAt = { x: event.clientX, y: event.clientY }
  dragFrom.value = anchor ?? cell
  dragTo.value = cell
  canvas.value?.setPointerCapture?.(event.pointerId)
  event.preventDefault()
  if (anchor) commitSelection()
  paint()
}

function onPointerMove(event: PointerEvent) {
  if (!dragging.value || !dragFrom.value) return
  const cell = cellFrom(event, true)
  if (!cell) return
  if (cell.col === dragTo.value?.col && cell.row === dragTo.value?.row) return
  dragTo.value = cell
  paint()
}

function onPointerUp(event: PointerEvent) {
  if (!dragging.value) return
  canvas.value?.releasePointerCapture?.(event.pointerId)
  dragging.value = false
  // 移动不足 4px 视为单击：永远只选按下时的那一块，
  // 不受按住期间划过一格边界的影响。
  if (!extending && downAt && Math.hypot(event.clientX - downAt.x, event.clientY - downAt.y) < 4) {
    dragTo.value = dragFrom.value
  }
  extending = false
  downAt = null
  commitSelection()
  dragFrom.value = null
  dragTo.value = null
  paint()
}

function onPointerCancel() {
  dragging.value = false
  extending = false
  downAt = null
  dragFrom.value = null
  dragTo.value = null
  paint()
}

watch(
  () => [props.tilesetIndex, props.selected, props.stamp, props.images, props.map.tilesets] as const,
  paint,
  { deep: true },
)

onMounted(paint)
</script>

<template>
  <div class="min-w-0">
    <div class="max-h-60 overflow-auto rounded-md border border-line">
      <canvas
        ref="canvas"
        class="mx-auto block cursor-crosshair touch-none select-none"
        :style="{
          width: `${(sheet?.cols ?? 1) * displayTile}px`,
          imageRendering: 'pixelated',
        }"
        @pointerdown="onPointerDown"
        @pointermove="onPointerMove"
        @pointerup="onPointerUp"
        @pointercancel="onPointerCancel"
        @contextmenu.prevent
      />
    </div>
    <div class="mt-1 flex items-center gap-2 font-mono text-[10px] text-faint">
      <span>#{{ selected.set }} · 瓦片 {{ selected.tile }}</span>
      <span v-if="stamp && stamp.width * stamp.height > 1" class="text-accent">
        {{ stamp.width }}×{{ stamp.height }}
      </span>
      <span class="ml-auto">{{ map.tilesets[tilesetIndex]?.tileCount ?? 0 }} 格</span>
    </div>
    <p class="mt-0.5 text-[10px] leading-4 text-faint">拖拽框选，Shift+单击扩展，单击选单格</p>
  </div>
</template>