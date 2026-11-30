<script setup lang="ts">
import {
  Download,
  Eraser,
  Eye,
  EyeOff,
  Grid3x3,
  Layers,
  Map as MapIcon,
  Maximize2,
  MousePointer2,
  Paintbrush,
  PaintBucket,
  PanelLeftClose,
  PanelLeftOpen,
  PanelRightClose,
  PanelRightOpen,
  Pipette,
  Play,
  Plus,
  ArrowUp,
  ArrowDown,
  Redo2,
  Save,
  Settings2,
  Shield,
  Sparkles,
  Square,
  Trash2,
  Undo2,
  X,
  ZoomIn,
  ZoomOut,
} from 'lucide-vue-next'
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import type { Component } from 'vue'
import type {
  AIProviderId,
  AssetExportResult,
  GameMap,
  MapExportFormat,
  MapLayer,
  MapLayerType,
  MapOutpaintPreview,
  MapObject,
  MapObjectKind,
} from '../domain/types'
import { platform } from '../platform'
import { projectStyleNegative } from '../lib/promptGlossary'
import { useAppStore } from '../stores/app'
import { useMapStitchStore } from '../stores/mapStitch'
import MapStitchWorkspace from '../components/MapStitchWorkspace.vue'
import { modalStackSize } from '../lib/modalStack'
import { confirmDialog, promptDialog } from '../lib/dialogs'
import { readView, writeView } from '../lib/viewState'
import { clamp } from '../lib/utils'
import MapCanvas from '../maps/MapCanvas.vue'
import { buildOutpaintFrames, mapRenderSizeProblem, readOutpaintPNG, renderMapPixels } from '../maps/outpaint'
import { mapSnapshotKey } from '../maps/sourceSnapshot'
import TilePicker from '../maps/TilePicker.vue'
import MapTilesetDialog from '../components/MapTilesetDialog.vue'
import AppModal from '../components/AppModal.vue'
import OutpaintMaskEditor from '../components/OutpaintMaskEditor.vue'
import ViewFitIcon from '../components/ViewFitIcon.vue'
import ZoomControls from '../components/ZoomControls.vue'
import { EDIT_TOOLS, VIEW_KEYS } from '../lib/editingTools'
import {
  addObject,
  createMap,
  createObject,
  applyHeightDelta,
  clearTileCells,
  dropDanglingTiles,
  effectiveOrientation,
  heightAt,
  autotileCount,
  eraseCells,
  fillNewTerrain,
  findLayer,
  floodCells,
  floodCollisionCells,
  LAYER_PRESETS,
  mirrorCells,
  sameTileCells,
  OBJECT_KIND_LABELS,
  objectDepth,
  paintStamp,
  removeTilesetFromMap,
  removeObject,
  setCollision,
  tileAt,
  tilesetFromAsset,
  TILE_SIZE_OPTIONS,
  updateObject,
  type Cell,
  type MapTool,
  type SymmetryAxis,
  type TileStamp,
} from '../maps/model'

const store = useAppStore()
const stitch = useMapStitchStore()
const stitchOpen = ref(false)
const canvasRef = ref<InstanceType<typeof MapCanvas> | null>(null)

/** 切换页面会卸载本页；这些视图状态按地图保存，回来时原样恢复。 */
interface MapViewState {
  camera: { x: number; y: number; zoom: number }
  showGrid: boolean
  tool: MapTool
  brushSize: number
  symmetry: SymmetryAxis
  pixelPerfect: boolean
  rectFill: boolean
  activeLayerId: string
  tilesetIndex: number
  stamp: TileStamp
}

const mapViewKey = (id: string) => `map:${id}`
/** 上次打开的是哪张地图：回来时继续画这张，而不是列表里的第一张。 */
const LAST_MAP_KEY = 'map:last'

const map = ref<GameMap | null>(null)
/** 等距地图暂不支持 AI 扩边与拼接；入口禁用并说明。 */
const isIsometric = computed(() => map.value?.orientation === 'isometric')
const loading = ref(false)
const mapError = ref('')
const activeLayerId = ref('ground')
const tool = ref<MapTool>('brush')
const symmetry = ref<SymmetryAxis>('none')
const pixelPerfect = ref(false)
const rectFill = ref(true)
const SYMMETRY_OPTIONS: Array<{ id: SymmetryAxis; label: string }> = [
  { id: 'none', label: '关' },
  { id: 'h', label: '左右' },
  { id: 'v', label: '上下' },
  { id: 'both', label: '双轴' },
]
const tileStamp = ref<TileStamp>({ set: 0, tile: 0, width: 1, height: 1, tiles: [0] })
/** 当前瓦片（选区左上角），画布与图集选择器都读它。 */
const tileSel = computed(() => ({ set: tileStamp.value.set, tile: tileStamp.value.tile }))
/** 画笔粗细（格）；选多瓦片选区时由选区尺寸接管。 */
const brushSize = ref(1)
const BRUSH_SIZES = [1, 2, 3, 4, 6, 8]
/** 像素编辑用滑杆调笔刷；这里把 1/2/3/4/6/8 映射成档位，保持同一手感。 */
const brushSizeIndex = computed(() => {
  const index = BRUSH_SIZES.indexOf(brushSize.value)
  return index < 0 ? 0 : index
})
function setBrushSizeFromSlider(event: Event) {
  const index = Math.max(
    0,
    Math.min(BRUSH_SIZES.length - 1, Number((event.target as HTMLInputElement).value) || 0),
  )
  brushSize.value = BRUSH_SIZES[index] ?? 1
}
/** 选区不止一格时，画笔按整片落笔。 */
const stampIsMulti = computed(() => tileStamp.value.width * tileStamp.value.height > 1)
/** 选中单个瓦片；切图集、拾色和新增图集都会把选区收回一格。 */
function selectTile(set: number, tile: number) {
  tileStamp.value = { set, tile, width: 1, height: 1, tiles: [tile] }
}
const tilesetIndex = ref(0)
const objectKind = ref<MapObjectKind>('npc')
const selectedObjectId = ref<string | null>(null)
const showGrid = ref(true)
const previewing = ref(false)
const zoom = ref(1)
const cursorCell = ref<Cell | null>(null)
const images = ref<ReadonlyMap<string, CanvasImageSource>>(new Map())
const saving = ref<'idle' | 'pending' | 'saved' | 'error'>('idle')
const lastSaved = ref('')
/** 地图改动只就地留在内存里，直到用户保存、导出或离开前确认。 */
const dirty = ref(false)
let editRev = 0
const exportResult = ref<AssetExportResult | null>(null)
const exportFormat = ref<MapExportFormat>('tiled')

const undoCount = ref(0)
const redoCount = ref(0)
const undoStack: string[] = []
const redoStack: string[] = []

const newMapOpen = ref(false)
const newName = ref('新地图')
const newWidth = ref(40)
const newHeight = ref(30)
const newTileSize = ref(32)
const newOrientation = ref<'orthogonal' | 'isometric'>('orthogonal')

const newLayerType = ref<MapLayerType>('decoration')

/** 右侧属性栏分页：与像素编辑属性面板同一套分段控件。 */
const INSPECTOR_TABS = [
  { id: 'layers', label: '图层' },
  { id: 'draw', label: '绘制' },
  { id: 'map', label: '地图' },
] as const
type InspectorTab = (typeof INSPECTOR_TABS)[number]['id']
const inspectorTab = ref<InspectorTab>('layers')

/** 左侧地图列表点标题即可收缩，和右侧属性栏一样记忆在本次会话。 */
const listOpen = ref(readView<boolean>('map:listOpen') ?? true)
watch(listOpen, () => writeView('map:listOpen', listOpen.value))

/** 右侧属性栏可调宽、可收起，和像素编辑器保持同一套操作。 */
const inspectorWidth = ref(clamp(readView<number>('map:inspectorWidth') ?? 288, 240, 440))
const inspectorOpen = ref(readView<boolean>('map:inspectorOpen') ?? true)
watch([inspectorWidth, inspectorOpen], () => {
  writeView('map:inspectorWidth', inspectorWidth.value)
  writeView('map:inspectorOpen', inspectorOpen.value)
})

let inspectorDrag: { x: number; width: number } | null = null
function startInspectorResize(event: PointerEvent): void {
  inspectorDrag = { x: event.clientX, width: inspectorWidth.value }
  window.addEventListener('pointermove', onInspectorResize)
  window.addEventListener('pointerup', stopInspectorResize)
  event.preventDefault()
}
function onInspectorResize(event: PointerEvent): void {
  if (!inspectorDrag) return
  inspectorWidth.value = clamp(inspectorDrag.width - (event.clientX - inspectorDrag.x), 240, 440)
}
function stopInspectorResize(): void {
  inspectorDrag = null
  window.removeEventListener('pointermove', onInspectorResize)
  window.removeEventListener('pointerup', stopInspectorResize)
}
function resetInspectorWidth(): void {
  inspectorWidth.value = 288
}

const expandEdges = reactive({ top: 0, right: 0, bottom: 0, left: 0 })
const extendTerrain = ref(true)
const expanding = ref(false)
const expandNotice = ref('')
const expandTone = ref<'ok' | 'error'>('ok')
/** 直接 AI 扩绘所使用的提供方；云端提供方会计费。 */
const outpaintProvider = ref<AIProviderId>('comfyui')
const outpaintProviderTouched = ref(false)

watch(
  () => store.aiSettings,
  (settings) => {
    if (settings && !outpaintProviderTouched.value) outpaintProvider.value = settings.defaultProvider
  },
  { immediate: true },
)

function setExpandNotice(text: string, tone: 'ok' | 'error' = 'ok') {
  expandNotice.value = text
  expandTone.value = tone
}
const EXPAND_SIDES = [
  { key: 'top', label: '上' },
  { key: 'right', label: '右' },
  { key: 'bottom', label: '下' },
  { key: 'left', label: '左' },
] as const

const expandPreview = computed(() => {
  const width = map.value?.width ?? 0
  const height = map.value?.height ?? 0
  return {
    w: width + edgeValue(expandEdges.left) + edgeValue(expandEdges.right),
    h: height + edgeValue(expandEdges.top) + edgeValue(expandEdges.bottom),
  }
})

function bumpEdge(side: (typeof EXPAND_SIDES)[number]['key'], step: number) {
  expandEdges[side] = Math.min(256, Math.max(0, Math.round(Number(expandEdges[side]) || 0) + step))
}

function bumpAllEdges(step: number) {
  for (const side of EXPAND_SIDES) bumpEdge(side.key, step)
}

function resetExpandEdges() {
  expandEdges.top = 0
  expandEdges.right = 0
  expandEdges.bottom = 0
  expandEdges.left = 0
}

const activeLayer = computed(() => (map.value ? findLayer(map.value, activeLayerId.value) ?? null : null))
/** 图层编辑器按从上到下列出图层，而渲染器按
 *  数组顺序绘制（第一个 = 最底层）。 */
const displayLayers = computed(() => [...(map.value?.layers ?? [])].reverse())

function layerTypeLabel(type: MapLayerType): string {
  return LAYER_PRESETS.find((preset) => preset.type === type)?.name ?? type
}

function moveLayer(layer: MapLayer, direction: 1 | -1) {
  const current = map.value
  if (!current) return
  const from = current.layers.findIndex((item) => item.id === layer.id)
  const to = from + direction
  if (from < 0 || to < 0 || to >= current.layers.length) return
  pushUndo()
  mutate((mapNow) => {
    const layers = [...mapNow.layers]
    const index = layers.findIndex((item) => item.id === layer.id)
    if (index < 0) return mapNow
    const [moved] = layers.splice(index, 1)
    layers.splice(to, 0, moved!)
    return { ...mapNow, layers }
  })
}

function renameLayer(layer: MapLayer, name: string) {
  const label = name.trim()
  if (!label || label === layer.name) return
  pushUndo()
  mutate((current) => ({
    ...current,
    layers: current.layers.map((item) => (item.id === layer.id ? { ...item, name: label } : item)),
  }))
}
const selectedObject = computed(() =>
  map.value && selectedObjectId.value
    ? map.value.objects.find((object) => object.id === selectedObjectId.value) ?? null
    : null,
)
const objectProperties = computed(() =>
  selectedObject.value ? Object.entries(selectedObject.value.properties ?? {}) : [],
)
const selectedDepth = computed(() =>
  selectedObject.value && map.value ? objectDepth(selectedObject.value, map.value) : 0,
)
const OBJECT_KINDS = Object.entries(OBJECT_KIND_LABELS) as Array<[MapObjectKind, string]>
/** 页签保持五个字符，长图集名不会撑宽这条条带。 */
function shortTilesetName(name: string): string {
  return name.length > 5 ? `${name.slice(0, 5)}…` : name
}

/** 每个图集一个页签，用其来源素材标注。 */
const tilesetTabs = computed(() =>
  (map.value?.tilesets ?? []).map((set, index) => ({
    set,
    index,
    name: shortTilesetName(
      store.assets.find((asset) => asset.id === set.assetId)?.name ?? `图集 ${index + 1}`,
    ),
    fullName: store.assets.find((asset) => asset.id === set.assetId)?.name ?? `图集 ${index + 1}`,
  })),
)
/** 切换图集同时把画笔移动到该图集的第一个图块。 */
function selectTileset(index: number) {
  tilesetIndex.value = index
  selectTile(index, 0)
}

const tilesetManagerOpen = ref(false)

/** 移除一个图集；用它绘制的图块也随之移除。 */
async function removeTilesetAt(index: number) {
  const current = map.value
  const set = current?.tilesets[index]
  if (!current || !set) return
  const name = tilesetTabs.value[index]?.name ?? `图集 ${index + 1}`
  const ok = await confirmDialog({
    title: '移除图集',
    message: `「${name}」会从这张地图移除，已用它画过的瓦片一并删除；素材本身不受影响。`,
    confirmText: '移除',
    tone: 'danger',
  })
  if (!ok) return
  pushUndo()
  mutate((mapNow) => removeTilesetFromMap(mapNow, index))
  tilesetIndex.value = Math.min(tilesetIndex.value, Math.max(0, (map.value?.tilesets.length ?? 1) - 1))
  selectTile(tilesetIndex.value, 0)
}

/** 设置/清除图集的悬崖侧壁瓦片；越界值直接忽略。 */
function setTilesetSideTile(index: number, sideTile: number | null) {
  const set = map.value?.tilesets[index]
  if (!set) return
  if (sideTile !== null && (!Number.isInteger(sideTile) || sideTile < 0 || sideTile >= set.tileCount)) {
    mapError.value = `侧壁瓦片必须在 0 到 ${set.tileCount - 1} 之间`
    return
  }
  pushUndo()
  mutate((current) => ({
    ...current,
    tilesets: current.tilesets.map((item, i) => {
      if (i !== index) return item
      if (sideTile === null) {
        const { sideTile: _removed, ...rest } = item
        return rest
      }
      return { ...item, sideTile }
    }),
  }))
}

function onTilesetPicked(assetId: string) {
  addTilesetToMap(assetId)
}

/** 把一张图像导入为图块素材，并添加为该地图的图集。 */
async function importTilesetFile() {
  const paths = await platform.pickImageFiles()
  if (paths.length === 0) return
  const summary = await store.importAssets(paths, 'tile')
  const assetId = summary?.imported[0]?.id ?? summary?.duplicates[0]?.assetId
  if (assetId) addTilesetToMap(assetId)
}

function addTilesetToMap(assetId: string) {
  const current = map.value
  if (!current || !assetId) return
  const asset = store.assets.find((item) => item.id === assetId)
  if (!asset) return
  const set = tilesetFromAsset(asset, current.tileSize, effectiveOrientation(current))
  if (!set || current.tilesets.some((item) => item.assetId === asset.id)) return
  pushUndo()
  mutate((mapNow) => {
    // 没有任何图集时，单元格无法指向真实图块；丢弃它们，
    // 免得以正在添加的图集的图块 0 身份出现。
    const base = mapNow.tilesets.length === 0 ? clearTileCells(mapNow) : mapNow
    return { ...base, tilesets: [...base.tilesets, set] }
  })
  mapError.value = ''
  tilesetIndex.value = current.tilesets.length
  selectTile(tilesetIndex.value, 0)
  // 新图集必须先被获取，才能绘制或使用选择器，
  // 否则用它绘制的每个图块都会渲染为空。
  void loadImages()
}

/** 画布悬浮视图条上的图标按钮：无边框，靠悬停底色区分。 */
const VIEW_BTN =
  'flex size-7 items-center justify-center rounded-md text-muted transition-colors hover:bg-panel-3 hover:text-ink disabled:pointer-events-none disabled:opacity-30'

/** 工具标签、图标与按键来自共用定义，与像素编辑器保持同一套叫法。 */
const TOOLS: Array<{ id: MapTool; label: string; title: string; icon: Component }> = [
  { id: 'brush', label: EDIT_TOOLS.draw.label, title: `${EDIT_TOOLS.draw.label} (${EDIT_TOOLS.draw.key})`, icon: EDIT_TOOLS.draw.icon },
  { id: 'eraser', label: EDIT_TOOLS.erase.label, title: `${EDIT_TOOLS.erase.label} (${EDIT_TOOLS.erase.key})`, icon: EDIT_TOOLS.erase.icon },
  { id: 'bucket', label: EDIT_TOOLS.fill.label, title: `${EDIT_TOOLS.fill.label} (${EDIT_TOOLS.fill.key})：单击填充，Shift 单击替换同款瓦片`, icon: EDIT_TOOLS.fill.icon },
  { id: 'rect', label: EDIT_TOOLS.rect.label, title: `${EDIT_TOOLS.rect.label} (${EDIT_TOOLS.rect.key})`, icon: EDIT_TOOLS.rect.icon },
  { id: 'eyedropper', label: EDIT_TOOLS.pick.label, title: `${EDIT_TOOLS.pick.label} (${EDIT_TOOLS.pick.key})`, icon: EDIT_TOOLS.pick.icon },
  { id: 'collision', label: EDIT_TOOLS.collision.label, title: `${EDIT_TOOLS.collision.label} (${EDIT_TOOLS.collision.key})`, icon: EDIT_TOOLS.collision.icon },
  { id: 'object', label: EDIT_TOOLS.object.label, title: `${EDIT_TOOLS.object.label} (${EDIT_TOOLS.object.key})`, icon: EDIT_TOOLS.object.icon },
  { id: 'height', label: EDIT_TOOLS.height.label, title: `${EDIT_TOOLS.height.label} (${EDIT_TOOLS.height.key})：左键抬高、右键降低，仅等距地图可用`, icon: EDIT_TOOLS.height.icon },
]

/** 高度工具只在等距地图出现；其余工具保持原顺序。 */
const visibleTools = computed(() =>
  isIsometric.value ? TOOLS : TOOLS.filter((item) => item.id !== 'height'),
)

function snapshot(): string | null {
  const current = map.value
  if (!current) return null
  // 尺寸、方向、高度与设置都属于可撤销的地图内容。
  return JSON.stringify({
    width: current.width,
    height: current.height,
    layers: current.layers,
    objects: current.objects,
    tilesets: current.tilesets,
    orientation: current.orientation,
    heights: current.heights,
    settings: current.settings,
  })
}

function pushSnapshot(snap: string | null) {
  if (!snap) return
  undoStack.push(snap)
  if (undoStack.length > 60) undoStack.shift()
  redoStack.length = 0
  undoCount.value = undoStack.length
  redoCount.value = redoStack.length
}

function pushUndo() {
  pushSnapshot(snapshot())
}

function undo() {
  const current = map.value
  if (!current || undoStack.length === 0) return
  const snap = snapshot()
  if (snap) redoStack.push(snap)
  const state = JSON.parse(undoStack.pop() as string) as Pick<
    GameMap,
    'width' | 'height' | 'layers' | 'objects' | 'tilesets' | 'orientation' | 'heights' | 'settings'
  >
  map.value = {
    ...current,
    width: state.width ?? current.width,
    height: state.height ?? current.height,
    layers: state.layers,
    objects: state.objects,
    tilesets: state.tilesets ?? current.tilesets,
    orientation: state.orientation,
    heights: state.heights,
    settings: state.settings ?? current.settings,
  }
  undoCount.value = undoStack.length
  redoCount.value = redoStack.length
  markDirty()
}

function redo() {
  const current = map.value
  if (!current || redoStack.length === 0) return
  const snap = snapshot()
  if (snap) undoStack.push(snap)
  const state = JSON.parse(redoStack.pop() as string) as Pick<
    GameMap,
    'width' | 'height' | 'layers' | 'objects' | 'tilesets' | 'orientation' | 'heights' | 'settings'
  >
  map.value = {
    ...current,
    width: state.width ?? current.width,
    height: state.height ?? current.height,
    layers: state.layers,
    objects: state.objects,
    tilesets: state.tilesets ?? current.tilesets,
    orientation: state.orientation,
    heights: state.heights,
    settings: state.settings ?? current.settings,
  }
  undoCount.value = undoStack.length
  redoCount.value = redoStack.length
  markDirty()
}

/**
 * 编辑只把地图标脏。写盘发生在用户点保存、Ctrl+S 或导出时；离开页面前
 * 会询问是否放弃，和像素编辑器的语义保持一致。
 */
function markDirty() {
  if (!map.value) return
  editRev += 1
  dirty.value = true
  if (saving.value !== 'pending') saving.value = 'idle'
}

async function saveNow(): Promise<boolean> {
  if (!map.value) return false
  const id = map.value.id
  const rev = editRev
  saving.value = 'pending'
  const saved = await store.saveMap(map.value)
  if (!saved || !map.value || map.value.id !== id) {
    saving.value = 'error'
    return false
  }
  map.value = { ...map.value, updatedAt: saved.updatedAt }
  // 保存期间继续编辑时保持未保存状态，下一次保存会再写一次。
  if (editRev === rev) dirty.value = false
  saving.value = 'saved'
  lastSaved.value = new Date().toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit' })
  return !dirty.value
}

/** 离开前确认：放弃未保存的地图改动。 */
async function confirmDiscardMap(): Promise<boolean> {
  return confirmDialog({
    title: '离开地图',
    message: '当前地图有未保存的修改。离开后这些修改会丢失，已保存的版本不受影响。',
    confirmText: '放弃修改',
    tone: 'danger',
  })
}

function mutate(updater: (current: GameMap) => GameMap) {
  const current = map.value
  if (!current) return
  const next = updater(current)
  if (next === current) return
  map.value = next
  markDirty()
}

/** 图集背后的文件：其当前版本，或导入时的缩略图。 */
function tilesetImageFile(assetId: string): string {
  const asset = store.assets.find((item) => item.id === assetId)
  return asset?.currentVersion ? `versions/${asset.currentVersion}/output.png` : 'thumb.png'
}

async function loadImages() {
  const current = map.value
  if (!current) return
  for (const set of current.tilesets) {
    if (images.value.has(set.assetId)) continue
    try {
      const url = await platform.assetURL(set.assetId, tilesetImageFile(set.assetId))
      const image = new Image()
      image.onload = () => {
        images.value = new Map(images.value).set(set.assetId, image)
      }
      image.src = url
    } catch {
      /* 缺少图集会留下空白单元格；地图其余部分仍可打开 */
    }
  }
  // 物件可以携带自己的美术（返回到地图的 AI 道具/特效）。
  for (const object of current.objects) {
    const assetId = object.assetId
    if (!assetId || images.value.has(assetId)) continue
    try {
      const url = await platform.assetURL(assetId, tilesetImageFile(assetId))
      const image = new Image()
      image.onload = () => {
        images.value = new Map(images.value).set(assetId, image)
      }
      image.src = url
    } catch {
      /* 没有美术的物件仍会绘制其彩色占位块 */
    }
  }
}

/** 把当前地图的视图与绘制偏好留到内存里，页面卸载后仍能恢复。 */
function saveMapView() {
  const current = map.value
  const canvas = canvasRef.value
  if (!current || !canvas) return
  writeView<string>(LAST_MAP_KEY, current.id)
  writeView<MapViewState>(mapViewKey(current.id), {
    camera: canvas.getView(),
    showGrid: showGrid.value,
    tool: tool.value,
    brushSize: brushSize.value,
    symmetry: symmetry.value,
    pixelPerfect: pixelPerfect.value,
    rectFill: rectFill.value,
    activeLayerId: activeLayerId.value,
    tilesetIndex: tilesetIndex.value,
    stamp: tileStamp.value,
  })
}

/** 选区指向的图集与瓦片可能已随地图改动消失。 */
function stampStillValid(stamp: TileStamp, next: GameMap): boolean {
  const set = next.tilesets[stamp.set]
  if (!set || stamp.tiles.length !== stamp.width * stamp.height) return false
  if (stamp.width < 1 || stamp.height < 1) return false
  if (stamp.width > set.columns) return false
  if (stamp.height > Math.ceil(set.tileCount / set.columns)) return false
  return stamp.tiles.every((tile) => tile >= 0 && tile < set.tileCount)
}

/**
 * 恢复上次离开这张地图时的缩放、网格与绘制偏好。地图本身可能已经变了，
 * 所以图层、图集和选区都要先确认仍然存在，失效时退回默认值。
 */
function restoreMapView(next: GameMap) {
  const saved = readView<MapViewState>(mapViewKey(next.id))
  if (!saved) return
  showGrid.value = saved.showGrid
  tool.value = saved.tool
  brushSize.value = saved.brushSize
  symmetry.value = saved.symmetry
  pixelPerfect.value = saved.pixelPerfect
  rectFill.value = saved.rectFill
  if (next.layers.some((layer) => layer.id === saved.activeLayerId)) {
    activeLayerId.value = saved.activeLayerId
  }
  if (saved.tilesetIndex < next.tilesets.length) {
    tilesetIndex.value = saved.tilesetIndex
    if (stampStillValid(saved.stamp, next)) tileStamp.value = saved.stamp
    else selectTile(saved.tilesetIndex, 0)
  }
  void nextTick(() => canvasRef.value?.setView(saved.camera))
}

function adoptMap(next: GameMap, keepHistory = false) {
  next = dropDanglingTiles(next)
  map.value = next
  mapError.value = ''
  previewing.value = false
  selectedObjectId.value = null
  if (!keepHistory) {
    undoStack.length = 0
    redoStack.length = 0
    undoCount.value = 0
    redoCount.value = 0
  }
  exportResult.value = null
  saving.value = 'idle'
  dirty.value = false
  activeLayerId.value = next.layers[0]?.id ?? 'ground'
  tilesetIndex.value = 0
  selectTile(0, 0)
  void loadImages()
  void nextTick(() => canvasRef.value?.fit())
}

async function openMap(id: string) {
  if (store.outpaintAdopting || store.mapStitchBusy) return
  if (stitchOpen.value) { setExpandNotice('请先返回地图，再切换地图', 'error'); return }
  if (map.value?.id === id) return
  if (dirty.value && !(await confirmDiscardMap())) return
  // 切到另一张地图前，先把这张的视图记下来。
  saveMapView()
  loading.value = true
  mapError.value = ''
  const loaded = await store.openMap(id)
  loading.value = false
  if (!loaded) {
    mapError.value = store.error?.message ?? '地图读取失败'
    return
  }
  adoptMap(loaded)
  restoreMapView(loaded)
}

async function createNewMap() {
  // 新地图一开始没有图集：面板的「＋ 图集」负责添加，因此一张
  // 原始 1024px 图集绝不会被悄悄变成上千个四分之一图块。
  const next = createMap({
    name: newName.value.trim() || '未命名地图',
    width: newWidth.value,
    height: newHeight.value,
    tileSize: newTileSize.value,
    tilesets: [],
    orientation: newOrientation.value,
  })
  const saved = await store.saveMap(next)
  if (!saved) {
    mapError.value = store.error?.message ?? '地图创建失败'
    return
  }
  newMapOpen.value = false
  adoptMap(saved)
}

/**
 * 把整张地图的设计交给 AI 生成：结果是完成的场景
 * 而非图集；采纳它会用该设计绘制地图的地面图层，
 * 从而把地图本身画出来。
 */
async function generateWholeMap() {
  if (newOrientation.value === 'isometric') {
    mapError.value = '等距地图暂不支持 AI 生成整张地图；请先创建空白等距地图再手绘或导入图集'
    return
  }
  newMapOpen.value = false
  const name = newName.value.trim() || '未命名地图'
  const size = newTileSize.value
  // 生成前地图必须已存在：被采纳的图集要通过其 ID 写回，
  // 用户也能从队列返回该地图。
  const created = createMap({
    name,
    width: newWidth.value,
    height: newHeight.value,
    tileSize: size,
    tilesets: [],
    orientation: newOrientation.value,
  })
  const saved = await store.saveMap(created)
  if (!saved) {
    mapError.value = store.error?.message ?? '地图创建失败'
    return
  }
  store.openMapGenerate({
    mapId: saved.id,
    mapName: name,
    width: saved.width,
    height: saved.height,
    tileSize: size,
    tilesets: [],
    assetType: 'tile',
    whole: true,
    prompt:
      `像素风 2.5D 俯视完整地图，${saved.width}×${saved.height} 格、每格 ${size}px，` +
      `完整场景布局：草地、泥路、水面、石墙、树木与房屋，边界自然收口，` +
      '正俯视无透视，无 UI、无文字、无网格线',
  })
}

async function deleteMap(id: string) {
  const name = store.maps.find((summary) => summary.id === id)?.name ?? '这张地图'
  const confirmed = await confirmDialog({
    title: '删除地图',
    message: `「${name}」会移入 .workbench/trash，可在文件系统中找回。`,
    confirmText: '删除',
    tone: 'danger',
  })
  if (!confirmed) return
  const ok = await store.deleteMap(id)
  if (!ok) return
  if (map.value?.id === id) {
    map.value = null
    // 被删除的地图没有「未保存」可言，切到下一张时不该再弹确认。
    dirty.value = false
    const next = store.maps[0]
    if (next) void openMap(next.id)
  }
}

/* ------------------------------------------------------- 扩展与 AI 交接 */

function edgeValue(value: unknown): number {
  const parsed = Number(value)
  if (!Number.isFinite(parsed)) return 0
  return Math.max(0, Math.min(256, Math.trunc(parsed)))
}

const outpaintSubmitting = ref(false)
let mapPageAlive = true

/** 单独读取实际美术源，不能把编辑器中旧版本的图集缓存用于生成/验收。 */
async function loadOutpaintImages(source: GameMap): Promise<ReadonlyMap<string, CanvasImageSource>> {
  const ids = new Set([
    ...source.tilesets.map((set) => set.assetId),
    ...source.objects.flatMap((object) => object.assetId ? [object.assetId] : []),
  ])
  const entries = await Promise.all([...ids].map(async (id) => {
    const info = await platform.assetSource(id)
    let url = info.url
    if (/^https?:/.test(url)) {
      const fresh = new URL(url)
      fresh.searchParams.set('_outpaint', String(Date.now()))
      url = fresh.href
    }
    const image = await new Promise<HTMLImageElement>((resolve, reject) => {
      const img = new Image()
      img.onload = () => resolve(img)
      img.onerror = () => reject(new Error('图集或物件图像读取失败，请检查素材后重试'))
      img.src = url
    })
    return [id, image] as const
  }))
  return new Map(entries)
}

async function aiOutpaint(promptOverride = '', replaces = '') {
  if (outpaintSubmitting.value || outpaintBusy.value) return
  outpaintSubmitting.value = true
  try {
    await runOutpaint(promptOverride, replaces)
  } catch (raw) {
    setExpandNotice(raw instanceof Error ? raw.message : '无法准备扩边图像', 'error')
  } finally {
    outpaintSubmitting.value = false
  }
}

async function runOutpaint(promptOverride = '', replaces = '') {
  if (isIsometric.value) {
    setExpandNotice('等距地图暂不支持 AI 扩边；请使用「扩展画布」手动调整', 'error')
    return
  }
  if (outpaintBusy.value || (store.outpaintResult && store.outpaintResult.jobId !== replaces)) {
    setExpandNotice('请先完成或放弃当前 AI 扩边任务与预览', 'error')
    return
  }
  if (dirty.value) {
    const ok = await confirmDialog({
      title: '先保存地图',
      message: 'AI 扩边会以当前地图为基础。先保存未保存的编辑，再开始生成吗？',
      confirmText: '保存并继续',
    })
    if (!ok) return
    await saveNow()
    if (dirty.value || saving.value === 'error') {
      setExpandNotice('地图保存失败；扩边尚未开始', 'error')
      return
    }
  }
  const current = map.value
  if (!current) return
  const edges = {
    top: edgeValue(expandEdges.top),
    right: edgeValue(expandEdges.right),
    bottom: edgeValue(expandEdges.bottom),
    left: edgeValue(expandEdges.left),
  }
  if (edges.top + edges.right + edges.bottom + edges.left === 0) {
    setExpandNotice('请至少在一个方向扩展', 'error')
    return
  }
  if (current.tilesets.length === 0) {
    setExpandNotice('当前地图没有图集，无法自动铺瓦', 'error')
    return
  }
  const width = (current.width + edges.left + edges.right) * current.tileSize
  const height = (current.height + edges.top + edges.bottom) * current.tileSize
  if (width > 2048 || height > 2048 || width < 64 || height < 64) {
    setExpandNotice('单次 AI 扩边目标每边须为 64–2048px，请调整扩展量或分多次扩展', 'error')
    return
  }
  const source = JSON.parse(JSON.stringify(current)) as GameMap
  const projectPath = store.session?.path
  const sourceKey = mapSnapshotKey(source)
  const version = await platform.getMapOutpaintVersion(source)
  const artwork = await loadOutpaintImages(source)
  const frames = buildOutpaintFrames(source, artwork, edges)
  if (!frames) throw new Error('无法渲染当前地图')
  const names: string[] = []
  if (edges.top) names.push(`上 ${edges.top} 格`)
  if (edges.right) names.push(`右 ${edges.right} 格`)
  if (edges.bottom) names.push(`下 ${edges.bottom} 格`)
  if (edges.left) names.push(`左 ${edges.left} 格`)
  const guide = store.session?.project.settings.styleGuide
  const style = store.styleGuideText()
  const defaultPrompt =
    `像素游戏地图「${current.name}」，${current.tileSize}px 瓦片，` +
    `向 ${names.join('、')} 扩展新区域。延续现有地形、材质、光照和配色，` +
    `与边界无缝衔接，只画地形与场景，无文字、无 UI、无边框、无网格线。` +
    (style ? `风格：${style}` : '')
  const prompt = promptOverride.trim() || defaultPrompt
  const negativePrompt = projectStyleNegative(guide)
  if (outpaintProvider.value !== 'comfyui') {
    // 图生图优先用编辑模型，没配置时回落到图像模型。
    const cloudModel =
      store.aiSettings?.openai.editModel?.trim() ||
      store.aiSettings?.openai.model?.trim() ||
      '自动匹配'
    const ok = await confirmDialog({
      title: '发送到云 API',
      message:
        'AI 扩边会用图生图请求云端，可能产生费用。只发送地图渲染图、蒙版与提示词，不发送项目文件或本地路径。',
      detail: [
        `模型：${cloudModel}（云端）`,
        `尺寸：${frames.width}×${frames.height}`,
        `提示词：${prompt}`,
        `负面提示词：${negativePrompt || '（空）'}`,
      ].join('\n'),
      confirmText: '发送请求',
    })
    if (!ok) return
  }
  if (!mapPageAlive || store.session?.path !== projectPath) return
  if (!map.value || dirty.value || mapSnapshotKey(map.value) !== sourceKey ||
      await platform.getMapOutpaintVersion(source) !== version) {
    setExpandNotice('准备期间地图或图集已变化，尚未提交；请重新生成', 'error')
    return
  }
  expandNotice.value = ''
  const job = await store.submitOutpaintJob({
    provider: outpaintProvider.value,
    mode: 'inpaint',
    prompt,
    negativePrompt,
    width: frames.width,
    height: frames.height,
    count: 1,
    seed: 0,
    assetType: 'tile',
    name: `${current.name} AI 扩边`,
    baseImage: frames.base,
    mask: frames.mask,
    mapId: current.id,
    mapPurpose: 'outpaint',
    mapTop: edges.top,
    mapRight: edges.right,
    mapBottom: edges.bottom,
    mapLeft: edges.left,
  }, source, version, replaces)
  if (!job) {
    setExpandNotice(store.error?.message ?? 'AI 扩边任务提交失败', 'error')
    return
  }
  outpaintPreviewOpen.value = false
  setExpandNotice('AI 扩边生成中，完成后会在当前地图里预览，确认后才铺回')
}

/** 地图的内联扩绘任务仍在运行；由 store 负责结算。 */
const activeOutpaintJob = computed(() =>
  store.aiJobs.find(
    (job) =>
      job.mapPurpose === 'outpaint' &&
      (job.state === 'queued' || job.state === 'running'),
  ),
)
const outpaintBusy = computed(() => store.outpaintSubmitting || store.outpaintAdopting ||
  store.outpaintPending.length > 0 || Boolean(activeOutpaintJob.value))

const outpaintPreviewOpen = ref(false)
const outpaintPromptDraft = ref('')
const outpaintPreviewMode = ref<'generated' | 'tiles'>('generated')
const outpaintTilePreview = ref<MapOutpaintPreview | null>(null)
const outpaintTilePreviewUrl = ref('')
const outpaintTilePreviewLoading = ref(false)
const outpaintTilePreviewError = ref('')
const outpaintPreviewVersionStale = ref(false)
const outpaintSourceStale = computed(() => {
  const result = store.outpaintResult
  const current = map.value
  if (!result) return false
  return !current || !result.sourceMap || !result.sourceVersion || dirty.value ||
    mapSnapshotKey(current) !== mapSnapshotKey(result.sourceMap) || outpaintPreviewVersionStale.value
})
const outpaintCanAdopt = computed(() =>
  Boolean(
    store.outpaintResult &&
    !store.outpaintResult.error &&
    !outpaintSourceStale.value &&
    !outpaintTilePreviewLoading.value &&
    saving.value !== 'pending' &&
    !outpaintTilePreviewError.value &&
    outpaintTilePreviewUrl.value &&
    outpaintTilePreview.value?.sourceVersion === store.outpaintResult.sourceVersion,
  ),
)
const repaintMode = ref(false)
const repaintMask = ref<string | null>(null)
const repaintCoverage = ref(0)
const repaintBusy = ref(false)

/** 原地图在扩边预览图里的像素范围：锁定，不能重绘。 */
const repaintLockRect = computed(() => {
  const result = store.outpaintResult
  const source = result?.sourceMap
  if (!result || !source || result.error) return null
  const tile = source.tileSize
  return {
    x: result.left * tile,
    y: result.top * tile,
    w: source.width * tile,
    h: source.height * tile,
  }
})

function setOutpaintPreviewOpen(open: boolean): void {
  if (store.outpaintAdopting) return
  outpaintPreviewOpen.value = open
  if (!open) cancelRepaint()
}

function startRepaint(): void {
  repaintMask.value = null
  repaintCoverage.value = 0
  repaintMode.value = true
}

function cancelRepaint(): void {
  repaintMode.value = false
  repaintMask.value = null
  repaintCoverage.value = 0
}

/** 把预览图转成可提交的 PNG data URL。 */
function previewImageDataURL(url: string, width: number, height: number, resize = true): Promise<string> {
  if (!resize && platform.kind === 'wails') return readOutpaintPNG(url)
  return new Promise((resolve, reject) => {
    const image = new Image()
    image.onload = () => {
      if (!resize) { width = image.naturalWidth; height = image.naturalHeight }
      if (width <= 0 || height <= 0 || width > 8192 || height > 8192 || width * height > 16777216) {
        reject(new Error('扩边图片尺寸超出预览范围'))
        return
      }
      const canvas = document.createElement('canvas')
      canvas.width = width
      canvas.height = height
      const ctx = canvas.getContext('2d')
      if (!ctx) {
        reject(new Error('无法读取预览画布'))
        return
      }
      ctx.imageSmoothingEnabled = false
      ctx.drawImage(image, 0, 0, width, height)
      try {
        resolve(canvas.toDataURL('image/png'))
      } catch (error) {
        reject(error)
      }
    }
    image.onerror = () => reject(new Error('无法读取扩边预览图'))
    image.src = url
  })
}

async function generateOutpaintRepaint(): Promise<void> {
  const result = store.outpaintResult
  if (!result?.sourceMap || outpaintBusy.value || repaintBusy.value || outpaintSubmitting.value) return
  if (outpaintSourceStale.value) {
    setExpandNotice('地图或图集已变化，请重新生成扩边，不能继续重绘旧结果', 'error')
    return
  }
  const mask = repaintMask.value
  if (!mask || repaintCoverage.value <= 0.0001) {
    setExpandNotice('先在预览上涂出要重画的区域', 'error')
    return
  }
  const prompt = outpaintPromptDraft.value.trim() || result.prompt
  const negativePrompt = projectStyleNegative(store.session?.project.settings.styleGuide)
  const provider = outpaintProvider.value
  const projectPath = store.session?.path
  repaintBusy.value = true
  try {
    if (provider !== 'comfyui') {
      const cloudModel = store.aiSettings?.openai.editModel?.trim() || store.aiSettings?.openai.model?.trim() || '自动匹配'
      const ok = await confirmDialog({
        title: '发送局部重绘到云 API',
        message: '这次只会重绘你涂出的区域，可能产生费用。只发送当前扩边预览、蒙版与提示词。',
        detail: [`模型：${cloudModel}（云端）`, `尺寸：${result.width}×${result.height}`, `提示词：${prompt}`, `负面提示词：${negativePrompt || '（空）'}`].join('\n'),
        confirmText: '发送请求',
      })
      if (!ok) return
    }
    const base = await previewImageDataURL(result.imageUrl, result.width, result.height)
    const version = await platform.getMapOutpaintVersion(result.sourceMap)
    if (!mapPageAlive || store.session?.path !== projectPath || store.outpaintResult?.jobId !== result.jobId) return
    if (outpaintSourceStale.value || version !== result.sourceVersion) throw new Error('地图或图集已变化，请重新生成扩边')
    const job = await store.submitOutpaintJob({
      provider, mode: 'inpaint', prompt,
      negativePrompt,
      width: result.width, height: result.height, count: 1, seed: 0, assetType: 'tile',
      name: `${result.sourceMap.name} AI 扩边局部重绘`, baseImage: base, mask,
      mapId: result.mapId, mapPurpose: 'outpaint',
      mapTop: result.top, mapRight: result.right, mapBottom: result.bottom, mapLeft: result.left,
    }, result.sourceMap, result.sourceVersion, result.jobId)
    if (!job) {
      setExpandNotice(store.error?.message ?? '局部重绘提交失败；已保留原预览', 'error')
      return
    }
    cancelRepaint()
    outpaintPreviewOpen.value = false
    setExpandNotice('局部重绘生成中；失败时会保留上次预览')
  } catch (raw) {
    setExpandNotice(raw instanceof Error ? raw.message : '无法提交局部重绘', 'error')
  } finally {
    repaintBusy.value = false
  }
}

/** 预览图上标出原地图范围；新增边缘与一格参考重叠区另行说明。 */
const outpaintPreviewRect = computed(() => {
  const result = store.outpaintResult
  const source = result?.sourceMap
  if (!result || !source || result.error || !result.width || !result.height) return null
  const tile = source.tileSize
  return {
    left: `${((result.left * tile) / result.width) * 100}%`,
    top: `${((result.top * tile) / result.height) * 100}%`,
    width: `${((source.width * tile) / result.width) * 100}%`,
    height: `${((source.height * tile) / result.height) * 100}%`,
  }
})

let outpaintPreviewRequest = 0
async function refreshOutpaintTilePreview(result: NonNullable<typeof store.outpaintResult>): Promise<void> {
  const request = ++outpaintPreviewRequest
  const source = result.sourceMap
  outpaintTilePreview.value = null
  outpaintTilePreviewUrl.value = ''
  outpaintTilePreviewError.value = ''
  outpaintPreviewVersionStale.value = false
  outpaintTilePreviewLoading.value = false
  if (!source || !result.imageUrl || result.error) return
  outpaintTilePreviewLoading.value = true
  try {
    // 与采用时读取的原始图像一致，不先缩放以免改变逐格采样。
    const imageDataURL = await previewImageDataURL(result.imageUrl, result.width, result.height, false)
    const preview = await platform.previewMapOutpaint(source, imageDataURL, {
      top: result.top, right: result.right, bottom: result.bottom, left: result.left,
    })
    if (request !== outpaintPreviewRequest) return
    if (preview.sourceVersion !== result.sourceVersion) {
      outpaintPreviewVersionStale.value = true
      throw new Error('来源图集已变化，请重新生成扩边')
    }
    const artwork = await loadOutpaintImages(source)
    const version = await platform.getMapOutpaintVersion(source)
    if (request !== outpaintPreviewRequest) return
    if (version !== result.sourceVersion) {
      outpaintPreviewVersionStale.value = true
      throw new Error('读取预览期间图集已变化，请重新生成扩边')
    }
    const rendered = renderMapPixels(preview.map, artwork)
    if (!rendered) throw new Error('无法渲染瓦片地图')
    outpaintTilePreviewUrl.value = rendered.toDataURL('image/png')
    outpaintTilePreview.value = preview
  } catch (raw) {
    if (request !== outpaintPreviewRequest) return
    outpaintTilePreviewError.value = raw instanceof Error ? raw.message : '无法生成瓦片预览'
  } finally {
    if (request === outpaintPreviewRequest) outpaintTilePreviewLoading.value = false
  }
}

watch(
  [() => store.outpaintResult, () => map.value?.id],
  async ([result]) => {
    ++outpaintPreviewRequest
    outpaintTilePreview.value = null
    outpaintTilePreviewUrl.value = ''
    outpaintTilePreviewError.value = ''
    outpaintTilePreviewLoading.value = false
    outpaintPreviewVersionStale.value = false
    if (!result) {
      outpaintPreviewOpen.value = false
      outpaintTilePreview.value = null
      outpaintTilePreviewUrl.value = ''
      return
    }
    if (result.mapId && result.mapId !== map.value?.id) {
      outpaintPreviewOpen.value = false
      return
    }
    outpaintPromptDraft.value = result.prompt
    repaintMode.value = false
    repaintMask.value = null
    repaintCoverage.value = 0
    outpaintPreviewMode.value = 'generated'
    if (result.error) {
      outpaintPreviewOpen.value = false
      setExpandNotice(result.error, 'error')
      return
    }
    outpaintPreviewOpen.value = true
    setExpandNotice('AI 扩边已生成，请对照生成图与瓦片效果后决定是否铺回', 'ok')
    await refreshOutpaintTilePreview(result)
  },
  { immediate: true },
)

async function adoptOutpaintPreview() {
  const result = store.outpaintResult
  if (!result || !outpaintCanAdopt.value || outpaintBusy.value || repaintBusy.value || outpaintSubmitting.value) return
  const before = snapshot()
  const rev = editRev
  const projectPath = store.session?.path
  const name = await store.adoptOutpaint(result.jobId)
  if (!name) {
    setExpandNotice(store.error?.message ?? 'AI 扩边结果没有铺回地图', 'error')
    return
  }
  const reloaded = await store.openMap(result.mapId)
  if (!mapPageAlive || store.session?.path !== projectPath || map.value?.id !== result.mapId || editRev !== rev) return
  if (reloaded) {
    pushSnapshot(before)
    adoptMap(reloaded, true)
  }
  outpaintPreviewOpen.value = false
  resetExpandEdges()
  setExpandNotice(reloaded ? `AI 扩边已铺回地图：${reloaded.width}×${reloaded.height} 格` : '已写回地图，但重新读取失败，请重新打开地图', reloaded ? 'ok' : 'error')
}

async function discardOutpaintPreview() {
  const result = store.outpaintResult
  if (!result || repaintBusy.value || outpaintSubmitting.value) return
  if (!await store.discardOutpaint(result.jobId)) {
    setExpandNotice(store.error?.message ?? '暂时无法放弃；原预览仍保留', 'error')
    return
  }
  outpaintPreviewOpen.value = false
  setExpandNotice('已放弃这次 AI 扩边结果', 'ok')
}

async function regenerateOutpaintPreview() {
  const result = store.outpaintResult
  if (!result || repaintBusy.value) return
  Object.assign(expandEdges, { top: result.top, right: result.right, bottom: result.bottom, left: result.left })
  await aiOutpaint(outpaintPromptDraft.value.trim(), result.jobId)
}

async function applyExpand() {
  const current = map.value
  if (!current || store.outpaintAdopting) return
  const edges = {
    top: edgeValue(expandEdges.top), right: edgeValue(expandEdges.right),
    bottom: edgeValue(expandEdges.bottom), left: edgeValue(expandEdges.left),
  }
  expandMapBy(edges)
}

/** 拖画布边缘时直接提交四个方向的格数，与侧栏输入共用同一条扩展路径。 */
function applyEdgeExpand(edges: { top: number; right: number; bottom: number; left: number }) {
  expandMapBy({
    top: edgeValue(edges.top), right: edgeValue(edges.right),
    bottom: edgeValue(edges.bottom), left: edgeValue(edges.left),
  })
}

function expandMapBy(edges: { top: number; right: number; bottom: number; left: number }) {
  const current = map.value
  if (!current || store.outpaintAdopting) return
  if (edges.top + edges.right + edges.bottom + edges.left === 0) {
    mapError.value = '请至少在一个方向扩展'
    return
  }
  if (current.width + edges.left + edges.right > 1024 || current.height + edges.top + edges.bottom > 1024) {
    mapError.value = '扩展后地图不能超过 1024 格'
    return
  }
  // 和画笔一样只编辑内存，不从磁盘重载覆盖未保存的修改。
  let next = JSON.parse(JSON.stringify(current)) as GameMap
  next.width += edges.left + edges.right
  next.height += edges.top + edges.bottom
  for (const layer of next.layers) for (const tile of layer.tiles) { tile.x += edges.left; tile.y += edges.top }
  for (const object of next.objects) { object.x += edges.left; object.y += edges.top }
  for (const height of next.heights ?? []) { height.x += edges.left; height.y += edges.top }
  if (extendTerrain.value) next = fillNewTerrain(next, edges)
  pushUndo()
  map.value = next
  markDirty()
  mapError.value = ''
  setExpandNotice(`已扩展至 ${next.width}×${next.height} 格${extendTerrain.value ? '，新区域沿用边界地形' : ''}；保存后写入项目`)
  resetExpandEdges()
  void nextTick(() => canvasRef.value?.fit())
}


/** 纯美术中心快照：只读实际素材源，不烘焙编辑器棋盘格和标记。 */
async function stitchCenterPNG(): Promise<string> {
  const current = map.value
  if (!current) throw new Error('没有打开地图')
  const artwork = await loadOutpaintImages(current)
  const canvas = renderMapPixels(current, artwork)
  if (!canvas) {
    const problem = mapRenderSizeProblem(
      current.width * current.tileSize,
      current.height * current.tileSize,
    )
    throw new Error(problem ?? '地图尺寸超出拼接渲染限制')
  }
  return canvas.toDataURL('image/png')
}
async function openStitch() {
  if (isIsometric.value) {
    setExpandNotice('等距地图暂不支持地图拼接；请使用「扩展画布」手动调整', 'error')
    return
  }
  if (!map.value || store.mapStitchBusy) return
  if (dirty.value) {
    const ok = await confirmDialog({ title:'保存地图后开始拼接', message:'拼接中心图必须与已保存地图一致。先保存当前编辑吗？', confirmText:'保存并继续' })
    if (!ok || !await saveNow()) return
  }
  const current = map.value
  if (!current) return
  if (await stitch.open(current, stitchCenterPNG)) stitchOpen.value = true
  else setExpandNotice(stitch.error || '无法打开地图拼接', 'error')
}
function onStitchApplied(next: GameMap) {
  pushUndo()
  adoptMap(next, true)
  stitchOpen.value = false
  setExpandNotice(`拼接已采用：${next.width}×${next.height} 格；可撤销本次地图修改`)
}

/** 依据地图构建风格匹配的提示词，并交给 AI 工作台。 */

/* ------------------------------------------------------------- 画布事件 */

function onBeginStroke() {
  pushUndo()
}

/** 把对称设置应用到工具产生的每个单元格。 */
function mirrored(cells: Cell[]): Cell[] {
  return map.value ? mirrorCells(map.value, cells, symmetry.value) : cells
}

/** 每格落笔的瓦片：多瓦片选区自带序号，否则用当前选中的瓦片。 */
function paintWith(layer: MapLayer, cells: Cell[]) {
  // 指向不存在图集的单元格会悄然变成下一个
  // 添加的图集的图块 0，因此绘制会等待地图拥有图集。
  if (!map.value || map.value.tilesets.length === 0) {
    mapError.value = '先添加图集，再画瓦片'
    return
  }
  const set = tileStamp.value.set
  const base = tileStamp.value.tile
  const tileAtCell = (cell: Cell) => cell.tile ?? base
  if (layer.autotile) {
    mutate((current) =>
      paintStamp(current, layer.id, cells, layer.autotile!.set, () => layer.autotile!.base, true),
    )
    return
  }
  mutate((current) => paintStamp(current, layer.id, cells, set, tileAtCell, false))
}

function onPaint(cells: Cell[]) {
  const layer = activeLayer.value
  if (!layer || !map.value) return
  if (layer.type === 'collision') {
    mutate((current) => setCollision(current, mirrored(cells), true))
    return
  }
  if (layer.type === 'object') return
  paintWith(layer, mirrored(cells))
}

/** 点击油漆桶：填充该图块（或空单元格）的连通区域。 */
function onFill(cell: Cell) {
  const layer = activeLayer.value
  if (!layer || !map.value) return
  if (layer.type === 'object') return
  if (layer.type === 'collision') {
    mutate((current) => setCollision(current, mirrored(floodCollisionCells(current, cell)), true))
    return
  }
  const cells = mirrored(floodCells(map.value, layer.id, cell))
  if (cells.length === 0) return
  paintWith(layer, cells)
}

/** Shift+点击：把所有持有所点图块的单元格替换为选区。 */
function onReplace(cell: Cell) {
  const layer = activeLayer.value
  if (!layer || !map.value) return
  if (layer.type === 'object' || layer.type === 'collision') return
  const cells = mirrored(sameTileCells(map.value, layer.id, cell))
  if (cells.length === 0) return
  paintWith(layer, cells)
}

function onErase(cells: Cell[]) {
  const layer = activeLayer.value
  if (!layer || !map.value) return
  if (layer.type === 'collision') {
    mutate((current) => setCollision(current, mirrored(cells), false))
    return
  }
  if (layer.type === 'object') {
    mutate((current) => {
      let next = current
      for (const cell of cells) {
        const hit = current.objects.find(
          (object) =>
            cell.x >= object.x &&
            cell.x < object.x + object.w &&
            cell.y >= object.y &&
            cell.y < object.y + object.h,
        )
        if (hit) next = removeObject(next, hit.id)
      }
      return next
    })
    return
  }
  mutate((current) => eraseCells(current, layer.id, mirrored(cells)))
}

function onCollision(cells: Cell[], solid: boolean) {
  mutate((current) => setCollision(current, mirrored(cells), solid))
}

function onHeight(cells: Cell[], delta: number) {
  if (!isIsometric.value) return
  mutate((current) => applyHeightDelta(current, mirrored(cells), delta))
}

function onPick(cell: Cell) {
  const layer = activeLayer.value
  if (!layer) return
  const tile = tileAt(layer, cell.x, cell.y)
  if (!tile) return
  if (tileSel.value.set !== tile.set && map.value?.tilesets[tile.set]) {
    tilesetIndex.value = tile.set
  }
  selectTile(tile.set, tile.tile)
  if (layer.autotile) {
    mutate((current) => ({
      ...current,
      layers: current.layers.map((item) =>
        item.id === layer.id && item.autotile
          ? { ...item, autotile: { ...item.autotile, set: tile.set, base: tile.tile } }
          : item,
      ),
    }))
  }
}

function onSelectObject(id: string | null) {
  selectedObjectId.value = id
}

function onAddObject(cell: Cell) {
  const count = map.value?.objects.filter((object) => object.kind === objectKind.value).length ?? 0
  const object = createObject(objectKind.value, cell.x, cell.y, count)
  mutate((current) => addObject(current, object))
  selectedObjectId.value = object.id
  tool.value = 'object'
}

function onMoveObject(id: string, cell: { x: number; y: number }) {
  mutate((current) => {
    const object = current.objects.find((item) => item.id === id)
    if (!object) return current
    return updateObject(current, { ...object, x: cell.x, y: cell.y })
  })
}

function patchObject(patch: Partial<MapObject>) {
  const object = selectedObject.value
  if (!object) return
  mutate((current) => updateObject(current, { ...object, ...patch }))
}

const objectAssets = computed(() =>
  store.assets.filter((asset) => asset.type !== 'tile').sort((a, b) => a.name.localeCompare(b.name, 'zh-CN')),
)

function setObjectAsset(assetId: string) {
  const object = selectedObject.value
  const current = map.value
  if (!object || !current) return
  if (!assetId) {
    patchObject({ assetId: undefined })
    return
  }
  const asset = store.assets.find((item) => item.id === assetId)
  if (!asset) return
  const w = Math.max(1, Math.min(current.width, Math.round(asset.dimensions.w / current.tileSize)))
  const h = Math.max(1, Math.min(current.height, Math.round(asset.dimensions.h / current.tileSize)))
  patchObject({ assetId: asset.id, w, h })
  void loadImages()
}

function patchNumberField(field: 'x' | 'y' | 'w' | 'h' | 'elevation', value: number) {
  const object = selectedObject.value
  if (!object || !Number.isFinite(value)) return
  patchObject({ ...object, [field]: value })
}

/** 等距地图：把对象脚底对齐到所在地形高度。 */
function snapObjectToGround() {
  const object = selectedObject.value
  const current = map.value
  if (!object || !current || !isIsometric.value) return
  const level = heightAt(
    current,
    Math.floor(object.x),
    Math.max(0, Math.floor(object.y + object.h - 0.001)),
  )
  patchObject({ ...object, elevation: level })
}

function deleteSelectedObject() {
  const object = selectedObject.value
  if (!object) return
  pushUndo()
  mutate((current) => removeObject(current, object.id))
  selectedObjectId.value = null
}

/* ------------------------------------------------------------- 面板事件 */

function selectLayer(id: string) {
  activeLayerId.value = id
}

function toggleLayerVisible(layer: MapLayer) {
  pushUndo()
  mutate((current) => ({
    ...current,
    layers: current.layers.map((item) =>
      item.id === layer.id ? { ...item, visible: !item.visible } : item,
    ),
  }))
}

function setLayerElevation(layer: MapLayer, value: number) {
  const elevation = Math.max(0, Math.min(16, Math.round(value)))
  mutate((current) => ({
    ...current,
    layers: current.layers.map((item) => (item.id === layer.id ? { ...item, elevation } : item)),
  }))
}

function setLayerOpacity(layer: MapLayer, value: number) {
  const opacity = Math.max(0.05, Math.min(1, Math.round(value * 100) / 100))
  pushUndo()
  mutate((current) => ({
    ...current,
    layers: current.layers.map((item) => (item.id === layer.id ? { ...item, opacity } : item)),
  }))
}

function addLayer() {
  const preset = LAYER_PRESETS.find((item) => item.type === newLayerType.value)
  if (!preset) return
  const used = new Set(map.value?.layers.map((layer) => layer.id) ?? [])
  let index = 1
  let id = `${preset.type}-${index}`
  while (used.has(id)) {
    index += 1
    id = `${preset.type}-${index}`
  }
  pushUndo()
  mutate((current) => ({
    ...current,
    layers: [
      ...current.layers,
      {
        id,
        name: `${preset.name} ${index}`,
        type: preset.type,
        elevation: 0,
        visible: true,
        opacity: preset.type === 'collision' ? 0.5 : 1,
        tiles: [],
      },
    ],
  }))
  activeLayerId.value = id
}

async function deleteLayer(layer: MapLayer) {
  if (!map.value || map.value.layers.length <= 1) return
  const confirmed = await confirmDialog({
    title: '删除图层',
    message: `「${layer.name}」中的地块会一起删除。可以用 Ctrl+Z 撤销。`,
    confirmText: '删除图层',
    tone: 'danger',
  })
  if (!confirmed) return
  pushUndo()
  mutate((current) => ({
    ...current,
    layers: current.layers.filter((item) => item.id !== layer.id),
  }))
  if (activeLayerId.value === layer.id) {
    activeLayerId.value = map.value.layers.find((item) => item.id !== layer.id)?.id ?? 'ground'
  }
}

function onTileSelect(stamp: TileStamp) {
  tileStamp.value = stamp
  const { set, tile } = stamp
  const layer = activeLayer.value
  if (!layer?.autotile) return
  if (layer.autotile.set !== set) {
    pushUndo()
    mutate((current) => ({
      ...current,
      layers: current.layers.map((item) =>
        item.id === layer.id && item.autotile
          ? { ...item, autotile: { ...item.autotile, set } }
          : item,
      ),
    }))
    return
  }
  const tileset = map.value?.tilesets[set]
  if (!tileset || tile + autotileCount(layer.autotile.mode) > tileset.tileCount) return
  mutate((current) => ({
    ...current,
    layers: current.layers.map((item) =>
      item.id === layer.id && item.autotile
        ? { ...item, autotile: { ...item.autotile, base: tile } }
        : item,
    ),
  }))
}

function setSetting<K extends keyof GameMap['settings']>(key: K, value: GameMap['settings'][K]) {
  mutate((current) => ({ ...current, settings: { ...current.settings, [key]: value } }))
}

/** 切换视角只改显示与导出方式，不移动任何格数据。 */
async function setOrientation(event: Event) {
  const select = event.target as HTMLSelectElement
  const next = select.value === 'isometric' ? 'isometric' : 'orthogonal'
  const current = map.value
  if (!current) return
  if ((current.orientation ?? 'orthogonal') === next) return
  const ok = await confirmDialog({
    title: '切换地图视角',
    message: '只改变显示与导出方式，不会移动瓦片、对象或高度数据。等距地图需要 2:1 菱形图集；方形图集会被拉伸，建议替换。',
    confirmText: '切换',
  })
  if (!ok) {
    select.value = current.orientation ?? 'orthogonal'
    return
  }
  pushUndo()
  map.value = { ...current, orientation: next }
  markDirty()
}

function setProp(key: string, value: string) {
  const object = selectedObject.value
  if (!object) return
  patchObject({ properties: { ...(object.properties ?? {}), [key]: value } })
}

function removeProp(key: string) {
  const object = selectedObject.value
  if (!object) return
  const next = { ...(object.properties ?? {}) }
  delete next[key]
  patchObject({ properties: next })
}

async function addProp() {
  const key = await promptDialog({
    title: '添加自定义属性',
    message: '属性名会写入对象数据，并原样导出到 Tiled 与 Godot。',
    placeholder: '例如 item、event',
  })
  if (!key) return
  setProp(key, '')
}

async function exportNow() {
  if (!map.value) return
  // 导出读取磁盘上的地图，先把未保存的改动写下来。
  await saveNow()
  const result = await store.exportMap(map.value.id, exportFormat.value)
  if (result) exportResult.value = result
}

function onKeyDown(event: KeyboardEvent) {
  if (modalStackSize() > 0 || stitchOpen.value) return
  const target = event.target as HTMLElement | null
  if (target && ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName)) return
  if (outpaintPreviewOpen.value || store.outpaintAdopting) return
  // 模态对话框占有键盘；编辑器快捷键不应在它们背后触发。
  if (newMapOpen.value) {
    if (event.key === 'Escape') newMapOpen.value = false
    return
  }
  const mod = event.ctrlKey || event.metaKey
  if (mod && event.key.toLowerCase() === 'z') {
    event.preventDefault()
    if (event.shiftKey) redo()
    else undo()
    return
  }
  if (mod && event.key.toLowerCase() === 'y') {
    event.preventDefault()
    redo()
    return
  }
  if (mod && event.key.toLowerCase() === 's') {
    event.preventDefault()
    void saveNow()
    return
  }
  if ((event.key === 'Delete' || event.key === 'Backspace') && selectedObject.value) {
    event.preventDefault()
    deleteSelectedObject()
    return
  }
  if (previewing.value) return
  // 网格用 Shift+G：单独 G 已经是填充，两者不能抢同一个键。
  // 必须先判 Shift，否则 G 会先被填充分支吃掉。
  if (event.shiftKey && event.key.toLowerCase() === 'g') {
    event.preventDefault()
    showGrid.value = !showGrid.value
    return
  }
  // 与像素编辑器同一套单键：G 是填充，F 是适应窗口。
  const shortcuts: Record<string, MapTool> = {
    b: 'brush',
    e: 'eraser',
    g: 'bucket',
    r: 'rect',
    i: 'eyedropper',
    c: 'collision',
    v: 'object',
    ...(isIsometric.value ? { h: 'height' as MapTool } : {}),
  }
  const next = shortcuts[event.key.toLowerCase()]
  if (next) {
    event.preventDefault()
    tool.value = next
    return
  }
  if (event.key.toLowerCase() === 'f') {
    event.preventDefault()
    canvasRef.value?.fit()
  }
}

watch(
  () => store.maps,
  (list) => {
    if (!map.value && !loading.value && list.length > 0) void openMap(list[0].id)
  },
)

onMounted(() => {
  window.addEventListener('keydown', onKeyDown)
  store.setLeaveGuard(async () => !store.outpaintAdopting && !store.mapStitchBusy && (!dirty.value || confirmDiscardMap()))
  const requestedName = store.consumeNewMapName()
  if (requestedName) {
    newName.value = requestedName
    newMapOpen.value = true
  }
  const projectTile = store.session?.project.settings.tileSize
  if (projectTile && (TILE_SIZE_OPTIONS as readonly number[]).includes(projectTile)) {
    newTileSize.value = projectTile
  }
  // 优先打开跳转指定的地图，其次是上次停留的那张，最后才落到列表第一张。
  const focused = store.consumeFocus('map')
  const remembered = readView<string>(LAST_MAP_KEY)
  const first =
    (focused ? store.maps.find((summary) => summary.id === focused) : undefined) ??
    (remembered ? store.maps.find((summary) => summary.id === remembered) : undefined) ??
    store.maps[0]
  // 没有地图时显示空状态；创建地图仍由用户决定。
  if (first) void openMap(first.id)
})

// 本页已打开时，命令面板也可以指定一张地图。
watch(
  () => store.focusRequest,
  async () => {
    const id = store.consumeFocus('map')
    if (!id) return
    if (map.value?.id !== id) await openMap(id)
    if (map.value?.id === id && store.aiJobs.some((job) => job.mapId === id && job.mapPurpose === 'stitch')) await openStitch()
  },
)

onBeforeUnmount(() => {
  mapPageAlive = false
  ++outpaintPreviewRequest
  stopInspectorResize()
  saveMapView()
  window.removeEventListener('keydown', onKeyDown)
  store.setLeaveGuard(null)
})

</script>

<template>
  <div v-if="!stitchOpen" class="flex h-full min-h-0 bg-canvas" :inert="store.outpaintAdopting || undefined">
    <aside
      class="flex shrink-0 flex-col border-r border-line bg-panel/70 transition-[width]"
      :class="listOpen ? 'w-[168px]' : 'w-11'"
    >
      <div
        v-if="listOpen"
        class="flex items-center gap-1 border-b border-line-soft px-2 py-2"
      >
        <button type="button" class="pb-icon-btn size-7" title="收起地图列表" @click="listOpen = false">
          <PanelLeftClose :size="13" />
        </button>
        <span class="min-w-0 flex-1 truncate px-1 text-xs font-semibold text-ink">地图</span>
        <button type="button" class="pb-icon-btn size-7" title="新建地图" @click="newMapOpen = true">
          <Plus :size="14" />
        </button>
      </div>
      <div v-else class="flex flex-col items-center gap-1 py-2">
        <button
          type="button"
          class="pb-icon-btn size-7"
          title="展开地图列表"
          @click="listOpen = true"
        >
          <PanelLeftOpen :size="13" />
        </button>
      </div>
      <div v-if="listOpen" class="min-h-0 flex-1 space-y-1 overflow-y-auto p-2">
        <button
          v-for="summary in store.maps"
          :key="summary.id"
          type="button"
          class="w-full rounded-lg border px-2.5 py-2 text-left transition-colors"
          :class="
            map?.id === summary.id
              ? 'border-accent/50 bg-accent/10'
              : 'border-transparent hover:bg-panel-2'
          "
          @click="openMap(summary.id)"
        >
          <div class="truncate text-xs font-medium text-ink">{{ summary.name }}</div>
          <div class="mt-0.5 font-mono text-[10px] text-faint">
            {{ summary.width }}×{{ summary.height }} · {{ summary.tileSize }}px
          </div>
        </button>
        <div v-if="loading" class="px-2 py-3 text-[11px] text-faint">读取地图…</div>
        <div v-if="store.maps.length === 0 && !loading" class="px-2 py-3 text-[11px] text-faint">
          还没有地图，点击右上角新建。
        </div>
      </div>
      <div v-if="map && listOpen" class="border-t border-line-soft p-2">
        <button
          type="button"
          class="pb-btn pb-btn-ghost w-full justify-start px-2 py-1.5 text-[11px] text-muted hover:text-danger"
          @click="deleteMap(map.id)"
        >
          <Trash2 :size="13" />
          删除地图
        </button>
      </div>
    </aside>

    <div class="flex min-w-0 flex-1 flex-col">
      <div v-if="map" class="pb-editor-bar gap-1">
        <div class="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto">
        <button
          v-for="item in visibleTools"
          :key="item.id"
          type="button"
          class="pb-icon-btn size-8"
          :class="tool === item.id ? 'pb-tool-active' : ''"
          :title="item.title"
          @click="tool = item.id"
        >
          <component :is="item.icon" :size="15" />
        </button>
        <span class="mx-1 h-5 w-px bg-line" />
        <button
          type="button"
          class="pb-btn h-8 shrink-0 px-2.5 py-0 text-xs whitespace-nowrap"
          :class="previewing ? 'pb-tool-active' : ''"
          @click="previewing = !previewing"
        >
          <X v-if="previewing" :size="13" />
          <Play v-else :size="13" />
          {{ previewing ? '退出预览' : '行走预览' }}
        </button>
        </div>
        <div class="ml-2 flex shrink-0 items-center gap-1">
          <button
            type="button"
            class="pb-btn h-8 shrink-0 px-2.5 py-0 text-xs whitespace-nowrap"
            :disabled="saving === 'pending' || !dirty"
            :title="dirty ? '把当前地图写回磁盘 (Ctrl+S)' : '没有需要保存的改动'"
            @click="saveNow()"
          >
            <Save :size="13" />
            {{ saving === 'pending' ? '保存中' : '保存' }}
          </button>
          <select v-model="exportFormat" class="pb-input h-8 w-[92px] shrink-0 px-2 text-xs" title="导出格式">
            <option value="tiled">Tiled</option>
            <option value="godot">Godot</option>
            <option value="all">两者</option>
          </select>
          <button type="button" class="pb-btn pb-btn-primary h-8 shrink-0 px-2.5 py-0 text-xs whitespace-nowrap" @click="exportNow()">
            <Download :size="13" />
            导出
          </button>
        </div>
      </div>

      <div class="relative flex min-h-0 flex-1">
        <div class="relative min-w-0 flex-1">
          <div
            v-if="map && (outpaintBusy || outpaintSubmitting)"
            class="pointer-events-none absolute top-3 left-1/2 z-10 -translate-x-1/2 rounded-lg border border-accent/40 bg-panel/90 px-3 py-1.5 text-[11px] text-accent shadow-lg backdrop-blur"
          >
            <span class="inline-flex items-center gap-1.5">
              <Sparkles :size="12" />
              AI 扩边{{ activeOutpaintJob ? ` ${activeOutpaintJob.progress}% · ${activeOutpaintJob.stage}` : '准备中…' }}
            </span>
          </div>
          <button
            v-if="map && !inspectorOpen"
            type="button"
            class="pb-icon-btn absolute top-2 right-2 z-10"
            title="展开属性面板"
            @click="inspectorOpen = true"
          >
            <PanelRightOpen :size="14" />
          </button>
          <MapCanvas
            v-if="map"
            ref="canvasRef"
            :map="map"
            :tool="tool"
            :images="images"
            :show-grid="showGrid"
            :selected-object-id="selectedObjectId"
            :preview="previewing"
            :rect-fill="rectFill"
            :pixel-perfect="pixelPerfect"
            :brush-size="brushSize"
            :stamp="tileStamp"
            @begin-stroke="onBeginStroke"
            @paint="onPaint"
            @erase="onErase"
            @fill="onFill"
            @replace="onReplace"
            @collision="onCollision"
            @height="onHeight"
            @pick="onPick"
            @select-object="onSelectObject"
            @add-object="onAddObject"
            @move-object="onMoveObject"
            @zoom="zoom = $event"
            @cursor="cursorCell = $event"
            @exit-preview="previewing = false"
            @expand="applyEdgeExpand"
          />
          <div v-else class="flex h-full items-center justify-center">
            <div class="pb-panel max-w-sm p-5 text-center">
              <MapIcon :size="22" class="mx-auto text-accent" />
              <p class="mt-2 text-sm font-medium text-ink">还没有打开地图</p>
              <p class="mt-1 text-xs leading-relaxed text-faint">
                先让 AI 生成一整张地图，或新建空白地图直接开画。
              </p>
              <div class="mt-3 flex flex-wrap justify-center gap-2">
                <button
                  type="button"
                  class="pb-btn pb-btn-primary text-xs"
                  @click="generateWholeMap()"
                >
                  <Sparkles :size="13" />
                  AI 生成地图
                </button>
                <button type="button" class="pb-btn text-xs" @click="newMapOpen = true">
                  <Plus :size="13" />
                  新建空白地图
                </button>
              </div>
            </div>
          </div>
          <!-- 视图控制浮在画布上，和像素编辑器的悬浮工具条保持一致。 -->
          <div
            v-if="map && !previewing"
            class="absolute bottom-3 left-1/2 z-10 flex -translate-x-1/2 items-center gap-0.5 rounded-xl border border-line bg-panel/90 px-1.5 py-1 shadow-lg shadow-black/50 ring-1 ring-white/[0.04] backdrop-blur-md"
          >
            <button
              type="button"
              :class="VIEW_BTN"
              :disabled="undoCount === 0"
              title="撤销 Ctrl+Z"
              @click="undo"
            >
              <Undo2 :size="14" />
            </button>
            <button
              type="button"
              :class="VIEW_BTN"
              :disabled="redoCount === 0"
              title="重做 Ctrl+Y"
              @click="redo"
            >
              <Redo2 :size="14" />
            </button>
            <span class="mx-0.5 h-4 w-px shrink-0 bg-line" />
            <button type="button" :class="VIEW_BTN" title="缩小 (-)" @click="canvasRef?.zoomOut()">
              <ZoomOut :size="14" />
            </button>
            <span class="w-11 text-center font-mono text-[10px] tabular-nums text-muted">
              {{ Math.round(zoom * 100) }}%
            </span>
            <button type="button" :class="VIEW_BTN" title="放大 (+)" @click="canvasRef?.zoomIn()">
              <ZoomIn :size="14" />
            </button>
            <span class="mx-0.5 h-4 w-px shrink-0 bg-line" />
            <button
              type="button"
              :class="VIEW_BTN"
              title="适应窗口 (F)：把整张地图缩放并居中"
              @click="canvasRef?.fit()"
            >
              <ViewFitIcon :size="14" />
            </button>
            <button
              type="button"
              :class="[VIEW_BTN, showGrid ? 'bg-accent/10 text-accent hover:text-accent' : '']"
              :title="showGrid ? '隐藏网格 (Shift G)' : '显示网格 (Shift G)'"
              @click="showGrid = !showGrid"
            >
              <Grid3x3 :size="14" />
            </button>
          </div>
          <p v-if="mapError" class="absolute top-2 left-2 rounded bg-danger/15 px-2 py-1 text-[11px] text-danger">
            {{ mapError }}
          </p>
        </div>

        <div
          v-if="map && inspectorOpen"
          class="w-1.5 shrink-0 cursor-col-resize transition-colors hover:bg-accent/30"
          title="拖动调整属性面板宽度，双击复位"
          @pointerdown="startInspectorResize"
          @dblclick="resetInspectorWidth"
        />
        <aside
          v-if="map && inspectorOpen"
          class="flex shrink-0 flex-col border-l border-line bg-panel/50"
          :style="{ width: `${inspectorWidth}px` }"
        >
          <div class="flex h-9 shrink-0 items-center gap-2 border-b border-line px-2">
            <div class="pb-segmented" role="tablist" aria-label="属性面板分页">
              <button
                v-for="tab in INSPECTOR_TABS"
                :key="tab.id"
                type="button"
                role="tab"
                class="pb-segmented-item"
                :class="inspectorTab === tab.id ? '!bg-accent/15 !text-accent' : ''"
                :aria-selected="inspectorTab === tab.id"
                @click="inspectorTab = tab.id"
              >
                {{ tab.label }}
              </button>
            </div>
            <button
              type="button"
              class="pb-icon-btn ml-auto size-6"
              title="收起属性面板"
              @click="inspectorOpen = false"
            >
              <PanelRightClose :size="13" />
            </button>
          </div>
          <div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-3">
            <section v-if="inspectorTab === 'layers'">
              <div class="flex items-center justify-between">
                <span
                  class="flex items-center gap-1.5 pb-label"
                  :title="
                    activeLayer?.type === 'light'
                      ? '光图层用柔光瓦片绘制，按 screen 叠加发光。隐藏本图层即可关闭光效。'
                      : undefined
                  "
                >
                  <Layers :size="13" class="text-accent" />
                  图层
                </span>
                <span class="font-mono text-[10px] text-faint">{{ map?.layers.length ?? 0 }}</span>
              </div>
              <div>
              <div class="mt-2 space-y-1">
                <div
                  v-for="layer in displayLayers"
                  :key="layer.id"
                  class="rounded-md border px-2 py-1.5 transition-colors"
                  :class="
                    layer.id === activeLayerId
                      ? 'border-accent/50 bg-accent/10'
                      : 'border-line bg-panel-2/40 hover:border-accent/25'
                  "
                >
                  <div class="flex items-center gap-1.5">
                    <button
                      type="button"
                      class="shrink-0 text-muted hover:text-ink"
                      :title="layer.visible ? '隐藏图层' : '显示图层'"
                      :aria-label="`${layer.visible ? '隐藏' : '显示'}图层「${layer.name}」`"
                      @click="toggleLayerVisible(layer)"
                    >
                      <Eye v-if="layer.visible" :size="12" />
                      <EyeOff v-else :size="12" />
                    </button>
                    <button
                      type="button"
                      class="min-w-0 flex-1 truncate text-left text-[11px] text-ink"
                      @click="selectLayer(layer.id)"
                    >
                      {{ layer.name }}
                    </button>
                    <span
                      v-if="layer.name !== layerTypeLabel(layer.type)"
                      class="shrink-0 rounded bg-panel-3/70 px-1 text-[9px] text-faint"
                    >
                      {{ layerTypeLabel(layer.type) }}
                    </span>
                    <div v-if="layer.id === activeLayerId" class="flex shrink-0 items-center gap-0.5">
                      <button
                        type="button"
                        class="pb-icon-btn size-5 disabled:opacity-35"
                        :disabled="map.layers[map.layers.length - 1]?.id === layer.id"
                        title="上移一层（绘制更晚）"
                        @click.stop="moveLayer(layer, 1)"
                      >
                        <ArrowUp :size="11" />
                      </button>
                      <button
                        type="button"
                        class="pb-icon-btn size-5 disabled:opacity-35"
                        :disabled="map.layers[0]?.id === layer.id"
                        title="下移一层（绘制更早）"
                        @click.stop="moveLayer(layer, -1)"
                      >
                        <ArrowDown :size="11" />
                      </button>
                      <button
                        type="button"
                        class="pb-icon-btn size-5 text-danger disabled:opacity-35"
                        :disabled="map.layers.length <= 1"
                        title="删除图层"
                        @click.stop="deleteLayer(layer)"
                      >
                        <Trash2 :size="11" />
                      </button>
                    </div>
                  </div>
                </div>
              </div>
              <div class="mt-2 flex items-center gap-1">
                <select v-model="newLayerType" class="pb-input pb-input-xs flex-1">
                  <option v-for="preset in LAYER_PRESETS" :key="preset.type" :value="preset.type">
                    {{ preset.name }}
                  </option>
                </select>
                <button type="button" class="pb-icon-btn size-7" title="添加图层" @click="addLayer">
                  <Plus :size="13" />
                </button>
              </div>
              <div v-if="activeLayer" class="mt-2 space-y-1.5">
                <label class="pb-field">
                  <span class="pb-field-label">名称</span>
                  <input
                    :value="activeLayer.name"
                    class="pb-input pb-input-xs min-w-0 flex-1"
                    maxlength="40"
                    aria-label="图层名称"
                    @change="renameLayer(activeLayer, ($event.target as HTMLInputElement).value)"
                  />
                </label>
                <label class="pb-field">
                  <span class="pb-field-label">高程</span>
                  <input
                    :value="activeLayer.elevation"
                    type="number"
                    min="0"
                    max="16"
                    class="pb-input pb-input-xs w-16 font-mono"
                    title="每级 {{ map?.settings.heightStep ?? 16 }}px"
                    aria-label="图层高程"
                    @change="setLayerElevation(activeLayer, Number(($event.target as HTMLInputElement).value))"
                  />
                  <span class="text-[10px] text-faint">级</span>
                </label>
                <div class="pb-field">
                  <span class="pb-field-label">不透明度</span>
                  <input
                    :value="activeLayer.opacity"
                    type="range"
                    min="0.05"
                    max="1"
                    step="0.05"
                    class="min-w-0 flex-1 accent-[var(--color-accent)]"
                    aria-label="图层不透明度"
                    @change="setLayerOpacity(activeLayer, Number(($event.target as HTMLInputElement).value))"
                  />
                  <span class="w-8 shrink-0 text-right font-mono text-[10px] text-faint">
                    {{ Math.round(activeLayer.opacity * 100) }}%
                  </span>
                </div>
              </div>
              </div>
            </section>

            <section v-if="inspectorTab === 'draw' && map && activeLayer && (tool === 'brush' || tool === 'eraser' || tool === 'rect' || tool === 'bucket')">
              <div
                class="pb-label"
                :title="
                  tool === 'bucket'
                    ? '单击填充连通区，Shift 单击替换同款瓦片'
                    : tool === 'brush'
                      ? '按住左键画；右键用当前背景瓦片擦除'
                      : undefined
                "
              >
                绘制
              </div>
              <div class="pb-field mt-2">
                <span class="pb-field-label">对称</span>
                <div class="pb-segmented min-w-0 flex-1">
                  <button
                    v-for="option in SYMMETRY_OPTIONS"
                    :key="option.id"
                    type="button"
                    class="pb-segmented-item flex-1 px-1 py-0.5 text-center text-[10px]"
                    :class="symmetry === option.id ? 'pb-segmented-item-active' : ''"
                    :aria-pressed="symmetry === option.id"
                    @click="symmetry = option.id"
                  >
                    {{ option.label }}
                  </button>
                </div>
              </div>
              <div
                v-if="(tool === 'brush' || tool === 'eraser') && !stampIsMulti"
                class="mt-2 flex items-center gap-1.5 rounded-md border border-line bg-panel-2/60 px-2 py-1"
              >
                <span class="shrink-0 text-[10px] text-faint">粗细</span>
                <input
                  type="range"
                  min="0"
                  :max="BRUSH_SIZES.length - 1"
                  step="1"
                  class="min-w-0 flex-1 accent-[var(--color-accent)]"
                  :value="brushSizeIndex"
                  title="笔刷粗细"
                  aria-label="笔刷粗细"
                  @input="setBrushSizeFromSlider"
                />
                <span class="w-8 shrink-0 text-center font-mono text-[10px] text-ink">{{ brushSize }} 格</span>
                <button
                  type="button"
                  class="pb-icon-btn size-6 disabled:opacity-35"
                  :class="pixelPerfect && tool === 'brush' ? 'pb-tool-active' : ''"
                  :disabled="tool !== 'brush'"
                  :title="
                    tool === 'brush'
                      ? '像素完美手绘：转角不重复落格，笔画保持一格宽'
                      : '像素完美只在画笔手绘时生效'
                  "
                  :aria-pressed="pixelPerfect && tool === 'brush'"
                  @click="pixelPerfect = !pixelPerfect"
                >
                  <Sparkles :size="13" />
                </button>
              </div>
              <div class="mt-2 flex flex-wrap items-center gap-3 text-[11px] text-muted">
                <span
                  v-if="stampIsMulti && (tool === 'brush' || tool === 'eraser')"
                  class="text-[10px] leading-4 text-faint"
                >
                  选区 {{ tileStamp.width }}×{{ tileStamp.height }}，按整片落笔
                  <button
                    type="button"
                    class="ml-1 underline underline-offset-2 hover:text-ink"
                    title="恢复为单块瓦片"
                    @click="selectTile(tileStamp.set, tileStamp.tile)"
                  >
                    重置
                  </button>
                </span>
                <button
                  v-if="tool === 'rect'"
                  type="button"
                  class="pb-toggle"
                  :class="rectFill ? 'pb-toggle-active' : ''"
                  :aria-pressed="rectFill"
                  @click="rectFill = !rectFill"
                >
                  <span>填充形状</span>
                  <span class="font-mono">{{ rectFill ? '开' : '关' }}</span>
                </button>
              </div>
            </section>

            <section v-if="inspectorTab === 'draw' && map && activeLayer && activeLayer.type !== 'collision'">
              <div class="flex items-center justify-between">
                <div class="pb-label">图集与瓦片</div>
                <button
                  type="button"
                  class="pb-chip flex items-center gap-1 px-1.5 py-0.5 text-[10px]"
                  title="添加或移除图集"
                  @click="tilesetManagerOpen = true"
                >
                  <Settings2 :size="10" />
                  管理
                </button>
              </div>
              <div class="mt-2 grid grid-cols-3 gap-1">
                <button
                  v-for="tab in tilesetTabs"
                  :key="tab.set.id"
                  type="button"
                  class="pb-chip w-full truncate px-1.5 py-0.5 text-[10px]"
                  :class="tab.index === tilesetIndex ? 'border-accent text-accent' : ''"
                  :title="`${tab.fullName} · ${tab.set.columns} 列 · ${tab.set.tileCount} 格`"
                  @click="selectTileset(tab.index)"
                >
                  {{ tab.name }}
                </button>
              </div>
              <div v-if="map.tilesets.length === 0" class="mt-2 rounded-md border border-danger/30 bg-danger/10 p-2 text-[10px] leading-4 text-danger">
                这张地图还没有图集。
                <button
                  type="button"
                  class="ml-1 text-accent underline"
                  @click="tilesetManagerOpen = true"
                >
                  添加图集
                </button>
              </div>
              <div v-else class="mt-2">
                <TilePicker
                  :map="map"
                  :tileset-index="tilesetIndex"
                  :images="images"
                  :selected="tileSel"
                  :stamp="tileStamp"
                  @select="onTileSelect"
                />
              </div>
            </section>

            <section v-if="inspectorTab === 'draw' && map && tool === 'object'">
              <div
                class="pb-label"
                title="单击空白处新增，拖动调整位置，Delete 删除选中对象。"
              >
                放置对象
              </div>
              <select v-model="objectKind" class="pb-input pb-input-xs mt-2">
                <option v-for="[kind, label] in OBJECT_KINDS" :key="kind" :value="kind">
                  {{ label }}
                </option>
              </select>
            </section>

            <section v-if="inspectorTab === 'draw' && selectedObject">
              <div class="flex items-center justify-between">
                <div class="pb-label">对象属性</div>
                <button
                  type="button"
                  class="text-faint hover:text-danger"
                  title="删除对象"
                  @click="deleteSelectedObject()"
                >
                  <Trash2 :size="13" />
                </button>
              </div>
              <div class="mt-2 space-y-1.5">
                <label class="block text-[10px] text-faint">名称</label>
                <input
                  :value="selectedObject.name"
                  class="pb-input pb-input-xs"
                  @input="patchObject({ name: ($event.target as HTMLInputElement).value })"
                />
                <label class="block text-[10px] text-faint">类型</label>
                <select
                  :value="selectedObject.kind"
                  class="pb-input pb-input-xs"
                  @change="patchObject({ kind: ($event.target as HTMLSelectElement).value as MapObjectKind })"
                >
                  <option v-for="[kind, label] in OBJECT_KINDS" :key="kind" :value="kind">
                    {{ label }}
                  </option>
                </select>
                <label class="block text-[10px] text-faint">素材</label>
                <select
                  :value="selectedObject.assetId ?? ''"
                  class="pb-input pb-input-xs"
                  title="给对象指定一张素材图；留空显示色块"
                  @change="setObjectAsset(($event.target as HTMLSelectElement).value)"
                >
                  <option value="">无（色块）</option>
                  <option v-for="asset in objectAssets" :key="asset.id" :value="asset.id">
                    {{ asset.name }}
                  </option>
                </select>
                <div class="grid grid-cols-4 gap-1">
                  <div v-for="field in ['x', 'y', 'w', 'h'] as const" :key="field">
                    <label class="block text-[10px] text-faint">{{ field }}</label>
                    <input
                      :value="selectedObject[field]"
                      type="number"
                      step="0.5"
                      class="pb-input pb-input-xs font-mono"
                      @change="patchNumberField(field, Number(($event.target as HTMLInputElement).value))"
                    />
                  </div>
                </div>
                <div class="grid grid-cols-2 gap-1">
                  <button
                    type="button"
                    class="pb-toggle px-1.5"
                    :class="selectedObject.ySort ? 'pb-toggle-active' : ''"
                    :aria-pressed="selectedObject.ySort"
                    @click="patchObject({ ySort: !selectedObject.ySort })"
                  >
                    <span>Y 排序</span>
                    <span class="font-mono">{{ selectedObject.ySort ? '开' : '关' }}</span>
                  </button>
                  <button
                    type="button"
                    class="pb-toggle px-1.5"
                    :class="selectedObject.solid ? 'pb-toggle-active' : ''"
                    :aria-pressed="selectedObject.solid"
                    @click="patchObject({ solid: !selectedObject.solid })"
                  >
                    <span>碰撞</span>
                    <span class="font-mono">{{ selectedObject.solid ? '开' : '关' }}</span>
                  </button>
                  <button
                    type="button"
                    class="pb-toggle px-1.5"
                    :class="selectedObject.roofFade ? 'pb-toggle-active' : ''"
                    :aria-pressed="selectedObject.roofFade"
                    @click="patchObject({ roofFade: !selectedObject.roofFade })"
                  >
                    <span>屋檐淡出</span>
                    <span class="font-mono">{{ selectedObject.roofFade ? '开' : '关' }}</span>
                  </button>
                  <div class="flex items-center gap-1">
                    <span class="text-[10px] text-faint">高程</span>
                    <input
                      :value="selectedObject.elevation"
                      type="number"
                      min="0"
                      max="16"
                      class="pb-input h-6 w-14 py-0 font-mono text-[10px]"
                      @change="patchNumberField('elevation', Number(($event.target as HTMLInputElement).value))"
                    />
                    <button
                      v-if="isIsometric"
                      type="button"
                      class="pb-btn h-6 px-1.5 text-[10px]"
                      title="把对象高程设为脚底所在地形的高度，让对象贴合高台"
                      @click="snapObjectToGround()"
                    >
                      贴地
                    </button>
                  </div>
                </div>
                <div class="flex items-center justify-between pt-1">
                  <span class="text-[10px] font-medium text-muted">自定义属性</span>
                  <button type="button" class="text-[10px] text-accent" @click="addProp()">+ 添加</button>
                </div>
                <div
                  v-for="[key, value] in objectProperties"
                  :key="key"
                  class="flex items-center gap-1"
                >
                  <input :value="key" readonly class="pb-input h-6 w-20 py-0 font-mono text-[10px] text-muted" />
                  <input
                    :value="value"
                    class="pb-input h-6 flex-1 py-0 text-[10px]"
                    @change="setProp(key, ($event.target as HTMLInputElement).value)"
                  />
                  <button type="button" class="text-faint hover:text-danger" @click="removeProp(key)">
                    <X :size="11" />
                  </button>
                </div>
                <div class="pt-1 font-mono text-[10px] text-faint">
                  深度 {{ selectedDepth.toFixed(0) }} px
                </div>
              </div>
            </section>

            <section v-if="inspectorTab === 'map' && map">
              <div class="flex items-center justify-between">
                <span class="flex items-center gap-1.5 pb-label">
                  <Maximize2 :size="13" class="text-accent" />
                  扩展画布
                </span>
                <span class="font-mono text-[10px] text-faint">{{ map.width }}×{{ map.height }}</span>
              </div>

              <!-- 十字方向：四边各自加减，中间显示扩展后的尺寸 -->
              <div class="mt-2 grid grid-cols-3 items-end gap-1">
                <span />
                <label class="block text-center">
                  <span class="block text-[10px] text-faint">上</span>
                  <span class="mt-0.5 flex items-center gap-0.5">
                    <button type="button" class="pb-icon-btn size-5" title="上边减一格" @click="bumpEdge('top', -1)">−</button>
                    <input v-model.number="expandEdges.top" type="number" min="0" max="256" aria-label="向上扩展格数" class="pb-input pb-input-xs min-w-0 flex-1 px-0.5 text-center font-mono" />
                    <button type="button" class="pb-icon-btn size-5" title="上边加一格" @click="bumpEdge('top', 1)">+</button>
                  </span>
                </label>
                <span />

                <label class="block text-center">
                  <span class="block text-[10px] text-faint">左</span>
                  <span class="mt-0.5 flex items-center gap-0.5">
                    <button type="button" class="pb-icon-btn size-5" title="左边减一格" @click="bumpEdge('left', -1)">−</button>
                    <input v-model.number="expandEdges.left" type="number" min="0" max="256" aria-label="向左扩展格数" class="pb-input pb-input-xs min-w-0 flex-1 px-0.5 text-center font-mono" />
                    <button type="button" class="pb-icon-btn size-5" title="左边加一格" @click="bumpEdge('left', 1)">+</button>
                  </span>
                </label>
                <div class="flex flex-col items-center justify-center rounded-md border border-line-soft bg-canvas/50 px-1 py-1">
                  <span class="font-mono text-[11px] font-medium text-ink">{{ expandPreview.w }}×{{ expandPreview.h }}</span>
                  <span class="text-[9px] text-faint">扩展后</span>
                </div>
                <label class="block text-center">
                  <span class="block text-[10px] text-faint">右</span>
                  <span class="mt-0.5 flex items-center gap-0.5">
                    <button type="button" class="pb-icon-btn size-5" title="右边减一格" @click="bumpEdge('right', -1)">−</button>
                    <input v-model.number="expandEdges.right" type="number" min="0" max="256" aria-label="向右扩展格数" class="pb-input pb-input-xs min-w-0 flex-1 px-0.5 text-center font-mono" />
                    <button type="button" class="pb-icon-btn size-5" title="右边加一格" @click="bumpEdge('right', 1)">+</button>
                  </span>
                </label>

                <span />
                <label class="block text-center">
                  <span class="block text-[10px] text-faint">下</span>
                  <span class="mt-0.5 flex items-center gap-0.5">
                    <button type="button" class="pb-icon-btn size-5" title="下边减一格" @click="bumpEdge('bottom', -1)">−</button>
                    <input v-model.number="expandEdges.bottom" type="number" min="0" max="256" aria-label="向下扩展格数" class="pb-input pb-input-xs min-w-0 flex-1 px-0.5 text-center font-mono" />
                    <button type="button" class="pb-icon-btn size-5" title="下边加一格" @click="bumpEdge('bottom', 1)">+</button>
                  </span>
                </label>
                <span />
              </div>

              <div class="mt-1.5 flex items-center gap-1">
                <button type="button" class="pb-btn h-6 px-2 py-0 text-[10px]" @click="bumpAllEdges(1)">四周 +1</button>
                <button type="button" class="pb-btn h-6 px-2 py-0 text-[10px]" @click="bumpAllEdges(4)">+4</button>
                <button type="button" class="pb-btn h-6 px-2 py-0 text-[10px]" @click="bumpAllEdges(8)">+8</button>
                <button type="button" class="pb-btn pb-btn-ghost h-6 px-2 py-0 text-[10px]" @click="resetExpandEdges()">清零</button>
              </div>

              <button
                type="button"
                class="pb-toggle mt-2"
                :class="extendTerrain ? 'pb-toggle-active' : ''"
                :aria-pressed="extendTerrain"
                :title="
                  extendTerrain
                    ? '开启：用边界外的同款地形铺满新格子。点击关闭，新格子留空由你自己画。'
                    : '关闭：新格子留空，需要自己画。点击开启，用边界外的同款地形铺满。'
                "
                @click="extendTerrain = !extendTerrain"
              >
                <span>沿用边界地形填充新区域</span>
                <span class="font-mono">{{ extendTerrain ? '开' : '关' }}</span>
              </button>

              <div class="mt-2 flex items-center gap-1">
                <button
                  type="button"
                  class="pb-btn h-7 flex-1 py-0 text-[11px]"
                  :disabled="expanding"
                  @click="applyExpand()"
                >
                  <Maximize2 :size="12" />
                  {{ expanding ? '扩展中…' : '扩展画布' }}
                </button>
                <button
                  type="button"
                  class="pb-btn pb-btn-primary h-7 flex-1 py-0 text-[11px]"
                  :disabled="store.mapStitchBusy || !map.tilesets.length || isIsometric"
                  :title="
                    isIsometric
                      ? '等距地图暂不支持地图拼接'
                      : map.tilesets.length
                        ? '以当前地图为中心，逐块生成或上传、检查接缝后拼接'
                        : '先给地图添加图集，才能建立中心快照'
                  "
                  @click="openStitch()"
                >
                  <Sparkles :size="12" />
                  {{ store.mapStitchBusy ? '处理中…' : '地图拼接' }}
                </button>
              </div>
              <p
                v-if="expandNotice"
                class="mt-1 text-[10px] leading-4"
                :class="expandTone === 'error' ? 'text-danger' : 'text-green'"
              >
                {{ expandNotice }}
              </p>
            </section>

            <section v-if="inspectorTab === 'map' && map">
              <div class="pb-label">地图设置</div>
              <div class="mt-2 space-y-2.5">
                <label class="pb-field" title="只改变显示与导出方式，不会移动瓦片、对象或高度数据。">
                  <span class="pb-field-label">视角</span>
                  <select
                    :value="map.orientation ?? 'orthogonal'"
                    class="pb-input pb-input-xs"
                    aria-label="地图视角"
                    @change="setOrientation($event)"
                  >
                    <option value="orthogonal">正交俯视</option>
                    <option value="isometric">45° 等距</option>
                  </select>
                </label>
                <button
                  type="button"
                  class="pb-toggle"
                  :class="map.settings.ySort ? 'pb-toggle-active' : ''"
                  :aria-pressed="map.settings.ySort"
                  title="按对象脚底的 Y 坐标决定前后遮挡：越靠下越靠前。关掉后按对象列表顺序绘制。"
                  @click="setSetting('ySort', !map.settings.ySort)"
                >
                  <span>对象 Y 排序</span>
                  <span class="font-mono">{{ map.settings.ySort ? '开' : '关' }}</span>
                </button>
                <button
                  type="button"
                  class="pb-toggle"
                  :class="map.settings.roofFade ? 'pb-toggle-active' : ''"
                  :aria-pressed="map.settings.roofFade"
                  title="只在行走预览里生效：角色走到屋檐范围时，屋顶图层变半透明。"
                  @click="setSetting('roofFade', !map.settings.roofFade)"
                >
                  <span>行走时屋檐淡出</span>
                  <span class="font-mono">{{ map.settings.roofFade ? '开' : '关' }}</span>
                </button>
                <label class="pb-field" title="图层或对象「高程」每加一级抬升的像素数，导出到引擎时一并写入。">
                  <span class="pb-field-label">每级高差</span>
                  <input
                    :value="map.settings.heightStep"
                    type="number"
                    min="1"
                    max="128"
                    class="pb-input pb-input-xs w-16 font-mono"
                    aria-label="每级高差的像素"
                    @change="setSetting('heightStep', Number(($event.target as HTMLInputElement).value))"
                  />
                  <span class="text-[10px] text-faint">px</span>
                </label>
                <label class="pb-field" title="导出给引擎的环境光颜色（#RRGGBB），不改变编辑器里的画面。">
                  <span class="pb-field-label">环境色</span>
                  <input
                    :value="map.settings.ambient"
                    class="pb-input pb-input-xs w-24 font-mono"
                    aria-label="地图环境色"
                    @change="setSetting('ambient', ($event.target as HTMLInputElement).value)"
                  />
                </label>
              </div>
            </section>
          </div>
        </aside>
      </div>

      <footer
        class="flex h-7 shrink-0 items-center gap-4 border-t border-line bg-panel/70 px-3 font-mono text-[10px] text-faint"
      >
        <span v-if="cursorCell">x {{ cursorCell.x }} · y {{ cursorCell.y }}</span>
        <span v-else>—</span>
        <span v-if="cursorCell && isIsometric && map">高度 {{ heightAt(map, cursorCell.x, cursorCell.y) }}</span>
        <span v-if="map">{{ map.width }}×{{ map.height }} · {{ map.tileSize }}px</span>
        <span v-if="activeLayer">图层 {{ activeLayer.name }}</span>
        <span class="ml-auto">
          <template v-if="saving === 'pending'">正在保存…</template>
          <template v-else-if="saving === 'error'">保存失败</template>
          <template v-else-if="dirty">未保存</template>
          <template v-else-if="lastSaved">已保存 {{ lastSaved }}</template>
        </span>
        <span>{{ tool === 'brush' ? 'B' : tool === 'eraser' ? 'E' : tool === 'bucket' ? 'G' : tool === 'rect' ? 'R' : tool === 'eyedropper' ? 'I' : tool === 'collision' ? 'C' : 'V' }}</span>
      </footer>
    </div>

    <div
      v-if="exportResult"
      class="fixed inset-x-0 bottom-4 mx-auto w-[min(560px,90vw)] rounded-xl border border-line bg-panel p-3 shadow-2xl"
    >
      <div class="flex items-start gap-3">
        <Download :size="16" class="mt-0.5 shrink-0 text-green" />
        <div class="min-w-0 flex-1">
          <div class="text-xs font-medium text-ink">已导出 {{ exportResult.files.length }} 个文件</div>
          <div class="mt-1 truncate font-mono text-[10px] text-faint" :title="exportResult.dir">
            {{ exportResult.dir }}
          </div>
          <div class="mt-1 text-[10px] text-faint">{{ exportResult.files.join(' · ') }}</div>
        </div>
        <button type="button" class="text-faint hover:text-ink" @click="exportResult = null">
          <X :size="14" />
        </button>
      </div>
    </div>

    <div
      v-if="newMapOpen"
      class="fixed inset-0 z-40 flex items-center justify-center bg-canvas/85 p-4 backdrop-blur-sm"
      role="dialog"
      aria-modal="true"
      aria-labelledby="new-map-title"
      @click.self="newMapOpen = false"
    >
      <div class="pb-panel w-full max-w-sm p-5">
        <h2 id="new-map-title" class="text-sm font-semibold text-ink">新建地图</h2>
        <p class="mt-1 text-[11px] text-faint">正交网格 + 3/4 视角贴图，尺寸以格为单位。</p>
        <div class="mt-3 space-y-2">
          <label class="block text-[10px] text-faint">名称</label>
          <input v-model="newName" class="pb-input h-8 text-sm" />
          <div class="grid grid-cols-3 gap-2">
            <div>
              <label class="block text-[10px] text-faint">宽</label>
              <input v-model.number="newWidth" type="number" min="1" max="1024" class="pb-input h-8 font-mono text-xs" />
            </div>
            <div>
              <label class="block text-[10px] text-faint">高</label>
              <input v-model.number="newHeight" type="number" min="1" max="1024" class="pb-input h-8 font-mono text-xs" />
            </div>
            <div>
              <label class="block text-[10px] text-faint">瓦片</label>
              <select v-model.number="newTileSize" class="pb-input h-8 text-xs">
                <option v-for="size in TILE_SIZE_OPTIONS" :key="size" :value="size">{{ size }}px</option>
              </select>
            </div>
          </div>
          <div>
            <label class="block text-[10px] text-faint">视角</label>
            <select v-model="newOrientation" class="pb-input h-8 text-xs">
              <option value="orthogonal">正交俯视</option>
              <option value="isometric">45° 等距</option>
            </select>
            <p class="mt-1 text-[10px] leading-4 text-faint">
              {{ newOrientation === 'isometric'
                ? '等距使用 2:1 菱形图集；暂不支持 AI 扩边、拼接与整图生成。'
                : '正交方格，兼容所有现有地图与图集。' }}
            </p>
          </div>
          </div>
        <div class="mt-4 flex flex-wrap items-center justify-end gap-2">
          <button type="button" class="pb-btn text-xs" @click="newMapOpen = false">取消</button>
          <button type="button" class="pb-btn text-xs" @click="createNewMap()">
            创建空白地图
          </button>
          <button
            type="button"
            class="pb-btn pb-btn-primary text-xs"
            :disabled="newOrientation === 'isometric'"
            :title="newOrientation === 'isometric' ? '等距地图暂不支持 AI 生成整张地图' : undefined"
            @click="generateWholeMap()"
          >
            <Sparkles :size="13" />
            AI 生成整张地图
          </button>
        </div>
      </div>
    </div>
  </div>
    <MapStitchWorkspace
      v-if="stitchOpen && map"
      :map="map"
      :dirty="dirty"
      :source-p-n-g="stitchCenterPNG"
      @close="stitchOpen = false"
      @applied="onStitchApplied"
    />
    <AppModal
      :open="outpaintPreviewOpen"
      wide
      title="AI 扩边预览"
      description="对照原始生成图与按现有图集铺瓦后的实际效果；确认前不会写回地图。"
      @update:open="setOutpaintPreviewOpen($event)"
    >
      <div v-if="store.outpaintResult && !store.outpaintResult.error" class="space-y-3">
        <p v-if="platform.kind === 'mock'" class="text-[11px] text-faint">浏览器演示只验证操作流程，不运行 Go 瓦片匹配；新增区域在此留空。</p>
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="pb-label">{{ repaintMode ? '蒙版局部重绘' : '扩边结果' }}</span>
          <div v-if="!repaintMode" class="flex items-center gap-1">
            <button
              type="button"
              class="pb-btn h-7 px-2 text-[11px]"
              :aria-pressed="outpaintPreviewMode === 'generated'"
              :class="outpaintPreviewMode === 'generated' ? 'border-accent/60 text-ink' : ''"
              @click="outpaintPreviewMode = 'generated'"
            >
              生成图
            </button>
            <button
              type="button"
              class="pb-btn h-7 px-2 text-[11px]"
              :aria-pressed="outpaintPreviewMode === 'tiles'"
              :class="outpaintPreviewMode === 'tiles' ? 'border-accent/60 text-ink' : ''"
              :disabled="outpaintTilePreviewLoading || !outpaintTilePreview"
              @click="outpaintPreviewMode = 'tiles'"
            >
              瓦片效果
            </button>
            <button
              v-if="outpaintPreviewMode === 'generated'"
              type="button"
              class="pb-btn h-7 px-2 text-[11px]"
              title="在扩边结果上涂出要重画的区域"
              :disabled="outpaintBusy || outpaintSubmitting || outpaintSourceStale"
              @click="startRepaint()"
            >
              <Paintbrush :size="12" />
              局部重绘
            </button>
          </div>
          <button v-else type="button" class="pb-btn h-7 px-2 text-[11px]" @click="cancelRepaint()">
            返回预览
          </button>
        </div>
        <OutpaintMaskEditor
          v-if="repaintMode"
          :image-url="store.outpaintResult.imageUrl"
          :width="store.outpaintResult.width"
          :height="store.outpaintResult.height"
          :locked="repaintLockRect"
          @mask="repaintMask = $event"
          @coverage="repaintCoverage = $event"
        />
        <div v-else class="transparency relative mx-auto max-h-[56vh] overflow-auto rounded-lg border border-line p-2">
          <div class="relative mx-auto w-fit">
            <img
              :src="outpaintPreviewMode === 'tiles' ? outpaintTilePreviewUrl : store.outpaintResult.imageUrl"
              :alt="outpaintPreviewMode === 'tiles' ? '按现有图集铺瓦后的地图预览' : 'AI 扩边生成图预览'"
              class="pixelated block max-h-[52vh] w-auto max-w-full"
            />
            <div
              v-if="outpaintPreviewRect"
              class="pointer-events-none absolute border border-dashed border-accent/90"
              :style="outpaintPreviewRect"
              title="原地图范围；框内原格子采用时保持不变"
            />
          </div>
        </div>
        <p v-if="outpaintTilePreviewLoading" class="text-[10px] text-faint">正在计算瓦片化预览…</p>
        <p v-else-if="outpaintTilePreviewError" class="rounded-md border border-danger/40 bg-danger/10 px-2 py-1.5 text-[10px] text-danger" role="alert">
          {{ outpaintTilePreviewError }}；此结果不可采用。
        </p>
        <p v-if="outpaintSourceStale" class="rounded-md border border-[#a76a4d]/50 bg-[#a76a4d]/10 px-2 py-1.5 text-[10px] text-[#e6a45c]">
          地图在生成后已变化或有未保存编辑。为避免覆盖，请放弃此结果并重新生成。
        </p>
        <p v-else-if="outpaintPreviewMode === 'tiles' && outpaintTilePreview" class="text-[10px] leading-relaxed text-faint">
          新增 {{ outpaintTilePreview.newCells }} 格 · 已铺瓦 {{ outpaintTilePreview.matchedCells }} 格 · 透明留空 {{ outpaintTilePreview.transparentCells }} 格
          <span v-if="outpaintTilePreview.highDifferenceCells > 0" class="text-[#e6a45c]">
            · {{ outpaintTilePreview.highDifferenceCells }} 格采样差异超过 25%；全部铺瓦格的平均差异 {{ (outpaintTilePreview.averageDifference * 100).toFixed(0) }}%（诊断分数，非质量置信度）
          </span>
        </p>
        <label class="block">
          <span class="pb-label">{{ repaintMode ? '局部重绘提示词' : '扩边提示词' }}</span>
          <textarea
            v-model="outpaintPromptDraft"
            rows="4"
            class="pb-input mt-1 w-full resize-y font-mono text-[11px] leading-relaxed"
            aria-label="扩边提示词"
          ></textarea>
        </label>
        <p class="text-[10px] leading-relaxed text-faint">
          <template v-if="repaintMode">
            已涂 {{ (repaintCoverage * 100).toFixed(1) }}%；只有涂抹区域会被重画，原地图像素锁定。
          </template>
          <template v-else>
            可以改完提示词点「重新生成」；原地图边缘的一格会作为接缝参考参与生成，但最终采用时原有地图格子保持不变。
          </template>
        </p>
      </div>
      <p v-else class="text-xs text-danger">{{ store.outpaintResult?.error }}</p>

      <template #footer>
        <template v-if="repaintMode">
          <button type="button" class="pb-btn" @click="cancelRepaint()">返回预览</button>
          <button
            type="button"
            class="pb-btn pb-btn-primary"
            :disabled="repaintBusy || outpaintBusy || outpaintSubmitting || outpaintSourceStale || repaintCoverage <= 0.0001"
            @click="generateOutpaintRepaint()"
          >
            <Paintbrush :size="13" />
            生成局部重绘
          </button>
        </template>
        <template v-else>
        <button type="button" class="pb-btn" :disabled="outpaintBusy || outpaintSubmitting || repaintBusy" @click="discardOutpaintPreview()">
          放弃
        </button>
        <button
          type="button"
          class="pb-btn"
          :disabled="outpaintBusy || outpaintSubmitting || repaintBusy || Boolean(store.outpaintResult?.error)"
          @click="regenerateOutpaintPreview()"
        >
          <Sparkles :size="13" />
          重新生成
        </button>
        <button
          type="button"
          class="pb-btn pb-btn-primary"
          :disabled="outpaintBusy || outpaintSubmitting || repaintBusy || !outpaintCanAdopt"
          @click="adoptOutpaintPreview()"
        >
          <Maximize2 :size="13" />
          采用并铺回地图
        </button>
        </template>
      </template>
    </AppModal>

    <MapTilesetDialog
      v-model:open="tilesetManagerOpen"
      :assets="store.assets"
      :tilesets="map?.tilesets ?? []"
      :tile-size="map?.tileSize ?? 16"
      :orientation="map?.orientation ?? 'orthogonal'"
      @pick="onTilesetPicked"
      @remove="removeTilesetAt"
      @side-tile="setTilesetSideTile"
      @import="importTilesetFile"
    />
</template>
