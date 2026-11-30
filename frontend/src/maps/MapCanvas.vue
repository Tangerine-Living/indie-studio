<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import type { GameMap } from '../domain/types'
import { objectAt, solidAt, type Cell, type MapTool, type TileStamp } from './model'
import {
  drawMap,
  isoCellAt,
  isIsometricMap,
  mapWorldRect,
  screenToWorld,
  worldToCell,
  type Camera,
  type ScreenRect,
} from './render'

const props = defineProps<{
  map: GameMap
  tool: MapTool
  images: ReadonlyMap<string, CanvasImageSource>
  showGrid: boolean
  selectedObjectId: string | null
  preview: boolean
  /** 拖动矩形会填充该区域，而不是只绘制边框。 */
  rectFill?: boolean
  /** 画笔笔触会去掉重复的角格，与像素编辑器一致。 */
  pixelPerfect?: boolean
  /** 画笔粗细（格），1 为单格。 */
  brushSize?: number
  /** 从图集框选的瓦片区；大于 1×1 时按方块整片落笔。 */
  stamp?: TileStamp | null
}>()

const emit = defineEmits<{
  (e: 'begin-stroke'): void
  (e: 'paint', cells: Cell[]): void
  (e: 'erase', cells: Cell[]): void
  (e: 'collision', cells: Cell[], solid: boolean): void
  /** 高度工具：左键抬高、右键降低。 */
  (e: 'height', cells: Cell[], delta: number): void
  (e: 'pick', cell: Cell): void
  (e: 'fill', cell: Cell): void
  (e: 'replace', cell: Cell): void
  (e: 'select-object', id: string | null): void
  (e: 'add-object', cell: Cell): void
  (e: 'move-object', id: string, cell: Cell): void
  (e: 'zoom', zoom: number): void
  (e: 'cursor', cell: Cell | null): void
  (e: 'exit-preview'): void
  /** 拖边缘扩画布：松开时提交四个方向的格数。 */
  (e: 'expand', edges: { top: number; right: number; bottom: number; left: number }): void
}>()

const wrapper = ref<HTMLDivElement | null>(null)
const canvas = ref<HTMLCanvasElement | null>(null)
const cssWidth = ref(800)
const cssHeight = ref(600)
const hover = ref<Cell | null>(null)
const rect = ref<ScreenRect | null>(null)
const camera = reactive<Camera>({ x: 0, y: 0, zoom: 1 })

/** 缩放档位：10% 能装下很大的地图，600% 用来抠单个瓦片。 */
const ZOOM_STEPS = [0.1, 0.15, 0.25, 0.5, 0.75, 1, 1.5, 2, 3, 4, 6]

let ctx: CanvasRenderingContext2D | null = null
let observer: ResizeObserver | null = null
let drawHandle = 0
let dragging: 'paint' | 'erase' | 'collide' | 'height' | 'rect' | 'pan' | 'object' | null = null
let heightDelta = 1
let lastCell: Cell | null = null
let rectStart: Cell | null = null
let collideMode = true
let panLast = { x: 0, y: 0 }
let dragObject: { id: string; grabX: number; grabY: number } | null = null
/** 当前笔触已触及的单元格（像素完美模式）。 */
let strokeCells = new Set<string>()
const spaceDown = ref(false)
const panning = ref(false)

/** 空格会把拖动变成平移，因此光标要事先说明这一点。 */
const cursor = computed(() => {
  if (expandCursor.value) return expandCursor.value
  if (panning.value) return 'grabbing'
  if (spaceDown.value) return 'grab'
  if (props.preview) return 'default'
  return 'crosshair'
})

/** 拖边缘扩画布：手柄在画布四边外侧，拖动时实时预览、松开提交。 */
type EdgeSide = 'top' | 'right' | 'bottom' | 'left'
const EDGE_HANDLE = 10
const expanding = ref<{ side: EdgeSide; edges: { top: number; right: number; bottom: number; left: number } } | null>(null)
const expandCursor = ref<string | null>(null)

/** 手柄所在的世界坐标（以格为单位），随预览扩张一起移动。 */
function edgeHandles() {
  const pe = expanding.value?.edges ?? { top: 0, right: 0, bottom: 0, left: 0 }
  const px = props.map.tileSize * camera.zoom
  const w = cssWidth.value
  const h = cssHeight.value
  const originX = w / 2 - camera.x * camera.zoom - pe.left * px
  const originY = h / 2 - camera.y * camera.zoom - pe.top * px
  const right = originX + (props.map.width + pe.left + pe.right) * px
  const bottom = originY + (props.map.height + pe.top + pe.bottom) * px
  return { left: originX, right, top: originY, bottom }
}

/** 指针落在哪个边缘手柄上（屏幕 10px 容差）。 */
function edgeAt(point: { x: number; y: number }): EdgeSide | null {
  // 等距地图的边界不是轴对齐矩形，拖边扩画布在等距下禁用。
  if (isIsometricMap(props.map)) return null
  const box = edgeHandles()
  const insideX = point.x >= box.left - EDGE_HANDLE && point.x <= box.right + EDGE_HANDLE
  const insideY = point.y >= box.top - EDGE_HANDLE && point.y <= box.bottom + EDGE_HANDLE
  if (!insideX || !insideY) return null
  const near = [
    { side: 'top' as const, dist: Math.abs(point.y - box.top), axis: 'y' },
    { side: 'bottom' as const, dist: Math.abs(point.y - box.bottom), axis: 'y' },
    { side: 'left' as const, dist: Math.abs(point.x - box.left), axis: 'x' },
    { side: 'right' as const, dist: Math.abs(point.x - box.right), axis: 'x' },
  ].sort((a, b) => a.dist - b.dist)
  return near[0].dist <= EDGE_HANDLE ? near[0].side : null
}

function onExpandPointerDown(event: PointerEvent, side: EdgeSide) {
  if (props.preview) return
  event.preventDefault()
  event.stopPropagation()
  const start = eventPoint(event)
  expanding.value = { side, edges: { top: 0, right: 0, bottom: 0, left: 0 } }
  const anchor = { x: start.x, y: start.y }
  // 合成事件或已释放的指针会抛 NotFoundError；捕获失败不影响拖拽本身。
  try {
    canvas.value?.setPointerCapture?.(event.pointerId)
  } catch {
    /* 指针捕获不可用时仍用 window 上的监听完成拖拽 */
  }
  const move = (moveEvent: PointerEvent) => {
    const point = eventPoint(moveEvent)
    const delta = side === 'top' || side === 'bottom'
      ? (point.y - anchor.y) / (props.map.tileSize * camera.zoom)
      : (point.x - anchor.x) / (props.map.tileSize * camera.zoom)
    const signed = side === 'top' || side === 'left' ? -delta : delta
    const cells = Math.max(0, Math.round(signed))
    const current = expanding.value
    if (!current) return
    expanding.value = {
      side,
      edges: {
        top: side === 'top' ? cells : current.edges.top,
        bottom: side === 'bottom' ? cells : current.edges.bottom,
        left: side === 'left' ? cells : current.edges.left,
        right: side === 'right' ? cells : current.edges.right,
      },
    }
    scheduleDraw()
  }
  const cleanup = () => {
    window.removeEventListener('pointermove', move)
    window.removeEventListener('pointerup', commit)
    window.removeEventListener('pointercancel', cancel)
  }
  const commit = () => {
    cleanup()
    const edges = expanding.value?.edges
    expanding.value = null
    if (edges && edges.top + edges.right + edges.bottom + edges.left > 0) emit('expand', edges)
    scheduleDraw()
  }
  // 取消（如 Esc、指针被系统收回）只丢弃预览，不写回地图。
  const cancel = () => {
    cleanup()
    expanding.value = null
    scheduleDraw()
  }
  window.addEventListener('pointermove', move)
  window.addEventListener('pointerup', commit)
  window.addEventListener('pointercancel', cancel)
}

function onHoverEdge(event: PointerEvent) {
  if (dragging || props.preview) {
    expandCursor.value = null
    return
  }
  const side = edgeAt(eventPoint(event))
  expandCursor.value = side
    ? side === 'top' || side === 'bottom'
      ? 'ns-resize'
      : 'ew-resize'
    : null
}



const player = ref<{ x: number; y: number } | null>(null)
const pressed = new Set<string>()
let moveHandle = 0
let lastFrame = 0

function worldSize() {
  return {
    width: props.map.width * props.map.tileSize,
    height: props.map.height * props.map.tileSize,
  }
}

function fitCamera() {
  if (isIsometricMap(props.map)) {
    const rect = mapWorldRect(props.map)
    const fit = Math.min(cssWidth.value / rect.width, cssHeight.value / rect.height)
    let zoom = ZOOM_STEPS[0]
    for (const step of ZOOM_STEPS) {
      if (step <= fit) zoom = step
    }
    camera.zoom = zoom
    camera.x = rect.minX + rect.width / 2
    camera.y = rect.minY + rect.height / 2
    emit('zoom', camera.zoom)
    return
  }
  const world = worldSize()
  const fit = Math.min(cssWidth.value / world.width, cssHeight.value / world.height)
  let zoom = ZOOM_STEPS[0]
  for (const step of ZOOM_STEPS) {
    if (step <= fit) zoom = step
  }
  camera.zoom = zoom
  camera.x = world.width / 2
  camera.y = world.height / 2
  emit('zoom', camera.zoom)
}

function scheduleDraw() {
  if (drawHandle) return
  drawHandle = requestAnimationFrame(() => {
    drawHandle = 0
    render()
  })
}

function render() {
  if (!ctx) return
  // 兜底：每次绘制前核对画布与容器。部分宿主（窗口消息循环被
  // 挂起时）ResizeObserver 可能不触发，画布尺寸落后会导致挤压变形。
  const box = wrapper.value
  if (box) {
    const rectBox = box.getBoundingClientRect()
    const needW = Math.floor(rectBox.width)
    const needH = Math.floor(rectBox.height)
    if (needW >= 1 && needH >= 1 && (needW !== cssWidth.value || needH !== cssHeight.value)) {
      resize()
      return
    }
  }
  drawMap(ctx, {
    map: props.map,
    camera,
    width: cssWidth.value,
    height: cssHeight.value,
    images: props.images,
    grid: props.showGrid,
    hover: hover.value,
    hoverBox: hoverBox.value,
    rect: rect.value,
    selectedObjectId: props.selectedObjectId,
    player: player.value,
    preview: props.preview,
    previewEdges: expanding.value?.edges,
  })
}

function resize() {
  const box = wrapper.value
  const el = canvas.value
  if (!box || !el) return
  const rectBox = box.getBoundingClientRect()
  // 画布的绘制坐标必须与显示尺寸一致。父级还没布局或被折叠时量到 0，
  // 若强行套一个最小尺寸，地图会按小视口绘制、却在大区域里拉伸（挤压变形）。
  if (rectBox.width < 1 || rectBox.height < 1) return
  cssWidth.value = Math.floor(rectBox.width)
  cssHeight.value = Math.floor(rectBox.height)
  const dpr = window.devicePixelRatio || 1
  el.width = Math.floor(cssWidth.value * dpr)
  el.height = Math.floor(cssHeight.value * dpr)
  el.style.width = `${cssWidth.value}px`
  el.style.height = `${cssHeight.value}px`
  try {
    ctx = el.getContext('2d')
  } catch {
    ctx = null
  }
  ctx?.setTransform(dpr, 0, 0, dpr, 0, 0)
  render()
}

/** 视口尺寸变化（窗口缩放、侧栏收缩）后的统一处理：重量画布并按需重适配。 */
function onViewResize() {
  const previous = camera.zoom
  resize()
  if (!viewPinned && previous === 1) fitCamera()
  scheduleDraw()
}

function eventPoint(event: PointerEvent | WheelEvent): { x: number; y: number } {
  const el = canvas.value
  if (!el) return { x: 0, y: 0 }
  const box = el.getBoundingClientRect()
  return { x: event.clientX - box.left, y: event.clientY - box.top }
}

function cellAt(event: PointerEvent | WheelEvent): Cell {
  const point = eventPoint(event)
  const world = screenToWorld(camera, cssWidth.value, cssHeight.value, point.x, point.y)
  return isIsometricMap(props.map)
    ? isoCellAt(props.map, world.x, world.y)
    : worldToCell(props.map, world.x, world.y)
}

function inMap(cell: Cell): boolean {
  return cell.x >= 0 && cell.y >= 0 && cell.x < props.map.width && cell.y < props.map.height
}

function clampCell(cell: Cell): Cell {
  return {
    x: Math.max(0, Math.min(props.map.width - 1, cell.x)),
    y: Math.max(0, Math.min(props.map.height - 1, cell.y)),
  }
}

/** 使用 Bresenham 直线，快速拖动不会留下空洞。 */
function lineCells(from: Cell, to: Cell): Cell[] {
  const cells: Cell[] = []
  let x = from.x
  let y = from.y
  const dx = Math.abs(to.x - x)
  const dy = -Math.abs(to.y - y)
  const sx = x < to.x ? 1 : -1
  const sy = y < to.y ? 1 : -1
  let err = dx + dy
  for (;;) {
    cells.push({ x, y })
    if (x === to.x && y === to.y) break
    const e2 = 2 * err
    if (e2 >= dy) {
      err += dy
      x += sx
    }
    if (e2 <= dx) {
      err += dx
      y += sy
    }
  }
  return cells.filter(inMap)
}

/** 被拖动矩形的边框单元格，用于描边形状模式。 */
function rectBorderCells(a: Cell, b: Cell): Cell[] {
  const x0 = Math.max(0, Math.min(a.x, b.x))
  const x1 = Math.min(props.map.width - 1, Math.max(a.x, b.x))
  const y0 = Math.max(0, Math.min(a.y, b.y))
  const y1 = Math.min(props.map.height - 1, Math.max(a.y, b.y))
  const cells: Cell[] = []
  for (let x = x0; x <= x1; x += 1) {
    cells.push({ x, y: y0 })
    if (y1 !== y0) cells.push({ x, y: y1 })
  }
  for (let y = y0 + 1; y < y1; y += 1) {
    cells.push({ x: x0, y })
    if (x1 !== x0) cells.push({ x: x1, y })
  }
  return cells
}

/**
 * 去掉 L 形步进中的中间单元格，使手绘笔触保持一
 * 格宽且没有重复的角，与像素编辑器的
 * 像素完美模式一致。
 */
function pixelPerfectPath(path: Cell[]): Cell[] {
  if (path.length < 3) return path
  const out: Cell[] = [path[0]]
  for (let i = 1; i < path.length - 1; i += 1) {
    const previous = out[out.length - 1]
    const current = path[i]
    const next = path[i + 1]
    const stepPrev = Math.abs(previous.x - current.x) + Math.abs(previous.y - current.y) === 1
    const stepNext = Math.abs(current.x - next.x) + Math.abs(current.y - next.y) === 1
    const diagonal =
      Math.abs(previous.x - next.x) === 1 && Math.abs(previous.y - next.y) === 1
    const turnsCorner = stepPrev && stepNext && diagonal
    if (turnsCorner) continue
    out.push(current)
  }
  out.push(path[path.length - 1])
  return out
}

/** 画笔边长（格），限制在 1–16。 */
const brushSpan = computed(() => Math.max(1, Math.min(16, Math.round(props.brushSize ?? 1))))
/** 方块从笔触中心向左上偏移的格数；偶数粗细时中心偏右下。 */
const brushOffset = computed(() => Math.floor((brushSpan.value - 1) / 2))

/**
 * 把笔触经过的每格扩展成粗细方块。相邻锚点会重叠，
 * 因此按格去重，并裁掉地图外的部分。
 */
function spreadCells(cells: Cell[]): Cell[] {
  const span = brushSpan.value
  if (span <= 1) return cells
  const offset = brushOffset.value
  const seen = new Set<string>()
  const out: Cell[] = []
  for (const cell of cells) {
    for (let dy = 0; dy < span; dy += 1) {
      const y = cell.y - offset + dy
      if (y < 0 || y >= props.map.height) continue
      for (let dx = 0; dx < span; dx += 1) {
        const x = cell.x - offset + dx
        if (x < 0 || x >= props.map.width) continue
        const key = `${x},${y}`
        if (seen.has(key)) continue
        seen.add(key)
        out.push({ x, y })
      }
    }
  }
  return out
}

/** 选区大过一格时改用整片落笔，画笔粗细不再参与。 */
const stampBox = computed(() => {
  const stamp = props.stamp
  if (!stamp || stamp.width * stamp.height <= 1) return null
  return stamp
})

/** 笔触实际覆盖的格子：粗细方块，或多瓦片选区整片。 */
function strokeFootprint(cells: Cell[]): Cell[] {
  const box = stampBox.value
  if (!box) return spreadCells(cells)
  const seen = new Set<string>()
  const out: Cell[] = []
  for (const cell of cells) {
    for (let dy = 0; dy < box.height; dy += 1) {
      const y = cell.y + dy
      if (y < 0 || y >= props.map.height) continue
      for (let dx = 0; dx < box.width; dx += 1) {
        const x = cell.x + dx
        if (x < 0 || x >= props.map.width) continue
        const key = `${x},${y}`
        if (seen.has(key)) continue
        seen.add(key)
        out.push({ x, y, tile: box.tiles[dy * box.width + dx] })
      }
    }
  }
  return out
}

/** 光标覆盖范围（格），与落笔范围一致；非笔类工具只显示单格。 */
const hoverBox = computed(() => {
  if (props.tool !== 'brush' && props.tool !== 'eraser') return undefined
  const box = stampBox.value
  if (box) return { w: box.width, h: box.height, ox: 0, oy: 0 }
  const span = brushSpan.value
  const offset = Math.floor((span - 1) / 2)
  return { w: span, h: span, ox: -offset, oy: -offset }
})

function rectCells(a: Cell, b: Cell): Cell[] {
  const cells: Cell[] = []
  const x0 = Math.max(0, Math.min(a.x, b.x))
  const x1 = Math.min(props.map.width - 1, Math.max(a.x, b.x))
  const y0 = Math.max(0, Math.min(a.y, b.y))
  const y1 = Math.min(props.map.height - 1, Math.max(a.y, b.y))
  for (let y = y0; y <= y1; y += 1) {
    for (let x = x0; x <= x1; x += 1) cells.push({ x, y })
  }
  return cells
}

function beginStroke() {
  emit('begin-stroke')
}

function onPointerDown(event: PointerEvent) {
  if (props.preview) return
  // 边缘手柄优先：先于任何工具落笔。
  if (event.button === 0 && !spaceDown.value) {
    const side = edgeAt(eventPoint(event))
    if (side) {
      onExpandPointerDown(event, side)
      return
    }
  }
  const cell = cellAt(event)
  if (event.button === 1 || spaceDown.value) {
    dragging = 'pan'
    panning.value = true
    panLast = { x: event.clientX, y: event.clientY }
    canvas.value?.setPointerCapture?.(event.pointerId)
    event.preventDefault()
    return
  }
  if (event.button !== 0 && event.button !== 2) return
  const eraseClick = event.button === 2
  const tool = props.tool
  canvas.value?.setPointerCapture?.(event.pointerId)

  if (tool === 'bucket') {
    if (!inMap(cell)) return
    // 点击填充连通的区域；Shift 则替换该图块的每一个单元格。
    if (event.shiftKey) emit('replace', cell)
    else emit('fill', cell)
    return
  }
  if (tool === 'brush') {
    beginStroke()
    strokeCells = new Set<string>()
    if (eraseClick) {
      dragging = 'erase'
      if (inMap(cell)) emit('erase', strokeFootprint([cell]))
    } else {
      dragging = 'paint'
      if (inMap(cell)) emit('paint', strokeFootprint([cell]))
    }
    lastCell = cell
    return
  }
  if (tool === 'eraser') {
    beginStroke()
    dragging = 'erase'
    if (inMap(cell)) emit('erase', strokeFootprint([cell]))
    lastCell = cell
    return
  }
  if (tool === 'collision') {
    beginStroke()
    dragging = 'collide'
    collideMode = !eraseClick
    if (inMap(cell)) emit('collision', [cell], collideMode)
    lastCell = cell
    return
  }
  if (tool === 'height') {
    beginStroke()
    dragging = 'height'
    heightDelta = eraseClick ? -1 : 1
    if (inMap(cell)) emit('height', [cell], heightDelta)
    lastCell = cell
    return
  }
  if (tool === 'rect') {
    if (!inMap(cell)) return
    rectStart = cell
    rect.value = { x0: cell.x, y0: cell.y, x1: cell.x, y1: cell.y }
    dragging = 'rect'
    return
  }
  if (tool === 'eyedropper') {
    if (inMap(cell)) emit('pick', cell)
    return
  }
  if (tool === 'object') {
    const point = eventPoint(event)
    const world = screenToWorld(camera, cssWidth.value, cssHeight.value, point.x, point.y)
    const iso = isIsometricMap(props.map)
    const hit = iso
      ? objectAt(props.map, cell.x + 0.5, cell.y + 0.5)
      : objectAt(props.map, world.x, world.y)
    if (hit) {
      beginStroke()
      emit('select-object', hit.id)
      dragging = 'object'
      dragObject = {
        id: hit.id,
        grabX: (iso ? cell.x + 0.5 : world.x / props.map.tileSize) - hit.x,
        grabY: (iso ? cell.y + 0.5 : world.y / props.map.tileSize) - hit.y,
      }
    } else if (!eraseClick) {
      beginStroke()
      emit('add-object', clampCell(cell))
    } else {
      emit('select-object', null)
    }
    return
  }
}

function onPointerMove(event: PointerEvent) {
  onHoverEdge(event)
  const cell = cellAt(event)
  hover.value = inMap(cell) ? cell : null
  emit('cursor', hover.value)
  if (!dragging) {
    scheduleDraw()
    return
  }
  if (dragging === 'pan') {
    camera.x -= (event.clientX - panLast.x) / camera.zoom
    camera.y -= (event.clientY - panLast.y) / camera.zoom
    panLast = { x: event.clientX, y: event.clientY }
    scheduleDraw()
    return
  }
  if (dragging === 'paint' || dragging === 'erase' || dragging === 'collide') {
    let path = lastCell ? lineCells(lastCell, cell) : inMap(cell) ? [cell] : []
    lastCell = cell
    if (dragging === 'paint' && props.pixelPerfect) {
      path = pixelPerfectPath(path).filter((item) => {
        const key = `${item.x},${item.y}`
        if (strokeCells.has(key)) return false
        strokeCells.add(key)
        return true
      })
    }
    if (path.length === 0) return
    if (dragging === 'paint') emit('paint', strokeFootprint(path))
    else if (dragging === 'erase') emit('erase', strokeFootprint(path))
    else emit('collision', path, collideMode)
    scheduleDraw()
    return
  }
  if (dragging === 'height') {
    const path = lastCell ? lineCells(lastCell, cell) : inMap(cell) ? [cell] : []
    lastCell = cell
    if (path.length > 0) emit('height', path, heightDelta)
    scheduleDraw()
    return
  }
  if (dragging === 'rect' && rectStart) {
    const clamped = clampCell(cell)
    rect.value = { x0: rectStart.x, y0: rectStart.y, x1: clamped.x, y1: clamped.y }
    scheduleDraw()
    return
  }
  if (dragging === 'object' && dragObject) {
    const point = eventPoint(event)
    const world = screenToWorld(camera, cssWidth.value, cssHeight.value, point.x, point.y)
    const iso = isIsometricMap(props.map)
    const x = iso
      ? Math.round((cell.x + 0.5 - dragObject.grabX) * 2) / 2
      : Math.round((world.x / props.map.tileSize - dragObject.grabX) * 2) / 2
    const y = iso
      ? Math.round((cell.y + 0.5 - dragObject.grabY) * 2) / 2
      : Math.round((world.y / props.map.tileSize - dragObject.grabY) * 2) / 2
    emit('move-object', dragObject.id, {
      x: Math.max(0, Math.min(props.map.width, x)),
      y: Math.max(0, Math.min(props.map.height, y)),
    })
    scheduleDraw()
  }
}

function onPointerUp(event: PointerEvent) {
  canvas.value?.releasePointerCapture?.(event.pointerId)
  if (dragging === 'rect' && rect.value) {
    const build = props.rectFill === false ? rectBorderCells : rectCells
    const cells = build(
      { x: rect.value.x0, y: rect.value.y0 },
      { x: rect.value.x1, y: rect.value.y1 },
    )
    if (cells.length > 0) emit('paint', cells)
    rect.value = null
    rectStart = null
  }
  dragging = null
  panning.value = false
  lastCell = null
  dragObject = null
  scheduleDraw()
}

function onPointerLeave() {
  expandCursor.value = null
  if (!dragging) {
    hover.value = null
    emit('cursor', null)
    scheduleDraw()
  }
}

function onWheel(event: WheelEvent) {
  if (props.preview) return
  event.preventDefault()
  const point = eventPoint(event)
  const before = screenToWorld(camera, cssWidth.value, cssHeight.value, point.x, point.y)
  const index = ZOOM_STEPS.findIndex((step) => step >= camera.zoom - 0.001)
  const nextIndex = Math.max(
    0,
    Math.min(ZOOM_STEPS.length - 1, (index < 0 ? 0 : index) + (event.deltaY < 0 ? 1 : -1)),
  )
  camera.zoom = ZOOM_STEPS[nextIndex]
  const after = screenToWorld(camera, cssWidth.value, cssHeight.value, point.x, point.y)
  camera.x += before.x - after.x
  camera.y += before.y - after.y
  emit('zoom', camera.zoom)
  scheduleDraw()
}

function onKeyDown(event: KeyboardEvent) {
  if (event.code === 'Space') spaceDown.value = true
  if (!props.preview) return
  if (event.key === 'Escape') {
    emit('exit-preview')
    return
  }
  const key = event.key.toLowerCase()
  if (['w', 'a', 's', 'd', 'arrowup', 'arrowdown', 'arrowleft', 'arrowright'].includes(key)) {
    pressed.add(key)
    event.preventDefault()
  }
}

function onKeyUp(event: KeyboardEvent) {
  if (event.code === 'Space') spaceDown.value = false
  pressed.delete(event.key.toLowerCase())
}

function onBlur() {
  spaceDown.value = false
  panning.value = false
  pressed.clear()
}

/**
 * 恢复过视图后（setView），窗口尺寸变化不再自动重设缩放：
 * 用户花时间摆好的位置不该被一次布局变化抹掉。
 */
let viewPinned = false

/** 编辑器的视图，在漫游预览结束时恢复。 */
let restoreCamera: Camera | null = null

function startPreview() {
  const spawn = props.map.objects.find((object) => object.kind === 'spawn')
  const tile = props.map.tileSize
  restoreCamera = { x: camera.x, y: camera.y, zoom: camera.zoom }
  player.value = spawn
    ? { x: (spawn.x + spawn.w / 2) * tile, y: (spawn.y + spawn.h) * tile - 1 }
    : { x: (props.map.width / 2) * tile, y: (props.map.height / 2) * tile }
  camera.zoom = 2
  camera.x = player.value.x
  camera.y = player.value.y - tile
  emit('zoom', camera.zoom)
  lastFrame = performance.now()
  if (!moveHandle) moveHandle = requestAnimationFrame(tickMovement)
}

function stopPreview() {
  if (moveHandle) cancelAnimationFrame(moveHandle)
  moveHandle = 0
  player.value = null
  pressed.clear()
  if (restoreCamera) {
    camera.x = restoreCamera.x
    camera.y = restoreCamera.y
    camera.zoom = restoreCamera.zoom
    restoreCamera = null
    emit('zoom', camera.zoom)
  }
  scheduleDraw()
}

function tickMovement(now: number) {
  moveHandle = requestAnimationFrame(tickMovement)
  const delta = Math.min(64, now - lastFrame)
  lastFrame = now
  const current = player.value
  if (!current) return
  const speed = 0.14 * delta
  let dx = 0
  let dy = 0
  if (pressed.has('w') || pressed.has('arrowup')) dy -= speed
  if (pressed.has('s') || pressed.has('arrowdown')) dy += speed
  if (pressed.has('a') || pressed.has('arrowleft')) dx -= speed
  if (pressed.has('d') || pressed.has('arrowright')) dx += speed
  if (dx !== 0 || dy !== 0) {
    const length = Math.hypot(dx, dy)
    const nx = (dx / length) * speed
    const ny = (dy / length) * speed
    const map = props.map
    if (!solidAt(map, current.x + nx, current.y)) current.x += nx
    if (!solidAt(map, current.x, current.y + ny)) current.y += ny
  }
  camera.x += (current.x - camera.x) * 0.25
  camera.y += (current.y - props.map.tileSize - camera.y) * 0.25
  render()
}

watch(
  () => props.map.id,
  () => {
    resize()
    fitCamera()
    scheduleDraw()
  },
)
watch(() => props.map.layers, scheduleDraw, { deep: true })
watch(() => props.map.objects, scheduleDraw, { deep: true })
watch(() => props.images, scheduleDraw, { deep: false })
watch(() => props.showGrid, scheduleDraw)
watch(() => props.selectedObjectId, scheduleDraw)
watch(
  () => props.preview,
  (on) => {
    if (on) startPreview()
    else stopPreview()
  },
)

onMounted(() => {
  // 挂载时容器可能尚未布局（宽度为 0）；此时跳过，等 ResizeObserver
  // 在布局完成后给出真实尺寸，避免用一个不匹配的视口去适配。
  resize()
  if (cssWidth.value >= 1 && cssHeight.value >= 1) fitCamera()
  if (typeof ResizeObserver !== 'undefined') {
    observer = new ResizeObserver(() => onViewResize())
    if (wrapper.value) observer.observe(wrapper.value)
  }
  window.addEventListener('keydown', onKeyDown)
  window.addEventListener('keyup', onKeyUp)
  window.addEventListener('blur', onBlur)
})

onBeforeUnmount(() => {
  observer?.disconnect()
  if (drawHandle) cancelAnimationFrame(drawHandle)
  if (moveHandle) cancelAnimationFrame(moveHandle)
  window.removeEventListener('keydown', onKeyDown)
  window.removeEventListener('keyup', onKeyUp)
  window.removeEventListener('blur', onBlur)
})

defineExpose({
  fit: () => {
    viewPinned = false
    fitCamera()
    scheduleDraw()
  },
  zoomOut: () => {
    const index = ZOOM_STEPS.findIndex((step) => step >= camera.zoom - 0.001)
    camera.zoom = ZOOM_STEPS[Math.max(0, (index < 0 ? 0 : index) - 1)]
    emit('zoom', camera.zoom)
    scheduleDraw()
  },
  zoomIn: () => {
    const index = ZOOM_STEPS.findIndex((step) => step >= camera.zoom - 0.001)
    camera.zoom = ZOOM_STEPS[Math.min(ZOOM_STEPS.length - 1, (index < 0 ? 0 : index) + 1)]
    emit('zoom', camera.zoom)
    scheduleDraw()
  },
  /** 当前视图，供页面切换后原样恢复。 */
  getView: (): Camera => ({ x: camera.x, y: camera.y, zoom: camera.zoom }),
  setView: (view: Camera) => {
    camera.x = view.x
    camera.y = view.y
    camera.zoom = view.zoom
    viewPinned = true
    emit('zoom', camera.zoom)
    scheduleDraw()
  },
})
</script>

<template>
  <div ref="wrapper" class="relative h-full w-full overflow-hidden">
    <canvas
      ref="canvas"
      class="block h-full w-full touch-none"
      :style="{ cursor }"
      @pointerdown="onPointerDown"
      @pointermove="onPointerMove"
      @pointerup="onPointerUp"
      @pointerleave="onPointerLeave"
      @wheel="onWheel"
      @contextmenu.prevent
    />
    <div
      v-if="preview"
      class="pointer-events-none absolute bottom-3 left-1/2 -translate-x-1/2 rounded-lg border border-line bg-panel/85 px-3 py-1.5 text-[11px] text-muted backdrop-blur"
    >
      WASD / 方向键行走 · Esc 退出预览
    </div>
  </div>
</template>
