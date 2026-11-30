<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { PanelRightClose, PanelRightOpen } from 'lucide-vue-next'
import { useAppStore } from '../stores/app'
import { confirmDialog } from '../lib/dialogs'
import { clamp } from '../lib/utils'
import { readView, writeView } from '../lib/viewState'
import type { Asset } from '../domain/types'
import EditorBrushSection from '../components/EditorBrushSection.vue'
import EditorColorSection from '../components/EditorColorSection.vue'
import EditorFillSection from '../components/EditorFillSection.vue'
import EditorMatteSection from '../components/EditorMatteSection.vue'
import EditorLayersPanel from '../components/EditorLayersPanel.vue'
import EditorTimeline from '../components/EditorTimeline.vue'
import EditorHeader from '../components/EditorHeader.vue'
import EditorSelectionBar from '../components/EditorSelectionBar.vue'
import EditorExportDialog from '../components/EditorExportDialog.vue'
import EditorFooter from '../components/EditorFooter.vue'
import EditorToolbar from '../components/EditorToolbar.vue'
import EditorShortcutsDialog from '../components/EditorShortcutsDialog.vue'
import SheetSliceDialog from '../components/SheetSliceDialog.vue'
import {
  drawCanvasBacking,
  drawPixelGrid,
  imageCanvas,
  invalidateCanvases,
  paintComposite,
} from '../editor/canvas'
import { LOUPE_PIXELS, LOUPE_SIZE, LOUPE_ZOOM, createLoupe } from '../editor/loupe'
import {
  activeLayer,
  activeLayerImage,
  applySlices,
  compositeDoc,
  createDoc,
  restoreDoc,
  snapshotDoc,
  uniformFrameDuration,
  type DocSnapshot,
  type EditorDoc,
} from '../editor/document'
import {
  ensureFrameSlots,
  loadAnimationFrames,
  loadSource,
  loadVersionFallback,
} from '../editor/load'
import {
  cloneImage,
  colorMatches,
  hexToRGBA,
  pixelAt,
  rgbaToHex,
  type PixelImage,
  type RGBA,
} from '../editor/pixels'
import {
  clearSelection,
  extractSelection,
  invertSelection,
  pasteImage,
  replaceColor,
  selectAll,
  selectionFromAlpha,
  type Selection,
} from '../editor/selection'
import { TOOLS } from '../editor/tools'
import type { MirrorMode, ToolId } from '../editor/tools'
import { resolveShortcuts } from '../editor/shortcuts'
import type { ShortcutMap } from '../editor/shortcuts'
import { createSampling } from '../editor/sampling'
import { createTimeline } from '../editor/timeline'
import { createLayers } from '../editor/layers'
import { createViewport } from '../editor/viewport'
import { createPointer } from '../editor/pointer'
import { createKeyboard } from '../editor/keyboard'
import { writeImageToClipboard } from '../editor/clipboard'
import type { SliceResult } from '../editor/slice'
import { composeSheet, sheetInfoFor } from '../editor/sheet'

const store = useAppStore()

const MAX_HISTORY = 60

const asset = computed(() => store.assets.find((item) => item.id === store.editorAssetId) ?? null)
const paletteColors = computed(() => {
  const paletteId = asset.value?.paletteId ?? store.session?.project.settings.defaultPaletteId
  return store.palettes.find((palette) => palette.id === paletteId)?.colors ?? []
})

const doc = shallowRef<EditorDoc | null>(null)
const loading = ref(true)
const loadError = ref<string | null>(null)
const loadWarning = ref('')
const saving = ref(false)
const dirty = ref(false)
const savedVersion = ref<string | null>(null)

const tool = ref<ToolId>('pencil')
/** 画布光标跟随工具，使模式在点击前就可见。 */
const cursorForTool = computed(() => {
  switch (tool.value) {
    case 'move':
      return 'move'
    case 'bucket':
      return 'copy'
    case 'eyedropper':
      // 在为去底或替换工具取色时，十字光标读起来是
      // “点击一个像素”，而不是“复制”。
      return pickTarget.value ? 'crosshair' : 'copy'
    case 'eraser':
      return 'cell'
    default:
      return 'crosshair'
  }
})
const color = ref('#f2e6c9')
/** 右键绘制使用的背景色，与前景色一起构成双色绘制。 */
const secondaryColor = ref('#000000')

/** 可重绑的单键快捷键；未保存时使用默认表。 */
const shortcutMap = ref<ShortcutMap>(resolveShortcuts(store.editorSettings?.shortcuts))
const shortcutsOpen = ref(false)
watch(
  () => store.editorSettings?.shortcuts,
  (saved) => {
    if (!shortcutsOpen.value) shortcutMap.value = resolveShortcuts(saved)
  },
  { deep: true },
)
const brushSize = ref(1)
const shapeFilled = ref(false)
const pixelPerfect = ref(false)
const symmetry = ref<MirrorMode>('none')
const fillTolerance = ref(0)
const fillContiguous = ref(true)
const recolorFrom = ref('#000000')

/* ------------------------------------------------------------ 工作台布局 */

/** 右侧属性面板分页；对照专业编辑器，避免所有设置堆成一长列。 */
const PANEL_TABS = [
  { id: 'color', label: '颜色' },
  { id: 'tool', label: '工具' },
  { id: 'matte', label: '处理' },
] as const
type PanelTab = (typeof PANEL_TABS)[number]['id']

interface EditorLayout {
  panelWidth: number
  panelTab: PanelTab
  panelCollapsed: boolean
  timelineHeight: number
  toolsFlat: boolean
}

const LAYOUT_KEY = 'editor:layout'
const savedLayout = readView<EditorLayout>(LAYOUT_KEY)
const panelWidth = ref(clamp(savedLayout?.panelWidth ?? 248, 220, 420))
const panelTab = ref<PanelTab>(savedLayout?.panelTab ?? 'color')
const panelCollapsed = ref(savedLayout?.panelCollapsed ?? false)
const timelineHeight = ref(clamp(savedLayout?.timelineHeight ?? 100, 88, 280))
const toolsFlat = ref(savedLayout?.toolsFlat ?? false)

watch(
  [panelWidth, panelTab, panelCollapsed, timelineHeight, toolsFlat],
  () => {
    writeView<EditorLayout>(LAYOUT_KEY, {
      panelWidth: panelWidth.value,
      panelTab: panelTab.value,
      panelCollapsed: panelCollapsed.value,
      timelineHeight: timelineHeight.value,
      toolsFlat: toolsFlat.value,
    })
  },
  { deep: true },
)

let panelDrag: { x: number; width: number } | null = null
function startPanelResize(event: PointerEvent): void {
  panelDrag = { x: event.clientX, width: panelWidth.value }
  window.addEventListener('pointermove', onPanelResize)
  window.addEventListener('pointerup', stopPanelResize)
  event.preventDefault()
}
function onPanelResize(event: PointerEvent): void {
  if (!panelDrag) return
  panelWidth.value = clamp(panelDrag.width - (event.clientX - panelDrag.x), 220, 420)
}
function stopPanelResize(): void {
  panelDrag = null
  window.removeEventListener('pointermove', onPanelResize)
  window.removeEventListener('pointerup', stopPanelResize)
}
function resetPanelWidth(): void {
  panelWidth.value = 248
}

let timelineDrag: { y: number; height: number } | null = null
function startTimelineResize(event: PointerEvent): void {
  timelineDrag = { y: event.clientY, height: timelineHeight.value }
  window.addEventListener('pointermove', onTimelineResize)
  window.addEventListener('pointerup', stopTimelineResize)
  event.preventDefault()
}
function onTimelineResize(event: PointerEvent): void {
  if (!timelineDrag) return
  timelineHeight.value = clamp(timelineDrag.height - (event.clientY - timelineDrag.y), 88, 280)
}
function stopTimelineResize(): void {
  timelineDrag = null
  window.removeEventListener('pointermove', onTimelineResize)
  window.removeEventListener('pointerup', stopTimelineResize)
}
function resetTimelineHeight(): void {
  timelineHeight.value = 100
}

/* ---------------------------------------------------------------- 取色 */

const sampling = createSampling({
  getDoc: () => doc.value,
  getComposite: () => (doc.value ? currentComposite(doc.value) : null),
  getTool: () => tool.value,
  setTool,
  setColor: (hex) => {
    color.value = hex
  },
  setSecondaryColor: (hex) => {
    secondaryColor.value = hex
  },
  setRecolorFrom: (hex) => {
    recolorFrom.value = hex
  },
  clearLoupe: () => loupe.clear(),
  notify: showEditorNotice,
  pushUndo,
  invalidate: invalidateComposite,
  markDirty: () => {
    dirty.value = true
  },
  bumpLayer: () => {
    layerRevision.value += 1
  },
  render,
  toHex: rgbaToHex,
})
const {
  matteColor,
  matteTolerance,
  matteGlobal,
  pickingMatte,
  pickTarget,
  pickMatteColorsAuto,
  startPick,
  stopPick,
  applyMatte,
  pickColor,
} = sampling
const selection = shallowRef<Selection | null>(null)
const internalClipboard = shallowRef<{ image: PixelImage; x: number; y: number } | null>(null)
const showGrid = computed(() => store.editorSettings?.showGrid ?? true)
const openMode = computed(() => store.editorSettings?.openMode ?? 'fit')
const hover = ref<{ x: number; y: number } | null>(null)
const layerRevision = ref(0)
const frameRevision = ref(0)
const onion = ref(true)
const timeline = createTimeline({
  getDoc: () => doc.value,
  frameCount: () => frameCount.value,
  bumpFrames: () => {
    frameRevision.value += 1
  },
  invalidate: invalidateComposite,
  markDirty: () => {
    dirty.value = true
  },
  render,
  pushUndo,
})
const {
  playing,
  selectFrame,
  duplicateFrame,
  deleteFrame,
  setFps,
  setFrameDuration,
  setTags,
  stopPlayback,
  togglePlayback,
  layerThumbRef,
} = timeline

/** 原始（未切片）源图像的像素，供图集切片使用。 */
const sourceSheet = shallowRef<PixelImage | null>(null)
const sliceOpen = ref(false)
/** 交给共享切片对话框的素材；它对当前版本切片。 */
const sliceTarget = ref<Asset | null>(null)
const editorNotice = ref('')
let editorNoticeTimer: ReturnType<typeof setTimeout> | null = null
const exportOpen = ref(false)

const undoStack = ref<DocSnapshot[]>([])
const redoStack = ref<DocSnapshot[]>([])

const viewport = ref<HTMLDivElement | null>(null)
const surface = ref<HTMLCanvasElement | null>(null)

let observer: ResizeObserver | null = null
const viewportState = createViewport({
  getDoc: () => doc.value,
  viewport,
  surface,
  openMode: () => openMode.value,
  render,
  scheduleRender,
})
const {
  zoom,
  pan,
  originFor,
  ensureCanvasSize,
  pixelFromEvent,
  autoPanDuringDrag,
  zoomIn,
  zoomOut,
  onWheel,
  fitZoom,
  applyInitialView,
} = viewportState
const compositeCache = new Map<number, PixelImage>()
let thumbStale = true
/** 按住空格会把任意拖动变成平移，与地图编辑器一致。 */
const spaceDown = ref(false)
const canvasCursor = computed(() => {
  if (isPanning.value) return 'grabbing'
  if (spaceDown.value) return 'grab'
  return cursorForTool.value
})

const layerList = computed(() => {
  layerRevision.value
  const current = doc.value
  return current ? [...current.layers].reverse() : []
})
const activeLayerId = computed(() => {
  layerRevision.value
  return doc.value?.activeLayerId ?? ''
})
const layerCount = computed(() => {
  layerRevision.value
  return doc.value?.layers.length ?? 0
})
const frameCount = computed(() => {
  frameRevision.value
  return doc.value?.frameCount ?? 1
})
const frameList = computed(() => {
  frameRevision.value
  return Array.from({ length: frameCount.value }, (_, index) => index)
})
const activeFrame = computed(() => {
  frameRevision.value
  return doc.value?.activeFrame ?? 0
})
const selectionSummary = computed(() => {
  const bounds = selection.value?.bounds
  return bounds ? `${bounds.w} × ${bounds.h} px` : '无选区'
})

function currentColor(): RGBA {
  return hexToRGBA(color.value) ?? { r: 244, g: 244, b: 244, a: 255 }
}

function secondaryRGBA(): RGBA {
  return hexToRGBA(secondaryColor.value) ?? { r: 0, g: 0, b: 0, a: 255 }
}

/** X 键与色板旁的交换按钮：一步换前后景。 */
function swapColors(): void {
  const primary = color.value
  color.value = secondaryColor.value
  secondaryColor.value = primary
}

function setSymmetry(mode: MirrorMode) {
  symmetry.value = mode
}

function setFillTolerance(event: Event) {
  fillTolerance.value = clamp(Math.round(Number((event.target as HTMLInputElement).value) || 0), 0, 255)
}

/** 让每一帧及每个可见预览的合成失效。 */
/**
 * 丢弃发生变化的那一帧的合成。每次像素写入都针对
 * 活动帧，因此其他帧的缓存合成依然有效——多
 * 帧图集在一次笔触后不再重算每一帧的合成。
 */
function invalidateComposite() {
  const d = doc.value
  if (d && compositeCache.has(d.activeFrame)) compositeCache.delete(d.activeFrame)
  invalidateCanvases()
  thumbStale = true
}

/** 某一帧的缓存合成；仅在像素编辑后重建。 */
function frameComposite(d: EditorDoc, frame: number): PixelImage {
  // 单个可见的完全不透明图层本身即是合成：无需复制。
  const visible = d.layers.filter((layer) => layer.visible && layer.opacity > 0)
  if (visible.length === 1 && visible[0].opacity >= 0.999) {
    return visible[0].frames[frame] ?? visible[0].frames[0]
  }
  let composite = compositeCache.get(frame)
  if (!composite) {
    composite = compositeDoc(d, frame)
    compositeCache.set(frame, composite)
  }
  return composite
}

function currentComposite(d: EditorDoc): PixelImage {
  return frameComposite(d, d.activeFrame)
}

function setTool(id: ToolId) {
  tool.value = id
}

/* ----------------------------------------------------------- 生命周期 */

/** 切换页面会卸载编辑器；这些视图状态按素材保存，回来时原样恢复。 */
interface EditorViewState {
  zoom: number
  pan: { x: number; y: number }
  tool: ToolId
  color: string
  secondaryColor?: string
  brushSize: number
  pixelPerfect: boolean
  symmetry: MirrorMode
  shapeFilled: boolean
  onion: boolean
  layerId: string | null
  frame: number
}

const editorViewKey = (id: string) => `editor:${id}`

/** 记住当前素材的缩放、平移与工具，切走再回来时接着用。 */
function saveEditorView(id: string | null | undefined): void {
  const current = doc.value
  if (!id || !current) return
  writeView<EditorViewState>(editorViewKey(id), {
    zoom: zoom.value,
    pan: { x: pan.x, y: pan.y },
    tool: tool.value,
    color: color.value,
    secondaryColor: secondaryColor.value,
    brushSize: brushSize.value,
    pixelPerfect: pixelPerfect.value,
    symmetry: symmetry.value,
    shapeFilled: shapeFilled.value,
    onion: onion.value,
    layerId: current.activeLayerId,
    frame: current.activeFrame,
  })
}

/** 恢复上次的视图；图层与帧号先确认仍然存在。 */
function restoreEditorView(saved: EditorViewState): void {
  const current = doc.value
  if (!current) return
  tool.value = saved.tool
  secondaryColor.value = saved.secondaryColor ?? '#000000'
  color.value = saved.color
  brushSize.value = saved.brushSize
  pixelPerfect.value = saved.pixelPerfect
  symmetry.value = saved.symmetry
  shapeFilled.value = saved.shapeFilled
  onion.value = saved.onion
  if (saved.layerId && current.layers.some((layer) => layer.id === saved.layerId)) {
    selectLayer(saved.layerId)
  }
  if (saved.frame > 0 && saved.frame < current.frameCount) selectFrame(saved.frame)
  viewportState.setView(saved.zoom, saved.pan)
}

async function init() {
  const current = asset.value
  viewportState.resetFit()
  loading.value = true
  loadError.value = ''
  loadWarning.value = ''
  undoStack.value = []
  redoStack.value = []
  selection.value = null
  if (playing.value) stopPlayback()
  if (!store.editorAssetId || !current) {
    loadError.value = '素材不存在，可能已被删除'
    loading.value = false
    return
  }
  const next = createDoc(
    current.dimensions.w || 32,
    current.dimensions.h || 32,
    current.animation?.fps ?? 8,
  )
  doc.value = next
  // 打开版本不是一次编辑；只有绘制才应被视为未保存。
  savedVersion.value = current.currentVersion ?? null
  dirty.value = false

  // 已保存的图集重新打开时保留全部帧、时序与标签。
  const animation = current.animation
  const frameTotal = animation?.frameCount ?? 0
  if (animation && frameTotal > 1) {
    next.fps = Math.max(1, Math.min(60, animation.fps || next.fps))
    next.tags = [...(animation.tags ?? [])]
    ensureFrameSlots(next, frameTotal)
    next.frameDurations =
      animation.frameDurations?.length === frameTotal
        ? [...animation.frameDurations]
        : Array.from({ length: frameTotal }, () => uniformFrameDuration(next.fps))
  }
  if (paletteColors.value.length > 0) {
    color.value = paletteColors.value[paletteColors.value.length - 1]
  }
  const box = viewport.value
  if (box && typeof ResizeObserver !== 'undefined') {
    observer = new ResizeObserver(() => {
      if (!viewportState.isFitted()) applyInitialView()
      render()
    })
    observer.observe(box)
  }
  // 手绘素材没有源图像；它从空白画布开始。
  const markLoaded = () => {
    invalidateComposite()
    layerRevision.value += 1
  }
  const setSourceSheet = (pixels: PixelImage) => {
    sourceSheet.value = cloneImage(pixels)
  }
  let loaded = false
  if (current.source.kind !== 'blank') {
    loaded = await loadSource(current.id, next, setSourceSheet, markLoaded)
  }
  if (next.frameCount > 1) {
    const framesLoaded = await loadAnimationFrames(current.id, next, markLoaded)
    if (framesLoaded > 0) loaded = true
  }
  if (!loaded) {
    loaded = await loadVersionFallback(current, next, setSourceSheet, markLoaded)
  }
  if (!loaded && (current.source.kind !== 'blank' || current.currentVersion)) {
    loadWarning.value = '无法读取素材图片，画布是空的；请检查素材文件是否还在，或在素材详情重新导出一份。'
  }
  // 回到同一素材时沿用上次的缩放与工具，其余情况按打开偏好适配。
  const saved = readView<EditorViewState>(editorViewKey(current.id))
  if (saved) restoreEditorView(saved)
  else applyInitialView()
  render()
  // 布局可能晚一帧才稳定（路由切换）；届时再重绘，
  // 使首屏直接显示画面，而无需用户点击。
  requestAnimationFrame(() => {
    if (!viewportState.isFitted()) applyInitialView()
    render()
  })
  loading.value = false
}

/** 把素材源栅格化为文档尺寸的缓冲（最近邻）。 */
/** 把文档扩展到存储的帧数，且不丢弃已有编辑。 */
/** 把 frames/NNN.png 载入第一层的每一帧。 */
/** 最后的兜底：当前版本图像，其次是缩略图。 */
/* -------------------------------------------------------------- 绘制 */

let renderHandle = 0

/** 把高频指针事件合并为每帧一次绘制。 */
function scheduleRender() {
  if (renderHandle) return
  renderHandle = requestAnimationFrame(() => {
    renderHandle = 0
    render()
  })
}

function render() {
  const sized = ensureCanvasSize()
  const d = doc.value
  if (!sized || !d) return
  const { canvas, cw, ch } = sized
  const ctx = canvas.getContext('2d')
  if (!ctx) return
  const ratio = canvas.width / cw
  ctx.setTransform(ratio, 0, 0, ratio, 0, 0)
  ctx.clearRect(0, 0, cw, ch)

  const z = zoom.value
  const origin = originFor(cw, ch, d, z)
  const dw = d.width * z
  const dh = d.height * z

  // 只绘制文档在屏幕上的部分；1024px 的画布在
  // 高缩放下，否则每帧都要缩放并描边整张图像。
  const viewLeft = Math.max(origin.x, 0)
  const viewTop = Math.max(origin.y, 0)
  const viewRight = Math.min(origin.x + dw, cw)
  const viewBottom = Math.min(origin.y + dh, ch)
  const viewW = viewRight - viewLeft
  const viewH = viewBottom - viewTop
  const onScreen = viewW > 0 && viewH > 0
  const region = {
    x: Math.max(0, Math.floor((viewLeft - origin.x) / z)),
    y: Math.max(0, Math.floor((viewTop - origin.y) / z)),
    w: 0,
    h: 0,
  }
  region.w = Math.min(d.width - region.x, Math.ceil(viewW / z) + 1)
  region.h = Math.min(d.height - region.y, Math.ceil(viewH / z) + 1)

  ctx.save()
  ctx.beginPath()
  ctx.rect(origin.x, origin.y, dw, dh)
  ctx.clip()
  if (onScreen) {
    drawCanvasBacking(ctx, viewLeft, viewTop, viewW, viewH)

    if (onion.value && !playing.value) {
      const previous = d.activeFrame - 1
      const next = d.activeFrame + 1
      if (previous >= 0) {
        paintComposite(
          ctx,
          frameComposite(d, previous),
          origin,
          z,
          0.3,
          'rgba(201,79,79,0.6)',
          region,
        )
      }
      if (next < d.frameCount) {
        paintComposite(
          ctx,
          frameComposite(d, next),
          origin,
          z,
          0.3,
          'rgba(110,198,232,0.6)',
          region,
        )
      }
    }
    paintComposite(ctx, currentComposite(d), origin, z, 1, null, region)

    if (showGrid.value && z >= 6) drawPixelGrid(ctx, origin.x, origin.y, dw, dh, z, cw, ch)
    pointer.renderSelection(ctx, origin, z)
  }
  ctx.restore()

  ctx.strokeStyle = 'rgba(255,255,255,0.18)'
  ctx.lineWidth = 1
  ctx.strokeRect(origin.x - 0.5, origin.y - 0.5, dw + 1, dh + 1)

  const point = hover.value
  if (point && point.x >= 0 && point.y >= 0 && point.x < d.width && point.y < d.height) {
    ctx.strokeStyle = 'rgba(110,198,232,0.9)'
    ctx.lineWidth = 1
    ctx.strokeRect(origin.x + point.x * z - 0.5, origin.y + point.y * z - 0.5, z + 1, z + 1)
  }

  if (thumbStale) {
    thumbStale = false
    timeline.refreshThumbs()
  }
}

/** 拖动进行中，当指针到达
 *  视口边缘时微调视图，使选区与笔触能延伸到可见区域之外
 *  而无需松开鼠标。 */
function pushUndo() {
  const d = doc.value
  if (!d) return
  undoStack.value.push(snapshotDoc(d))
  if (undoStack.value.length > MAX_HISTORY) undoStack.value.shift()
  redoStack.value = []
}

/** 为每个对称位置创建一个高亮笔触累加器。 */

/* ------------------------------------------------------------ 取色放大镜 */
const loupeCanvas = ref<HTMLCanvasElement | null>(null)
const loupe = createLoupe({
  canvas: loupeCanvas,
  docSize: () => (doc.value ? { width: doc.value.width, height: doc.value.height } : null),
  viewport: () => viewport.value,
  visible: () => Boolean(pickTarget.value),
  composite: () => (doc.value ? currentComposite(doc.value) : null),
  toHex: rgbaToHex,
})
const loupeState = loupe.state

const pointer = createPointer({
  getDoc: () => doc.value,
  getTool: () => tool.value,
  getColor: currentColor,
  getSecondaryColor: secondaryRGBA,
  getBrushSize: () => brushSize.value,
  getPixelPerfect: () => pixelPerfect.value,
  getShapeFilled: () => shapeFilled.value,
  getFillTolerance: () => fillTolerance.value,
  getFillContiguous: () => fillContiguous.value,
  getSymmetry: () => symmetry.value,
  getSelection: () => selection.value,
  setSelection: (value) => {
    selection.value = value
  },
  isSpaceDown: () => spaceDown.value,
  isSampling: () => Boolean(pickTarget.value),
  isPlaying: () => playing.value,
  stopPlayback,
  pickColor,
  updateLoupe: (event, point) => loupe.update(event, point),
  clearLoupe: () => loupe.clear(),
  setHover: (point) => {
    hover.value = point
  },
  pixelFromEvent,
  autoPanDuringDrag,
  panBy: (dx, dy) => {
    pan.x += dx
    pan.y += dy
  },
  pushUndo,
  invalidate: invalidateComposite,
  markDirty: () => {
    dirty.value = true
  },
  render,
  scheduleRender,
})
const { isPanning, onPointerDown, onPointerMove, endStroke, onPointerLeave, releaseRight } = pointer

/** 帧×图层矩阵：一次点击同时切换图层与帧。 */
function selectCell(layerId: string, frame: number): void {
  const current = doc.value
  if (!current) return
  if (frame < 0 || frame >= current.frameCount) return
  if (playing.value) stopPlayback()
  current.activeLayerId = layerId
  current.activeFrame = frame
  layerRevision.value += 1
  frameRevision.value += 1
  render()
}

/* ----------------------------------------------------------------- 视图 */

/** 应用保存的打开视图：适配窗口或显示 100%。 */
/* -------------------------------------------------------------- 历史 */

function undo() {
  const d = doc.value
  const previous = undoStack.value.pop()
  if (!d || !previous) return
  redoStack.value.push(snapshotDoc(d))
  restoreDoc(d, previous)
  selection.value = null
  invalidateComposite()
  layerRevision.value += 1
  frameRevision.value += 1
  dirty.value = true
  render()
}

function redo() {
  const d = doc.value
  const next = redoStack.value.pop()
  if (!d || !next) return
  undoStack.value.push(snapshotDoc(d))
  restoreDoc(d, next)
  selection.value = null
  invalidateComposite()
  layerRevision.value += 1
  frameRevision.value += 1
  dirty.value = true
  render()
}

/* ------------------------------------------------------------- 选区 */

function selectAllPixels() {
  const d = doc.value
  if (!d) return
  selection.value = selectAll(d.width, d.height)
  render()
}

function deselect() {
  if (!selection.value) return
  selection.value = null
  render()
}

function invertSelected() {
  if (!selection.value) return
  selection.value = invertSelection(selection.value)
  render()
}

/** 把选区（或整个活动图层）复制到内存与系统。 */
function copySelection(): boolean {
  const d = doc.value
  if (!d) return false
  const image = activeLayerImage(d)
  const lifted = extractSelection(image, selection.value)
  const clip = lifted
    ? { image: lifted.image, x: lifted.x, y: lifted.y }
    : { image: cloneImage(image), x: 0, y: 0 }
  internalClipboard.value = clip
  void writeImageToClipboard(clip.image)
  return true
}

function cutSelection() {
  const d = doc.value
  if (!d || !selection.value?.bounds) return
  const layer = activeLayer(d)
  if (!layer.visible || layer.opacity <= 0) return
  if (!copySelection()) return
  pushUndo()
  clearSelection(activeLayerImage(d), selection.value)
  invalidateComposite()
  dirty.value = true
  render()
}

function deleteSelectionContents() {
  const d = doc.value
  if (!d || !selection.value?.bounds) return
  const layer = activeLayer(d)
  if (!layer.visible || layer.opacity <= 0) return
  pushUndo()
  clearSelection(activeLayerImage(d), selection.value)
  invalidateComposite()
  dirty.value = true
  render()
}

function pastePixels(image: PixelImage, x: number, y: number) {
  const d = doc.value
  if (!d) return
  const layer = activeLayer(d)
  if (!layer.visible) return
  pushUndo()
  const target = activeLayerImage(d)
  pasteImage(target, image, x, y)
  selection.value = selectionFromAlpha(image, x, y, d.width, d.height)
  invalidateComposite()
  dirty.value = true
  render()
}

/** 把图像居中粘贴到画布上，用于系统剪贴板粘贴。 */
function pasteCentered(image: PixelImage) {
  const d = doc.value
  if (!d) return
  pastePixels(image, Math.floor((d.width - image.width) / 2), Math.floor((d.height - image.height) / 2))
}

function pasteFromInternal() {
  const clip = internalClipboard.value
  if (!clip) return
  pastePixels(clip.image, clip.x, clip.y)
}

/** 把每个与所选来源颜色相同的像素换成当前颜色。 */
function applyRecolor() {
  const d = doc.value
  const from = hexToRGBA(recolorFrom.value)
  if (!d || !from) return
  const layer = activeLayer(d)
  if (!layer.visible || layer.opacity <= 0) return
  const image = activeLayerImage(d)
  // 色板替换是精确的：一个像素要么是该颜色，要么不是。
  const tolerance = 0
  let matches = 0
  for (let y = 0; y < image.height && matches === 0; y += 1) {
    for (let x = 0; x < image.width; x += 1) {
      if (selection.value && !selection.value.mask[y * selection.value.width + x]) continue
      if (colorMatches(pixelAt(image, x, y), from, tolerance)) {
        matches += 1
        break
      }
    }
  }
  if (matches === 0) {
    showEditorNotice('没有匹配的像素；原色可先用吸管从画布上取')
    return
  }
  pushUndo()
  const replaced = replaceColor(image, from, currentColor(), tolerance, selection.value)
  showEditorNotice(`替换了 ${replaced} 个像素`)
  invalidateComposite()
  dirty.value = true
  render()
}

/* --------------------------------------------------------------- 图层 */

const layers = createLayers({
  getDoc: () => doc.value,
  bumpLayers: () => {
    layerRevision.value += 1
  },
  invalidate: invalidateComposite,
  markDirty: () => {
    dirty.value = true
  },
  render,
  pushUndo,
})
const {
  renamingLayerId,
  draggingLayerId,
  dropLayerId,
  layerDragEnabled,
  selectLayer,
  canMergeDown,
  onLayerMouseDown,
  onLayerDragStart,
  onLayerDragOver,
  resetLayerDrag,
  onLayerDrop,
  moveActiveLayer,
  duplicateActiveLayer,
  mergeActiveDown,
  commitRename,
  addLayer,
  removeLayer,
  toggleVisible,
  setOpacity,
} = layers
/* ---------------------------------------------------------------- 帧 */

function toggleOnion() {
  onion.value = !onion.value
  render()
}

/* ---------------------------------------------------------------- 图集 */

/**
 * 交给切片对话框的像素。在对话框打开时捕获，而不是作为
 * 计算属性：文档是一个原地修改的 shallowRef，因此计算属性
 * 会在页面加载时只求值一次（为空），且永远不会刷新。
 */
const sliceSource = ref<PixelImage | null>(null)

/** 画笔类工具才有笔刷尺寸 / 对称这些选项。 */
const brushTool = computed(() =>
  ['pencil', 'eraser', 'line', 'rect', 'ellipse'].includes(tool.value),
)
/** 油漆桶和魔棒才用容差与邻近。 */
const fillTool = computed(() => tool.value === 'bucket' || tool.value === 'wand')

/** 矩形 / 椭圆才有「填充」这回事。 */
const shapeTool = computed(() => tool.value === 'rect' || tool.value === 'ellipse')
/** 像素完美只作用于 1px 画笔手绘。 */
const perfectTool = computed(() => tool.value === 'pencil' && brushSize.value === 1)

function openSlice() {
  const d = doc.value
  if (!asset.value || !d) return
  sliceSource.value = compositeDoc(d, d.activeFrame)
  sliceTarget.value = asset.value
  sliceOpen.value = true
}

/**
 * 切片是文档编辑，而非保存：帧替换画布、保持
 * 可撤销，且只在用户保存版本时才写入素材。
 */
function onSliceApplied(result: SliceResult) {
  const d = doc.value
  if (!d) return
  pushUndo()
  applySlices(d, result.frames)
  if (result.kind === 'sheet') {
    d.fps = result.fps
    d.frameDurations = Array.from({ length: result.frames.length }, () =>
      uniformFrameDuration(result.fps),
    )
  }
  selection.value = null
  invalidateComposite()
  layerRevision.value += 1
  frameRevision.value += 1
  dirty.value = true
  fitZoom()
  render()
  showEditorNotice(
    result.kind === 'tileset'
      ? `已切分为 ${result.frames[0]?.width ?? 0}×${result.frames[0]?.height ?? 0} 图集，尚未保存；点「保存版本」写入，Ctrl+Z 可撤销`
      : `已切分为 ${result.frames.length} 帧，尚未保存；点「保存动画」写入，Ctrl+Z 可撤销`,
  )
}

function showEditorNotice(text: string) {
  editorNotice.value = text
  if (editorNoticeTimer) clearTimeout(editorNoticeTimer)
  editorNoticeTimer = setTimeout(() => {
    if (editorNotice.value === text) editorNotice.value = ''
  }, 6000)
}

function openExport() {
  exportOpen.value = true
}

/* ----------------------------------------------------------------- 保存 */

function compositeCanvas(d: EditorDoc): HTMLCanvasElement | null {
  return imageCanvas(compositeDoc(d))
}

async function save() {
  const d = doc.value
  const id = store.editorAssetId
  if (!d || !id || saving.value) return
  // 多帧文档只能存为图集，因此一个按钮就够了：
  // 它改走图集对话框，而不是丢掉除
  // 第一帧之外的所有帧。
  if (d.frameCount > 1) {
    openExport()
    return
  }
  if (playing.value) stopPlayback()
  const canvas = compositeCanvas(d)
  if (!canvas) {
    store.setError(new Error('无法导出画布'))
    return
  }
  let dataURL = ''
  try {
    dataURL = canvas.toDataURL('image/png')
  } catch (raw) {
    store.setError(raw)
    return
  }
  saving.value = true
  const saved = await store.saveAssetVersion(id, dataURL)
  saving.value = false
  if (saved) {
    dirty.value = false
    savedVersion.value = saved.currentVersion ?? null
  }
}

async function exportSheet(columns: number) {
  const d = doc.value
  const id = store.editorAssetId
  if (!d || !id || saving.value) return
  if (playing.value) stopPlayback()
  const count = clamp(Math.round(columns) || d.frameCount, 1, d.frameCount)
  const frames: PixelImage[] = []
  for (let index = 0; index < d.frameCount; index += 1) frames.push(frameComposite(d, index))
  const sheet = composeSheet(frames, columns)
  if (!sheet) return
  const canvas = imageCanvas(sheet)
  if (!canvas) {
    store.setError(new Error('无法导出精灵表'))
    return
  }
  let dataURL = ''
  try {
    dataURL = canvas.toDataURL('image/png')
  } catch (raw) {
    store.setError(raw)
    return
  }
  const info = sheetInfoFor(
    d.width,
    d.height,
    d.frameCount,
    count,
    d.fps,
    true,
    0,
    0,
    d.frameDurations,
    d.tags,
  )
  saving.value = true
  const saved = await store.saveAssetSheet(id, dataURL, info)
  saving.value = false
  if (saved) {
    dirty.value = false
    savedVersion.value = saved.currentVersion ?? null
    exportOpen.value = false
  }
}

async function goBack() {
  stopPlayback()
  if (dirty.value) {
    const ok = await confirmDialog({
      title: '离开像素编辑器',
      message: '当前画布有未保存的修改。离开后这些修改会丢失，已保存的版本不受影响。',
      confirmText: '放弃修改',
      tone: 'danger',
    })
    if (!ok) return
  }
  store.closeEditor()
}

/* ------------------------------------------------------------- 键盘 */

const keyboard = createKeyboard({
  modalsOpen: () => sliceOpen.value || exportOpen.value || shortcutsOpen.value,
  isSpaceDown: () => spaceDown.value,
  setSpaceDown: (value) => {
    spaceDown.value = value
  },
  isSampling: () => Boolean(pickTarget.value),
  stopPick,
  hasDrag: () => pointer.hasDrag(),
  hasSelection: () => Boolean(selection.value),
  hasSelectionBounds: () => Boolean(selection.value?.bounds),
  cancelInteraction: () => pointer.cancelInteraction(),
  clearSelection: () => {
    selection.value = null
  },
  releaseRight,
  render,
  goBack,
  save,
  undo,
  redo,
  moveActiveLayer: (delta) => moveActiveLayer(activeLayerId.value, delta),
  selectAllPixels,
  deselect,
  copySelection,
  cutSelection,
  hasInternalClipboard: () => Boolean(internalClipboard.value),
  pasteInternal: pasteFromInternal,
  deleteSelectionContents,
  togglePlayback,
  selectFrame,
  activeFrame: () => activeFrame.value,
  setTool,
  brushSize: () => brushSize.value,
  setBrushSize: (value) => {
    brushSize.value = value
  },
  shortcuts: () => shortcutMap.value,
  swapColors,
  togglePixelPerfect: () => {
    pixelPerfect.value = !pixelPerfect.value
  },
  toggleOnion,
  zoomIn,
  zoomOut,
  fitZoom,
  pasteCentered,
})
const { onKeyDown, onKeyUp, onWindowBlur, onWindowPaste } = keyboard
// 在设置中切换网格会立即重绘画布。
watch(
  () => store.editorSettings?.showGrid,
  () => render(),
)

onMounted(async () => {
  window.addEventListener('keydown', onKeyDown)
  window.addEventListener('keyup', onKeyUp)
  window.addEventListener('blur', onWindowBlur)
  window.addEventListener('paste', onWindowPaste)
  // 从侧边栏切走或关闭项目时，未保存的画布同样要先确认。
  store.setLeaveGuard(async () => {
    if (!dirty.value) return true
    return confirmDialog({
      title: '离开像素编辑器',
      message: '当前画布有未保存的修改。离开后这些修改会丢失，已保存的版本不受影响。',
      confirmText: '放弃修改',
      tone: 'danger',
    })
  })
  if (!store.editorSettings) await store.loadEditorSettings()
  await nextTick()
  await init()
})

// 编辑器保持挂载时切换素材，必须加载新的素材。
watch(
  () => store.editorAssetId,
  (id, previous) => {
    if (id && id !== previous) {
      saveEditorView(previous)
      void init()
    }
  },
)

/** 把快捷键写回应用级编辑器偏好；面板宽度等仍只保存在本次会话。 */
async function saveShortcuts(next: ShortcutMap): Promise<void> {
  const current = store.editorSettings ?? { showGrid: true, openMode: 'fit' as const }
  const saved = await store.saveEditorSettings({ ...current, shortcuts: next })
  if (!saved) return
  shortcutMap.value = resolveShortcuts(saved.shortcuts)
  showEditorNotice('快捷键已保存')
}

onBeforeUnmount(() => {
  saveEditorView(store.editorAssetId)
  store.setLeaveGuard(null)
  stopPanelResize()
  stopTimelineResize()
  window.removeEventListener('keydown', onKeyDown)
  window.removeEventListener('keyup', onKeyUp)
  window.removeEventListener('blur', onWindowBlur)
  window.removeEventListener('paste', onWindowPaste)
  observer?.disconnect()
  observer = null
  if (renderHandle) {
    cancelAnimationFrame(renderHandle)
    renderHandle = 0
  }
  timeline.dispose()
})
</script>

<template>
<EditorSelectionBar
    :selection-summary="selectionSummary"
    :can-deselect="Boolean(selection)"
    :can-invert="Boolean(selection?.bounds)"
    :can-cut-copy-delete="Boolean(selection?.bounds)"
    :can-paste="Boolean(internalClipboard)"
    @select-all="selectAllPixels()"
    @deselect="deselect()"
    @invert="invertSelected()"
    @cut="cutSelection()"
    @copy="copySelection()"
    @paste="pasteFromInternal()"
    @delete="deleteSelectionContents()"
  />

  <div class="flex h-full min-h-0 flex-col bg-canvas">
    <EditorHeader
      :name="asset?.name ?? '像素编辑器'"
      :width="doc?.width ?? 0"
      :height="doc?.height ?? 0"
      :layer-count="layerCount"
      :frame-count="frameCount"
      :dirty="dirty"
      :saving="saving"
      :saved-version="savedVersion"
      :can-undo="undoStack.length > 0"
      :can-redo="redoStack.length > 0"
      :zoom="zoom"
      :brush-size="brushSize"
      :pixel-perfect="pixelPerfect"
      :perfect-tool="perfectTool"
      @update:brush-size="brushSize = $event"
      @update:pixel-perfect="pixelPerfect = $event"
      @back="goBack()"
      @undo="undo()"
      @redo="redo()"
      @zoom-out="zoomOut()"
      @zoom-in="zoomIn()"
      @fit="fitZoom()"
      @slice="openSlice()"
      @save="save()"
      @shortcuts="shortcutsOpen = true"
    />

    <div class="flex min-h-0 flex-1">
      <EditorToolbar
        :tool="tool"
        :flat="toolsFlat"
        @set-tool="setTool"
        @toggle-flat="toolsFlat = !toolsFlat"
      />

      <div class="relative min-w-0 flex-1">
        <div ref="viewport" class="absolute inset-0 overflow-hidden bg-[#151a23]">
          <canvas
            ref="surface"
            class="block h-full w-full touch-none"
            :style="{ cursor: canvasCursor }"
            :title="`${TOOLS.find((item) => item.id === tool)?.label ?? ''}工具`"
            @pointerdown="onPointerDown"
            @pointermove="onPointerMove"
            @pointerup="endStroke"
            @pointercancel="endStroke"
            @pointerleave="onPointerLeave"
            @wheel.prevent="onWheel"
            @contextmenu.prevent
          />
          <button
            v-if="panelCollapsed"
            type="button"
            class="pb-icon-btn absolute top-2 right-2 z-30"
            title="展开属性面板"
            @click="panelCollapsed = false"
          >
            <PanelRightOpen :size="14" />
          </button>
        </div>

        <div
          v-if="loupeState"
          class="pointer-events-none absolute z-40 rounded-lg border border-line bg-panel p-1 shadow-xl"
          :style="{ left: `${loupeState.left}px`, top: `${loupeState.top}px` }"
        >
          <div class="relative">
            <canvas
              ref="loupeCanvas"
              class="block rounded"
              :style="{
                width: `${LOUPE_SIZE}px`,
                height: `${LOUPE_SIZE}px`,
              }"
            />
            <span
              class="absolute border border-white/90 shadow-[0_0_0_1px_rgba(0,0,0,0.55)]"
              :style="{
                left: `${Math.floor(LOUPE_PIXELS / 2) * LOUPE_ZOOM}px`,
                top: `${Math.floor(LOUPE_PIXELS / 2) * LOUPE_ZOOM}px`,
                width: `${LOUPE_ZOOM}px`,
                height: `${LOUPE_ZOOM}px`,
              }"
            />
          </div>
          <div class="mt-1 flex items-center justify-center gap-1 font-mono text-[10px] text-ink">
            <span class="size-2.5 rounded-sm border border-black/40" :style="{ background: loupeState.hex }" />
            {{ loupeState.hex }}
          </div>
        </div>
        <div
          v-if="loading"
          class="absolute inset-0 flex items-center justify-center bg-canvas/70 text-xs text-muted"
        >
          正在载入素材…
        </div>
        <div
          v-else-if="loadError"
          class="absolute inset-0 flex flex-col items-center justify-center gap-2 bg-canvas/80 text-xs text-muted"
        >
          <span class="text-ink">{{ loadError }}</span>
          <button type="button" class="pb-btn h-8 py-1 text-xs" @click="goBack()">返回素材库</button>
        </div>
        <p
          v-else-if="loadWarning"
          class="pointer-events-none absolute inset-x-0 top-2 mx-auto w-fit max-w-[90%] rounded-lg border border-amber/30 bg-amber/15 px-3 py-1.5 text-[11px] text-amber"
        >
          {{ loadWarning }}
        </p>
      </div>

      <div
        class="w-1.5 shrink-0 cursor-col-resize transition-colors hover:bg-accent/30"
        title="拖动调整属性面板宽度，双击复位"
        @pointerdown="startPanelResize"
        @dblclick="resetPanelWidth"
      />
      <aside
        v-if="!panelCollapsed"
        class="flex shrink-0 flex-col border-l border-line bg-panel/50"
        :style="{ width: `${panelWidth}px` }"
      >
        <div class="flex h-9 shrink-0 items-center gap-2 border-b border-line px-2">
          <div class="pb-segmented" role="tablist" aria-label="属性面板分页">
            <button
              v-for="tab in PANEL_TABS"
              :key="tab.id"
              type="button"
              role="tab"
              class="pb-segmented-item"
              :class="panelTab === tab.id ? '!bg-accent/15 !text-accent' : ''"
              :aria-selected="panelTab === tab.id"
              @click="panelTab = tab.id"
            >
              {{ tab.label }}
            </button>
          </div>
          <button
            type="button"
            class="pb-icon-btn ml-auto size-6"
            title="收起属性面板"
            @click="panelCollapsed = true"
          >
            <PanelRightClose :size="13" />
          </button>
        </div>

        <div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-3">
          <EditorColorSection
            v-if="panelTab === 'color'"
            :color="color"
            :secondary-color="secondaryColor"
            :palette-colors="paletteColors"
            @update:color="color = $event"
            @update:secondary="secondaryColor = $event"
            @swap="swapColors()"
            @pick="startPick('brush')"
          />

          <template v-else-if="panelTab === 'tool'">
            <EditorBrushSection
              v-if="brushTool"
              :brush-size="brushSize"
              :shape-filled="shapeFilled"
              :shape-tool="shapeTool"
              :pixel-perfect="pixelPerfect"
              :perfect-tool="perfectTool"
              :symmetry="symmetry"
              @update:brush-size="brushSize = $event"
              @update:shape-filled="shapeFilled = $event"
              @update:pixel-perfect="pixelPerfect = $event"
              @set-symmetry="setSymmetry"
            />
            <EditorFillSection
              :color="color"
              :recolor-from="recolorFrom"
              :fill-tool="fillTool"
              :fill-tolerance="fillTolerance"
              :fill-contiguous="fillContiguous"
              @update:recolor="recolorFrom = $event"
              @tolerance="setFillTolerance"
              @toggle-contiguous="fillContiguous = !fillContiguous"
              @apply-recolor="applyRecolor()"
              @pick="startPick('recolor')"
            />
          </template>

          <EditorMatteSection
            v-else
            :matte-color="matteColor"
            :matte-tolerance="matteTolerance"
            :matte-global="matteGlobal"
            :picking-matte="pickingMatte"
            @update:matte-color="matteColor = $event"
            @update:matte-tolerance="matteTolerance = $event"
            @update:matte-global="matteGlobal = $event"
            @auto-pick="pickMatteColorsAuto()"
            @start-pick="startPick('matte')"
            @apply-matte="applyMatte()"
          />
        </div>

        <EditorLayersPanel
          :layer-list="layerList"
          :active-layer-id="activeLayerId"
          :layer-count="layerCount"
          :renaming-layer-id="renamingLayerId"
          :dragging-layer-id="draggingLayerId"
          :drop-layer-id="dropLayerId"
          :layer-drag-enabled="layerDragEnabled"
          :can-merge-down="canMergeDown(activeLayerId)"
          @add="addLayer()"
          @select="selectLayer"
          @toggle-visible="toggleVisible"
          @rename-start="renamingLayerId = $event"
          @rename-commit="commitRename"
          @rename-cancel="renamingLayerId = null"
          @duplicate="duplicateActiveLayer"
          @merge-down="mergeActiveDown"
          @remove="removeLayer"
          @mousedown="onLayerMouseDown"
          @drag-start="onLayerDragStart"
          @drag-over="onLayerDragOver"
          @drop="onLayerDrop"
          @drag-end="resetLayerDrag"
          @set-opacity="setOpacity"
        />
      </aside>
    </div>

    <div
      class="h-1.5 shrink-0 cursor-row-resize transition-colors hover:bg-accent/30"
      title="拖动调整时间轴高度，双击复位"
      @pointerdown="startTimelineResize"
      @dblclick="resetTimelineHeight"
    />

    <EditorTimeline
      :height="timelineHeight"
      :doc="doc"
      :frame-count="frameCount"
      :active-frame="activeFrame"
      :frame-list="frameList"
      :onion="onion"
      :playing="playing"
      :layer-list="layerList"
      :active-layer-id="activeLayerId"
      :layer-thumb-ref="layerThumbRef"
      @toggle-playback="togglePlayback()"
      @set-fps="setFps"
      @set-frame-duration="setFrameDuration"
      @toggle-onion="toggleOnion()"
      @duplicate-frame="duplicateFrame()"
      @delete-frame="deleteFrame()"
      @select-frame="selectFrame"
      @select-cell="selectCell"
      @toggle-layer-visible="toggleVisible"
    />

    <EditorFooter
      :hover="hover"
      :tool="tool"
      :zoom="zoom"
      :width="doc?.width ?? 0"
      :height="doc?.height ?? 0"
    />

    <SheetSliceDialog
      v-model:open="sliceOpen"
      :asset="sliceTarget"
      :source="sliceSource"
      @applied="onSliceApplied"
    />

    <EditorExportDialog
      :open="exportOpen"
      :doc="doc"
      :saving="saving"
      @update:open="exportOpen = $event"
      @save="exportSheet"
      @set-tags="setTags"
    />

    <EditorShortcutsDialog
      v-model:open="shortcutsOpen"
      :shortcuts="shortcutMap"
      @save="saveShortcuts"
    />

    <div
      v-if="pickTarget"
      class="pointer-events-none fixed bottom-24 left-1/2 z-50 -translate-x-1/2 rounded-lg border border-accent/50 bg-accent/15 px-3 py-1.5 text-[11px] text-accent shadow-xl"
    >
      取色中：点画布上的颜色，Esc 取消
    </div>

    <div
      v-if="editorNotice"
      class="pointer-events-none fixed bottom-24 left-1/2 z-50 -translate-x-1/2 rounded-lg border border-line bg-panel-2 px-3 py-1.5 text-[11px] text-ink shadow-xl"
    >
      {{ editorNotice }}
    </div>
  </div>
</template>

