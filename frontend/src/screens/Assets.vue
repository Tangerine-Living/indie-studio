<script setup lang="ts">
import {
  BookOpen,
  Check,
  Download,
  FolderOpen,
  ImageOff,
  Images,
  LayoutGrid,
  List,
  Loader2,
  MapPin,
  Maximize2,
  Pencil,
  Plus,
  RefreshCw,
  Sparkles,
  Trash2,
  Upload,
  Wand2,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ASSET_STATUSES, ASSET_TYPES, DITHER_MODES } from '../domain/types'
import type {
  Animation,
  Asset,
  AssetQuality,
  AssetSourceInfo,
  PostProcessSource,
  AssetStatus,
  AssetType,
  GameMap,
  PostProcessOptions,
  PostProcessPreview,
} from '../domain/types'
import { platform } from '../platform'
import { useAppStore } from '../stores/app'
import { ASSET_STATUS_CLASS } from '../lib/badges'
import { confirmDialog } from '../lib/dialogs'
import { openLightbox } from '../lib/lightbox'
import { formatBytes, formatDate, relativeTime, shortPath } from '../lib/utils'
import { readView, writeView } from '../lib/viewState'
import { postProcessDraftKey, postProcessRecommendation } from '../lib/postProcessRecommendations'
import AppModal from '../components/AppModal.vue'
import ViewFitIcon from '../components/ViewFitIcon.vue'
import ColorField from '../components/ColorField.vue'
import InpaintDialog from '../components/InpaintDialog.vue'
import AssetThumb from '../components/AssetThumb.vue'
import EmptyState from '../components/EmptyState.vue'
import PageHeader from '../components/PageHeader.vue'
import SearchField from '../components/SearchField.vue'

const store = useAppStore()
const { t } = useI18n()

function animationLabel(animation: Animation): string {
  const parts: string[] = []
  if (animation.frameCount) parts.push(`${animation.frameCount} 帧`)
  parts.push(`${animation.fps} FPS`)
  if (animation.tags.length) parts.push(animation.tags.join(' / '))
  return parts.join(' · ')
}

async function openAssetPreview(asset: Asset) {
  const label = `${asset.name} · ${asset.dimensions.w}×${asset.dimensions.h}`
  const animation = asset.animation
  if (animation?.frameCount && animation.frameCount > 1) {
    try {
      const frames = await Promise.all(
        Array.from({ length: animation.frameCount }, (_, index) =>
          platform.assetURL(asset.id, `frames/${String(index).padStart(3, '0')}.png`),
        ),
      )
      openLightbox(frames[0], label, {
        frames,
        fps: animation.fps,
        frameDurations: animation.frameDurations,
        loop: animation.loop,
      })
      return
    } catch {
      /* 旧素材缺少帧；回退到已存储的版本 */
    }
  }
  const file = asset.currentVersion ? `versions/${asset.currentVersion}/output.png` : 'thumb.png'
  try {
    openLightbox(await platform.assetURL(asset.id, file), label)
  } catch {
    try {
      openLightbox(await platform.assetURL(asset.id, 'thumb.png'), asset.name)
    } catch {
      /* 两张图像都不可用；保持对话框原样 */
    }
  }
}

const search = ref('')
const typeFilter = ref<AssetType | 'all'>('all')
const statusFilter = ref<AssetStatus | 'all'>('all')
const selectedId = ref<string | null>(null)
const importType = ref<AssetType>('sprite')
const notice = ref<string | null>(null)

/** 网格显示缩略图；列表显示看似可排序的元数据行。按机器持久化。 */
type ViewMode = 'grid' | 'list'
const VIEW_KEY = 'pb.assets.view'
const viewMode = ref<ViewMode>(
  typeof localStorage !== 'undefined' && localStorage.getItem(VIEW_KEY) === 'list' ? 'list' : 'grid',
)
watch(viewMode, (mode) => {
  try {
    localStorage.setItem(VIEW_KEY, mode)
  } catch {
    /* 隐私模式 / 配额：该开关在本会话内仍可用 */
  }
})

type AssetSort = 'updated' | 'name' | 'size' | 'status'
const SORT_KEY = 'pb.assets.sort'
const SORT_MODES: AssetSort[] = ['updated', 'name', 'size', 'status']
function savedSort(): AssetSort {
  if (typeof localStorage === 'undefined') return 'updated'
  const value = localStorage.getItem(SORT_KEY)
  return SORT_MODES.includes(value as AssetSort) ? (value as AssetSort) : 'updated'
}
const sortMode = ref<AssetSort>(savedSort())
watch(sortMode, (mode) => {
  try {
    localStorage.setItem(SORT_KEY, mode)
  } catch {
    /* 隐私模式 / 配额：排序仍在本会话内生效 */
  }
})

/** 多选与详情对话框分开：不打开卡片也能勾选。 */
const checkedIds = ref<string[]>([])
const batchBusy = ref(false)
const batchStatusChoice = ref<'' | AssetStatus>('')
const batchTag = ref('')
let lastCheckedId: string | null = null

/** 切换页面会卸载本页；记住正在看的素材与预览位置，回来时接着看。 */
interface AssetsViewState {
  selectedId: string | null
  postZoom: number
  postPan: { x: number; y: number }
}
const ASSETS_VIEW_KEY = 'assets:view'

function saveAssetsView() {
  writeView<AssetsViewState>(ASSETS_VIEW_KEY, {
    selectedId: selectedId.value,
    postZoom: postZoom.value,
    postPan: { x: postPan.x, y: postPan.y },
  })
}

function restoreAssetsView() {
  const saved = readView<AssetsViewState>(ASSETS_VIEW_KEY)
  if (!saved) return
  if (saved.selectedId && store.assets.some((asset) => asset.id === saved.selectedId)) {
    selectedId.value = saved.selectedId
  }
  if (POST_ZOOM_LEVELS.includes(saved.postZoom)) postZoom.value = saved.postZoom
  postPan.x = saved.postPan.x
  postPan.y = saved.postPan.y
}

onMounted(() => {
  const id = store.consumeFocus('asset')
  if (id && store.assets.some((asset) => asset.id === id)) {
    selectedId.value = id
  } else {
    // 从别处跳转过来时按目标素材打开，否则回到上次停留的位置。
    restoreAssetsView()
  }
  window.addEventListener('keydown', onPostKeyDown)
  window.addEventListener('keyup', onPostKeyUp)
  window.addEventListener('blur', onPostBlur)
})

// 本页已打开时，命令面板也可以指定一个素材。
watch(
  () => store.focusRequest,
  () => {
    const id = store.consumeFocus('asset')
    if (id && store.assets.some((asset) => asset.id === id)) selectedId.value = id
  },
)
let noticeTimer: ReturnType<typeof setTimeout> | null = null

const DITHER_LABELS: Record<string, string> = {
  none: '无抖动',
  floyd: 'Floyd–Steinberg',
  bayer: 'Bayer 4×4',
  noise: '确定性噪声',
}

/** 常见的像素画长边；选择其一能让缩小接近整数比例。 */
const SIZE_PRESETS = [16, 24, 32, 48, 64]

const newAssetOpen = ref(false)
const inpaintOpen = ref(false)
const inpaintTarget = ref<Asset | null>(null)

function openInpaint() {
  postOpen.value = false
  compareOpen.value = false
  const asset = selected.value
  if (!asset || !asset.currentVersion) return
  inpaintTarget.value = asset
  inpaintOpen.value = true
}
const newAssetError = ref('')
const newAsset = reactive({
  name: '',
  type: 'sprite' as AssetType,
  width: 32,
  height: 32,
})

function openNewAsset() {
  newAsset.name = ''
  newAsset.type = importType.value
  newAsset.width = 32
  newAsset.height = 32
  newAssetError.value = ''
  newAssetOpen.value = true
}

function applyNewAssetSize(size: number) {
  newAsset.width = size
  newAsset.height = size
}

async function createNewAsset() {
  newAssetError.value = ''
  if (!newAsset.name.trim()) {
    newAssetError.value = '请输入素材名称'
    return
  }
  const width = Math.round(Number(newAsset.width) || 0)
  const height = Math.round(Number(newAsset.height) || 0)
  if (width < 1 || height < 1 || width > 2048 || height > 2048) {
    newAssetError.value = '画布尺寸需在 1–2048 像素之间'
    return
  }
  const asset = await store.createBlankAsset({
    name: newAsset.name.trim(),
    type: newAsset.type,
    width,
    height,
  })
  if (!asset) return
  newAssetOpen.value = false
  selectedId.value = null
  postOpen.value = false
  // 直接在空白画布上进入编辑器。
  store.openEditor(asset.id)
}

const postOpen = ref(false)
/** 整数倍的预览缩放；小数缩放会模糊我们要评审的结果。 */
const POST_ZOOMS = [1, 2, 4, 8]
/** 细微的小数步长仅用于缩小到适配以下。 */
const POST_ZOOM_LEVELS = [0.5, 0.75, 1, 2, 3, 4, 6, 8]
const postZoom = ref(1)
/** 默认按容器适应显示；只有点具体倍数才进入像素级缩放。 */
const postFit = ref(true)
const postPan = reactive({ x: 0, y: 0 })
const postSpace = ref(false)
const postPanning = ref<{ x: number; y: number } | null>(null)

function stepPostZoom(direction: number) {
  // 从“适应”按放大时先回到 1×，再按整数档位递增。
  if (postFit.value) {
    postFit.value = false
    postZoom.value = 1
    return
  }
  const current = postZoom.value
  let next = current
  if (direction > 0) {
    next = POST_ZOOM_LEVELS.find((level) => level > current + 1e-6) ?? POST_ZOOM_LEVELS[POST_ZOOM_LEVELS.length - 1]
  } else {
    next = [...POST_ZOOM_LEVELS].reverse().find((level) => level < current - 1e-6) ?? POST_ZOOM_LEVELS[0]
  }
  postZoom.value = next
}

function setPostZoom(level: number): void {
  postFit.value = false
  postZoom.value = level
  postPan.x = 0
  postPan.y = 0
}

function resetPostView() {
  postFit.value = true
  postPan.x = 0
  postPan.y = 0
  postPanning.value = null
}

/** 点预览图直接打开大图；适应/缩放都不影响。 */
function openPostPreview(kind: 'before' | 'result'): void {
  if (postSpace.value) return
  const url = kind === 'result' ? postShown.value : postBeforeURL.value
  if (!url) return
  const size = postPreview.value
    ? ` · ${postPreview.value.width}×${postPreview.value.height}`
    : ''
  openLightbox(url, `${selected.value?.name ?? '素材'} · ${kind === 'result' ? '处理结果' : '原图'}${size}`)
}

function onPostWheel(event: WheelEvent) {
  stepPostZoom(event.deltaY < 0 ? 1 : -1)
}

function onPostPointerDown(event: PointerEvent) {
  if (postFit.value || !postSpace.value || event.button !== 0) return
  postPanning.value = { x: event.clientX, y: event.clientY }
  ;(event.currentTarget as HTMLElement).setPointerCapture(event.pointerId)
  event.preventDefault()
}

function onPostPointerMove(event: PointerEvent) {
  if (!postPanning.value) return
  postPan.x += event.clientX - postPanning.value.x
  postPan.y += event.clientY - postPanning.value.y
  postPanning.value = { x: event.clientX, y: event.clientY }
}

function onPostPointerUp() {
  postPanning.value = null
}

function onPostKeyDown(event: KeyboardEvent) {
  if (!postOpen.value || event.code !== 'Space') return
  const target = event.target as HTMLElement | null
  if (target && /^(INPUT|TEXTAREA|SELECT)$/.test(target.tagName)) return
  postSpace.value = true
  event.preventDefault()
}

function onPostKeyUp(event: KeyboardEvent) {
  if (event.code !== 'Space') return
  postSpace.value = false
  postPanning.value = null
}

function onPostBlur() {
  postSpace.value = false
  postPanning.value = null
}

const postCursor = computed(() => {
  if (postPanning.value) return 'grabbing'
  if (postSpace.value) return 'grab'
  return 'zoom-in'
})
const postViewStyle = computed(() =>
  postFit.value
    ? {}
    : { transform: `translate(${postPan.x}px, ${postPan.y}px) scale(${postZoom.value})` },
)
const postPreview = ref<PostProcessPreview | null>(null)
/** 可见预览所依据的负载，用于捕捉被修改过的设置。 */
const postPreviewKey = ref('')
const postBeforeURL = ref('')
const postBusy = ref(false)
const postSaving = ref(false)
const postSource = ref<PostProcessSource>('current')
const assetSource = ref<AssetSourceInfo | null>(null)
const nativeSource = computed(() => selected.value?.animation ? undefined : assetSource.value?.native)
/** 结果与乐观锁快照分开：锁字段不能进入参数 key。 */
const postSnapshot = ref<{ version: string; inputVersion?: string; sourceHash?: string } | null>(null)
let sourceRevision = 0
let panelRevision = 0
let previewRevision = 0
let disposed = false

function invalidatePostPreview() {
  previewRevision += 1
  postPreviewKey.value = ''
  postSnapshot.value = null
  postBusy.value = false
}

function resetPostPanel() {
  rememberPostDraft()
  activePostDraftKey = ''
  panelRevision += 1
  invalidatePostPreview()
  postPreview.value = null
  postBeforeURL.value = ''
  postSaving.value = false
}

function postParameterKey() {
  return JSON.stringify({ assetId: selectedId.value, source: postSource.value, options: postPayload() })
}

function updatePostBefore() {
  postBeforeURL.value = postSource.value === 'native'
    ? nativeSource.value?.url ?? ''
    : assetSource.value?.url ?? ''
}

async function loadAssetSource() {
  const revision = ++sourceRevision
  const asset = selected.value
  assetSource.value = null
  updatePostBefore()
  if (!asset) return
  try {
    const source = await platform.assetSource(asset.id)
    if (disposed || revision !== sourceRevision) return
    assetSource.value = source
    updatePostBefore()
  } catch {
    // 没有后端确认的原图就不提供入口，也不回退到当前图冒充原图。
  }
}

const paletteMode = ref<'palette' | 'auto'>('palette')
const gridMode = ref<'off' | 'auto' | 'manual'>('auto')
/** 像素化设置的三个分页，避免一长列控件。 */
const postTab = ref<'grid' | 'color' | 'effect'>('grid')
const POST_TABS = [
  { id: 'grid', label: '网格' },
  { id: 'color', label: '颜色' },
  { id: 'effect', label: '效果' },
] as const
const gridManual = reactive({ scale: 4, offsetX: 0, offsetY: 0 })
const GRID_MODES = ['auto', 'manual', 'off'] as const
const GRID_LABELS: Record<(typeof GRID_MODES)[number], string> = {
  auto: '自动检测',
  manual: '手动格子',
  off: '不重建',
}
/** 结果面板显示哪种验收视图。 */
type PostPane = 'before' | 'result' | 'light' | 'dark'
const postBackdrop = ref<PostPane>('result')
/** 单张大图预览：原图与三种结果视图通过页签切换。 */
const BACKDROP_PANES = ['before', 'result', 'light', 'dark'] as const
const BACKDROP_LABELS: Record<PostPane, string> = {
  before: '原图',
  result: '原像素',
  light: '浅底',
  dark: '深底',
}
/** 旧版盲目缩小兜底的一次性保护。 */
const postAutoFitted = ref(false)
const postOptions = reactive<PostProcessOptions>({
  width: 0,
  height: 0,
  ...postProcessRecommendation('other', []).options,
})

/** 仅会话内保存控件草稿；不保存预览、版本锁或图片 URL。 */
interface PostDraft {
  options: PostProcessOptions
  paletteMode: 'palette' | 'auto'
  gridMode: 'off' | 'auto' | 'manual'
  manual: { scale: number; offsetX: number; offsetY: number }
  autoFitted: boolean
}
let activePostDraftKey = ''
function currentPostDraftKey(source: PostProcessSource): string {
  return postProcessDraftKey({
    projectPath: store.session?.path, projectId: store.session?.project.id,
    assetId: selectedId.value ?? '', version: selected.value?.currentVersion ?? '', source,
  })
}
function rememberPostDraft() {
  if (!activePostDraftKey) return
  writeView<PostDraft>(activePostDraftKey, {
    options: { ...postOptions, colors: [...postOptions.colors] },
    paletteMode: paletteMode.value, gridMode: gridMode.value,
    manual: { ...gridManual }, autoFitted: postAutoFitted.value,
  })
}
function restorePostDraft(key: string): boolean {
  const saved = readView<PostDraft>(key)
  if (!saved) return false
  Object.assign(postOptions, saved.options, { colors: [...saved.options.colors] })
  paletteMode.value = saved.paletteMode
  gridMode.value = saved.gridMode
  Object.assign(gridManual, saved.manual)
  postAutoFitted.value = saved.autoFitted
  return true
}
const postRecommendation = computed(() => postProcessRecommendation(
  selected.value?.type ?? 'other',
  store.palettes.find((palette) => palette.id === selected.value?.paletteId)?.colors ?? [],
  store.session?.project.settings.styleGuide,
))

const SOURCE_KIND: Record<string, string> = {
  imported: '导入',
  generated: '生成',
  procedural: '程序化',
  blank: '手绘',
}

function showNotice(text: string) {
  notice.value = text
  if (noticeTimer) clearTimeout(noticeTimer)
  noticeTimer = setTimeout(() => {
    if (notice.value === text) notice.value = null
  }, 5000)
}

onBeforeUnmount(() => {
  disposed = true
  sourceRevision += 1
  resetPostPanel()
  saveAssetsView()
  if (noticeTimer) clearTimeout(noticeTimer)
  window.removeEventListener('keydown', onPostKeyDown)
  window.removeEventListener('keyup', onPostKeyUp)
  window.removeEventListener('blur', onPostBlur)
})

async function runImport() {
  const paths = await platform.pickImageFiles()
  if (paths.length === 0) return
  const summary = await store.importAssets(paths, importType.value)
  if (!summary) return
  const parts: string[] = []
  if (summary.imported.length > 0) parts.push(`导入 ${summary.imported.length} 个`)
  if (summary.duplicates.length > 0) {
    parts.push(`跳过 ${summary.duplicates.length} 个重复（${summary.duplicates[0].name}）`)
  }
  if (summary.failed.length > 0) parts.push(`${summary.failed.length} 个失败`)
  let text = parts.join(' · ') || '没有可导入的文件'
  if (summary.failed.length > 0) text += `：${summary.failed[0].message}`
  showNotice(text)
}

const selected = computed<Asset | null>(
  () => store.assets.find((asset) => asset.id === selectedId.value) ?? null,
)
watch(
  [() => store.session?.path, () => store.session?.project.id, selectedId, () => selected.value?.currentVersion],
  (next, previous) => {
    if (next.slice(0, 3).some((part, index) => part !== previous[index])) {
      postOpen.value = false
      resetPostPanel()
    } else {
      invalidatePostPreview()
    }
    void loadAssetSource()
  },
  { flush: 'sync' },
)
watch(postOpen, (open) => {
  if (!open) resetPostPanel()
}, { flush: 'sync' })
// 参数改动即使再改回，也不能激活改动之前仍在途的预览。
watch(postParameterKey, () => invalidatePostPreview(), { flush: 'sync' })
const approvedCount = computed(
  () => store.assets.filter((asset) => asset.status === 'approved').length,
)
const selectedPalette = computed(
  () => store.palettes.find((palette) => palette.id === selected.value?.paletteId) ?? null,
)
const paletteColors = computed(() => selectedPalette.value?.colors ?? [])

/** 所选素材当前图像的评审数据。 */
const quality = ref<AssetQuality | null>(null)
const qualityBusy = ref(false)
async function loadQuality(assetId: string) {
  qualityBusy.value = true
  quality.value = null
  try {
    quality.value = await store.inspectAssetQuality(assetId)
  } finally {
    qualityBusy.value = false
  }
}

function openPaletteSettings() {
  selectedId.value = null
  void store.requestSettingsSection('project', 'palettes')
}

async function restoreVersion(versionId: string) {
  if (!selected.value) return
  const saved = await store.restoreAssetVersion(selected.value.id, versionId)
  if (saved) showNotice(`已恢复 v${versionId} 作为新版本 v${saved.currentVersion}`)
}

async function removeVersion(version: { id: string }) {
  if (!selected.value) return
  const ok = await confirmDialog({
    title: '删除版本',
    message: `v${version.id} 会移入项目回收站，可手动找回；当前版本和缩略图不受影响。`,
    confirmText: '移入项目回收站',
    tone: 'danger',
  })
  if (!ok) return
  await store.deleteAssetVersion(selected.value.id, version.id)
}
const linkedQuests = computed(() =>
  store.quests.filter((quest) => selected.value?.questIds.includes(quest.id)),
)
const linkedEntities = computed(() =>
  store.entities.filter(
    (entity) => selected.value !== null && entity.assetIds.includes(selected.value.id),
  ),
)

function openEntity(entityId: string) {
  selectedId.value = null
  store.requestFocus('entity', entityId)
  store.setRoute('lore')
}
const reviewLinkedCount = computed(
  () => linkedQuests.value.filter((quest) => quest.status === 'review').length,
)
const currentVersion = computed(() =>
  selected.value?.versions.find((version) => version.id === selected.value?.currentVersion),
)

const checkedAssets = computed(() =>
  store.assets.filter((asset) => checkedIds.value.includes(asset.id)),
)
const allFilteredChecked = computed(
  () =>
    filtered.value.length > 0 &&
    filtered.value.every((asset) => checkedIds.value.includes(asset.id)),
)

/* ------------------------------------------------ 单个素材的地图用法 */

interface MapReference {
  id: string
  name: string
  roles: string[]
}

const mapRefs = ref<Record<string, MapReference[]>>({})
const mapRefsPending = new Set<string>()
const mapRefsLoading = ref(false)
const currentMapRefs = computed<MapReference[]>(() =>
  selected.value ? mapRefs.value[selected.value.id] ?? [] : [],
)

async function loadMapRefs(assetId: string) {
  if (mapRefs.value[assetId] || mapRefsPending.has(assetId)) return
  mapRefsPending.add(assetId)
  mapRefsLoading.value = true
  try {
    const refs: MapReference[] = []
    for (const summary of await platform.listMaps()) {
      let map: GameMap
      try {
        map = await platform.loadMap(summary.id)
      } catch {
        // 一张无法读取的地图不应掩盖其他地图中的引用。
        continue
      }
      const roles: string[] = []
      if (map.tilesets.some((set) => set.assetId === assetId)) roles.push('图集')
      if (map.objects.some((object) => object.assetId === assetId)) roles.push('对象')
      if (roles.length > 0) refs.push({ id: map.id, name: map.name, roles })
    }
    mapRefs.value = { ...mapRefs.value, [assetId]: refs }
  } catch {
    /* listMaps 本身失败；详情只显示没有引用 */
    mapRefs.value = { ...mapRefs.value, [assetId]: [] }
  } finally {
    mapRefsPending.delete(assetId)
    mapRefsLoading.value = mapRefsPending.size > 0
  }
}

function openMapReference(ref: MapReference) {
  selectedId.value = null
  store.requestFocus('map', ref.id)
  store.setRoute('maps')
}

watch(selectedId, (id) => {
  if (id) void loadMapRefs(id)
  if (id) void loadQuality(id)
  else quality.value = null
})

const typeCounts = computed(() => {
  const counts: Record<string, number> = { all: store.assets.length }
  for (const asset of store.assets) counts[asset.type] = (counts[asset.type] ?? 0) + 1
  return counts
})
const statusCounts = computed(() => {
  const counts: Record<string, number> = { all: store.assets.length }
  for (const asset of store.assets) counts[asset.status] = (counts[asset.status] ?? 0) + 1
  return counts
})

const STATUS_ORDER: Record<AssetStatus, number> = {
  approved: 0,
  review: 1,
  draft: 2,
  deprecated: 3,
}

const filtered = computed(() => {
  const needle = search.value.trim().toLowerCase()
  const list = store.assets.filter((asset) => {
    if (typeFilter.value !== 'all' && asset.type !== typeFilter.value) return false
    if (statusFilter.value !== 'all' && asset.status !== statusFilter.value) return false
    if (!needle) return true
    return (
      asset.name.toLowerCase().includes(needle) ||
      asset.tags.some((tag) => tag.toLowerCase().includes(needle))
    )
  })
  return [...list].sort((a, b) => {
    switch (sortMode.value) {
      case 'name':
        return a.name.localeCompare(b.name, 'zh-Hans')
      case 'size':
        return b.dimensions.w * b.dimensions.h - a.dimensions.w * a.dimensions.h
      case 'status': {
        const delta = STATUS_ORDER[a.status] - STATUS_ORDER[b.status]
        if (delta !== 0) return delta
        break
      }
      default:
        break
    }
    return new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime()
  })
})

const filtersActive = computed(
  () => typeFilter.value !== 'all' || statusFilter.value !== 'all' || search.value.trim() !== '',
)

function clearFilters() {
  typeFilter.value = 'all'
  statusFilter.value = 'all'
  search.value = ''
}

function value(event: Event): string {
  return (event.target as HTMLSelectElement).value
}

function setTypeFilter(event: Event) {
  typeFilter.value = value(event) as AssetType | 'all'
}

function setStatusFilter(event: Event) {
  statusFilter.value = value(event) as AssetStatus | 'all'
}

function setSort(event: Event) {
  const next = value(event)
  if (SORT_MODES.includes(next as AssetSort)) sortMode.value = next as AssetSort
}

function onModalOpen(open: boolean) {
  if (!open) {
    selectedId.value = null
    postOpen.value = false
    compareOpen.value = false
  }
}

function onPostModal(open: boolean) {
  if (!open) postOpen.value = false
}

function postPayload(): PostProcessOptions {
  const payload: PostProcessOptions = {
    ...postOptions,
    source: postSource.value,
    colors: paletteMode.value === 'palette' ? [...postOptions.colors] : [],
  }
  if (gridMode.value === 'auto') payload.grid = { mode: 'auto' }
  if (gridMode.value === 'manual') {
    payload.grid = {
      mode: 'manual',
      scale: gridManual.scale,
      offsetX: gridManual.offsetX,
      offsetY: gridManual.offsetY,
    }
  }
  return payload
}

async function runPreview() {
  const asset = selected.value
  if (!asset || !postOpen.value || (postSource.value === 'native' && !nativeSource.value)) return
  const payload = postPayload()
  const key = postParameterKey()
  const panel = panelRevision
  const version = asset.currentVersion ?? ''
  const revision = ++previewRevision
  postPreviewKey.value = ''
  postSnapshot.value = null
  postBusy.value = true
  try {
    const preview = await store.previewPostProcess(asset.id, payload)
    if (
      !preview || disposed || revision !== previewRevision || panel !== panelRevision ||
      !postOpen.value || key !== postParameterKey() || version !== (selected.value?.currentVersion ?? '') ||
      (preview.source !== undefined && preview.source !== payload.source)
    ) return
    postPreview.value = preview
    postPreviewKey.value = key
    postSnapshot.value = { version, inputVersion: preview.inputVersion, sourceHash: preview.sourceHash }
    postFit.value = true
    postPan.x = 0
    postPan.y = 0
    // 仅旧的 current 路径保留自动 128px 兜底，原图路径始终尊重目标尺寸。
    if (
      postSource.value === 'current' && gridMode.value === 'auto' &&
      preview.grid.scale <= 1 && preview.width > 256 && !postAutoFitted.value
    ) {
      postAutoFitted.value = true
      const scale = 128 / Math.max(preview.width, preview.height)
      postOptions.width = Math.max(1, Math.round(preview.width * scale))
      postOptions.height = Math.max(1, Math.round(preview.height * scale))
      await runPreview()
    }
  } finally {
    if (revision === previewRevision) postBusy.value = false
  }
}

/** 结果面板显示的内容：原始像素，或两种验收背景。 */
const postShown = computed(() => {
  const preview = postPreview.value
  if (!preview) return ''
  if (postBackdrop.value === 'light' && preview.light) return preview.light
  if (postBackdrop.value === 'dark' && preview.dark) return preview.dark
  return preview.image
})

/** 适应模式下让预览框贴合图片比例，避免两侧出现大片空棋盘格。 */
const postFitWidth = computed(() => {
  const preview = postPreview.value
  if (!preview) return '100%'
  const aspect = preview.width / Math.max(1, preview.height)
  return `min(100%, calc(min(56vh, 480px) * ${aspect.toFixed(4)}))`
})

const postBackdropShare = computed(() => {
  const preview = postPreview.value
  if (!preview) return 0
  return postBackdrop.value === 'dark'
    ? preview.backdrops.darkShare
    : preview.backdrops.lightShare
})

/** 预览之后设置已改变，因此显示的图像不再是依据。 */
const postStale = computed(
  () => Boolean(postPreview.value) && (
    postPreviewKey.value !== postParameterKey() || !postSnapshot.value ||
    postSnapshot.value.version !== (selected.value?.currentVersion ?? '')
  ),
)
const postCanSave = computed(() =>
  postOpen.value && Boolean(selected.value && postPreview.value && postSnapshot.value) &&
  !postBusy.value && !postSaving.value && !postStale.value &&
  (postSource.value !== 'native' || Boolean(nativeSource.value)),
)

/** 只切来源和原图路径的目标尺寸，其余可见选项原样沿用。 */
function selectPostSource(source: PostProcessSource) {
  if (postSaving.value || source === postSource.value || (source === 'native' && !nativeSource.value)) return
  rememberPostDraft()
  postSource.value = source
  activePostDraftKey = currentPostDraftKey(source)
  const restored = restorePostDraft(activePostDraftKey)
  if (!restored && source === 'native' && selected.value) {
    postOptions.width = selected.value.dimensions.w
    postOptions.height = selected.value.dimensions.h
  }
  if (!restored) postAutoFitted.value = false
  updatePostBefore()
  // 先由用户重新预览；来源切换不能沿用旧结果保存。
}

/** 把目标框重缩放到统一的长边，并刷新预览。 */
function applySizePreset(longSide: number) {
  const asset = selected.value
  if (!asset) return
  // 以上一次预览为基准缩放，让预设落在重建后的尺寸上，
  // 而不是未改动的 1024px 源图。
  const w = Math.max(1, postPreview.value?.width ?? asset.dimensions.w)
  const h = Math.max(1, postPreview.value?.height ?? asset.dimensions.h)
  const scale = longSide / Math.max(w, h)
  postOptions.width = Math.max(1, Math.round(w * scale))
  postOptions.height = Math.max(1, Math.round(h * scale))
  void runPreview()
}

/** 0 × 0 表示“保留网格重建产生的结果”。 */
function useNativeSize() {
  postOptions.width = 0
  postOptions.height = 0
  void runPreview()
}

const compareOpen = ref(false)
/** 素材弹窗同一时间只允许一个，避免前后两层同时可点。 */
const anyAssetModalOpen = computed(() => inpaintOpen.value || postOpen.value || compareOpen.value)
const compareBase = ref('')
const compareTarget = ref('')
const compareUrls = ref({ base: '', target: '' })
const compareBusy = ref(false)

function versionURL(asset: Asset, versionId: string): Promise<string> {
  return platform.assetURL(asset.id, `versions/${versionId}/output.png`)
}

async function loadCompareImages() {
  const asset = selected.value
  if (!asset) return
  compareBusy.value = true
  compareUrls.value = { base: '', target: '' }
  try {
    const [base, target] = await Promise.all([
      versionURL(asset, compareBase.value),
      versionURL(asset, compareTarget.value),
    ])
    compareUrls.value = { base, target }
  } catch (raw) {
    store.setError(raw)
  } finally {
    compareBusy.value = false
  }
}

/** 打开 A/B 对比；当前版本是右侧面板的默认。 */
function openCompare(versionId: string) {
  const asset = selected.value
  if (!asset) return
  compareBase.value = versionId
  compareTarget.value = asset.currentVersion ?? versionId
  compareOpen.value = true
  void loadCompareImages()
}

function onCompareModal(open: boolean) {
  if (!open) compareOpen.value = false
}

/** 把常用参数恢复到适合当前素材的推荐值，并重新预览。 */
function applyRecommendedSettings(): void {
  const asset = selected.value
  if (!asset) return
  const recommendation = postProcessRecommendation(
    asset.type,
    store.palettes.find((item) => item.id === asset.paletteId)?.colors ?? [],
    store.session?.project.settings.styleGuide,
  )
  paletteMode.value = recommendation.paletteMode
  gridMode.value = recommendation.gridMode
  Object.assign(postOptions, recommendation.options)
  postTab.value = 'grid'
  void runPreview()
}

function openPostProcess(source: PostProcessSource = 'current') {
  inpaintOpen.value = false
  compareOpen.value = false
  const asset = selected.value
  if (!asset || asset.animation || (source === 'native' && !nativeSource.value)) return
  resetPostPanel()
  postSource.value = source
  const draftKey = currentPostDraftKey(source)
  activePostDraftKey = draftKey
  const restoredDraft = restorePostDraft(draftKey)
  const palette = store.palettes.find((item) => item.id === asset.paletteId)
  const paletteColors = palette?.colors ?? []
  const w = Math.max(1, asset.dimensions.w)
  const h = Math.max(1, asset.dimensions.h)
  const longest = Math.max(w, h)
  // 网格检测决定尺寸：0 保留重建后的原始尺寸，而
  // 没有网格的大批量导入在 runPreview 中回退到 128px。
  const scale = source === 'current' && longest > 256 ? 0 : 1
  const recommendation = postProcessRecommendation(asset.type, paletteColors, store.session?.project.settings.styleGuide)
  if (!restoredDraft) {
    paletteMode.value = recommendation.paletteMode
    gridMode.value = recommendation.gridMode
  }
  postTab.value = 'grid'
  if (!restoredDraft) {
    gridManual.scale = 4
    gridManual.offsetX = 0
    gridManual.offsetY = 0
    postAutoFitted.value = false
    Object.assign(postOptions, recommendation.options, {
      width: scale === 0 ? 0 : w,
      height: scale === 0 ? 0 : h,
    })
  }
  postBackdrop.value = 'result'
  postFit.value = true
  postPreview.value = null
  postPreviewKey.value = ''
  postBeforeURL.value = ''
  postOpen.value = true
  updatePostBefore()
  void runPreview()
}

async function savePostProcessed() {
  const asset = selected.value
  const snapshot = postSnapshot.value
  if (!asset || !snapshot || !postCanSave.value) return
  const panel = panelRevision
  const payload = postPayload()
  if (snapshot.inputVersion !== undefined) payload.expectedVersion = snapshot.inputVersion
  if (snapshot.sourceHash !== undefined) payload.expectedSourceHash = snapshot.sourceHash
  postSaving.value = true
  try {
    const saved = await store.savePostProcessedVersion(asset.id, payload)
    if (!saved || disposed || panel !== panelRevision || !postOpen.value) return
    postOpen.value = false
    showNotice(
      `已保存 v${saved.currentVersion} 像素化版本（${saved.dimensions.w}×${saved.dimensions.h}）`,
    )
  } finally {
    if (panel === panelRevision) postSaving.value = false
  }
}

/** 从列表/卡片直接进入像素编辑器，不打开详情。 */
function editAsset(asset: Asset): void {
  selectedId.value = null
  store.openEditor(asset.id)
}

function openEditor() {
  const asset = selected.value
  if (!asset) return
  store.openEditor(asset.id)
  selectedId.value = null
  postOpen.value = false
}

const exportBusy = ref(false)

async function exportSelected() {
  const asset = selected.value
  if (!asset || exportBusy.value) return
  exportBusy.value = true
  try {
    const result = await platform.exportAsset(asset.id)
    showNotice(`已导出到 ${shortPath(result.dir, 64)}（${result.files.length} 个文件）`)
  } catch (raw) {
    store.setError(raw)
  } finally {
    exportBusy.value = false
  }
}

async function openExports() {
  try {
    await platform.openExportsFolder()
  } catch (raw) {
    store.setError(raw)
  }
}

const statusBusy = ref(false)

/** 保存评审状态；批准还会完成关联的评审任务。 */
async function setStatus(event: Event) {
  const asset = selected.value
  const status = value(event) as AssetStatus
  if (!asset || asset.status === status || statusBusy.value) return
  statusBusy.value = true
  try {
    const result = await store.setAssetStatus(asset.id, status)
    if (!result) return
    const label = t(`assetStatus.${status}`)
    if (result.promoted.length > 0) {
      const titles = result.promoted.map((quest) => `「${quest.title}」`).join('、')
      showNotice(`已标记为${label}；${titles} 已自动标记完成`)
    } else {
      showNotice(`已标记为${label}`)
    }
  } finally {
    statusBusy.value = false
  }
}

/* ------------------------------------------------------ 批量选择 */

function isChecked(id: string): boolean {
  return checkedIds.value.includes(id)
}

function toggleChecked(id: string) {
  checkedIds.value = isChecked(id)
    ? checkedIds.value.filter((item) => item !== id)
    : [...checkedIds.value, id]
  lastCheckedId = id
}

/** Ctrl/Cmd 切换、Shift 从上次点击处扩展；普通点击打开详情。 */
function onCardClick(asset: Asset, event: MouseEvent) {
  if (event.shiftKey && lastCheckedId) {
    const start = filtered.value.findIndex((item) => item.id === lastCheckedId)
    const end = filtered.value.findIndex((item) => item.id === asset.id)
    if (start >= 0 && end >= 0) {
      const [from, to] = start <= end ? [start, end] : [end, start]
      const next = new Set(checkedIds.value)
      for (const item of filtered.value.slice(from, to + 1)) next.add(item.id)
      checkedIds.value = [...next]
      return
    }
  }
  if (event.ctrlKey || event.metaKey) {
    toggleChecked(asset.id)
    return
  }
  selectedId.value = asset.id
  lastCheckedId = asset.id
}

function selectAllFiltered() {
  const next = new Set(filtered.value.map((asset) => asset.id))
  checkedIds.value = [...next]
}

function clearChecked() {
  checkedIds.value = []
  lastCheckedId = null
}

async function applyBatchStatus(event: Event) {
  const status = value(event) as AssetStatus | ''
  batchStatusChoice.value = ''
  const targets = checkedAssets.value
  if (!status || targets.length === 0 || batchBusy.value) return
  batchBusy.value = true
  let changed = 0
  let failed = 0
  let promoted = 0
  try {
    for (const asset of targets) {
      if (asset.status === status) {
        changed += 1
        continue
      }
      const result = await store.setAssetStatus(asset.id, status)
      if (!result) {
        failed += 1
        continue
      }
      changed += 1
      promoted += result.promoted.length
    }
    const label = t(`assetStatus.${status}`)
    const parts = [`${changed} 个素材标记为${label}`]
    if (promoted > 0) parts.push(`${promoted} 条任务自动完成`)
    if (failed > 0) parts.push(`${failed} 个失败`)
    showNotice(parts.join('，'))
  } finally {
    batchBusy.value = false
  }
}

async function applyBatchTag(mode: 'add' | 'remove') {
  const tag = batchTag.value.trim()
  const targets = checkedAssets.value
  if (!tag || targets.length === 0 || batchBusy.value) return
  batchBusy.value = true
  try {
    const { changed, failed } = await store.applyAssetTags(
      targets.map((asset) => asset.id),
      tag,
      mode,
    )
    const verb = mode === 'add' ? '添加' : '移除'
    const parts = [`${changed} 个素材${verb}标签「${tag}」`]
    if (failed > 0) parts.push(`${failed} 个失败`)
    showNotice(parts.join('，'))
    if (mode === 'add' && changed > 0) batchTag.value = ''
  } finally {
    batchBusy.value = false
  }
}

async function exportChecked() {
  const targets = checkedAssets.value
  if (targets.length === 0 || batchBusy.value) return
  batchBusy.value = true
  let exported = 0
  let files = 0
  let failed = 0
  try {
    for (const asset of targets) {
      if (!asset.currentVersion) {
        failed += 1
        continue
      }
      try {
        const result = await platform.exportAsset(asset.id)
        exported += 1
        files += result.files.length
      } catch {
        failed += 1
      }
    }
    const parts = [`导出 ${exported} 个素材（${files} 个文件）`]
    if (failed > 0) parts.push(`${failed} 个跳过或失败`)
    showNotice(parts.join('，'))
  } finally {
    batchBusy.value = false
  }
}

function confirmDelete(label: string): Promise<boolean> {
  return confirmDialog({
    title: '删除素材',
    message: `将${label}移入项目回收站？地图图集与任务里的引用会失效。`,
    detail: '素材目录、原图与所有版本会一起移动到 .workbench/trash/assets/，可在文件系统中找回。',
    confirmText: '移入项目回收站',
    tone: 'danger',
  })
}

async function deleteChecked() {
  const targets = checkedAssets.value
  if (targets.length === 0 || batchBusy.value) return
  if (!(await confirmDelete(`${targets.length} 个素材`))) return
  batchBusy.value = true
  let deleted = 0
  let failed = 0
  try {
    for (const asset of targets) {
      if (await store.deleteAsset(asset.id)) deleted += 1
      else failed += 1
    }
    checkedIds.value = []
    lastCheckedId = null
    const parts = [`${deleted} 个素材已移入项目回收站`]
    if (failed > 0) parts.push(`${failed} 个失败`)
    showNotice(parts.join('，'))
  } finally {
    batchBusy.value = false
  }
}

async function deleteSelected() {
  const asset = selected.value
  if (!asset || batchBusy.value) return
  if (!(await confirmDelete(`「${asset.name}」`))) return
  batchBusy.value = true
  try {
    if (await store.deleteAsset(asset.id)) {
      selectedId.value = null
      showNotice(`「${asset.name}」已移入项目回收站`)
    }
  } finally {
    batchBusy.value = false
  }
}
</script>

<template>
  <div class="space-y-4">
    <PageHeader title="素材库">
      <template #meta>
        <span class="pb-page-meta">{{ store.assets.length }} 个素材</span>
        <span class="pb-page-meta">{{ approvedCount }} 个已批准</span>
        <span v-if="filtersActive" class="pb-page-meta">筛选出 {{ filtered.length }} 个</span>
      </template>
      <template #actions>
        <button
          type="button"
          class="pb-btn pb-page-action"
          :disabled="store.busy"
          title="新建一张空画布，直接在像素编辑器里手绘"
          @click="openNewAsset()"
        >
          <Plus :size="14" />
          新建素材
        </button>
        <button
          type="button"
          class="pb-btn pb-btn-primary pb-page-action"
          title="AI 生成角色、建筑、瓦片与特效，后处理成调色板锁定的像素素材"
          @click="store.setRoute('generate')"
        >
          <Sparkles :size="14" />
          AI 生成
        </button>
      </template>
    </PageHeader>

    <div class="flex flex-wrap items-center gap-2">
      <div class="pb-segmented" role="group" aria-label="素材视图">
          <button
            type="button"
            class="pb-segmented-item pb-segmented-icon"
            :class="viewMode === 'grid' ? 'pb-segmented-item-active' : ''"
            :aria-pressed="viewMode === 'grid'"
            title="网格视图"
            @click="viewMode = 'grid'"
          >
            <LayoutGrid :size="14" />
          </button>
          <button
            type="button"
            class="pb-segmented-item pb-segmented-icon"
            :class="viewMode === 'list' ? 'pb-segmented-item-active' : ''"
            :aria-pressed="viewMode === 'list'"
            title="列表视图"
            @click="viewMode = 'list'"
          >
            <List :size="14" />
          </button>
        </div>
        <SearchField
          v-model="search"
          label="搜索素材"
          placeholder="搜索名称或标签"
          class="min-w-[180px] max-w-[320px] flex-1"
        />
        <select
          class="pb-input h-9 w-32 py-1 text-xs"
          :value="typeFilter"
          aria-label="按类型筛选"
          @change="setTypeFilter"
        >
          <option value="all">全部类型（{{ typeCounts.all }}）</option>
          <option v-for="type in ASSET_TYPES" :key="type" :value="type">
            {{ t(`assetType.${type}`) }}（{{ typeCounts[type] ?? 0 }}）
          </option>
        </select>
        <select
          class="pb-input h-9 w-32 py-1 text-xs"
          :value="statusFilter"
          aria-label="按状态筛选"
          @change="setStatusFilter"
        >
          <option value="all">全部状态（{{ statusCounts.all }}）</option>
          <option v-for="status in ASSET_STATUSES" :key="status" :value="status">
            {{ t(`assetStatus.${status}`) }}（{{ statusCounts[status] ?? 0 }}）
          </option>
        </select>
        <select
          class="pb-input h-9 w-28 py-1 text-xs"
          :value="sortMode"
          aria-label="素材排序"
          @change="setSort"
        >
          <option value="updated">最近更新</option>
          <option value="name">名称</option>
          <option value="size">尺寸</option>
          <option value="status">评审状态</option>
        </select>
        <button
          v-if="filtersActive"
          type="button"
          class="pb-btn pb-btn-ghost pb-page-action shrink-0 whitespace-nowrap"
          @click="clearFilters()"
        >
          清除筛选
        </button>
        <div class="ml-auto flex items-center gap-2">
        <span class="shrink-0 text-[10px] text-faint whitespace-nowrap">导入为</span>
        <select
          v-model="importType"
          class="pb-input h-9 w-24 py-1 text-xs"
          :disabled="store.busy"
          aria-label="新导入素材的类型"
          title="新导入素材的默认类型"
        >
          <option v-for="type in ASSET_TYPES" :key="type" :value="type">
            {{ t(`assetType.${type}`) }}
          </option>
        </select>
        <button
          type="button"
          class="pb-btn pb-page-action"
          :disabled="store.busy"
          title="支持 PNG / JPEG / GIF / WebP / BMP，按内容哈希去重"
          @click="runImport()"
        >
          <Loader2 v-if="store.busy" :size="14" class="animate-spin" />
          <Upload v-else :size="14" />
          导入
        </button>
        <button
          type="button"
          class="pb-btn pb-btn-ghost pb-page-action"
          title="在文件管理器中打开项目回收站目录"
          @click="store.openTrashFolder()"
        >
          <Trash2 :size="14" />
          回收站
        </button>
        </div>
    </div>

    <div
      v-if="notice"
      class="pb-fade-in rounded-lg border border-line bg-panel-2 px-3 py-2 text-[11px] text-ink"
    >
      {{ notice }}
    </div>

    <div
      v-if="checkedIds.length > 0"
      class="sticky top-0 z-20 flex flex-wrap items-center gap-2 rounded-lg border border-accent/30 bg-panel/95 px-3 py-2 text-[11px] shadow-lg shadow-black/30 backdrop-blur"
    >
      <span class="font-medium text-ink">已选 {{ checkedIds.length }} 个</span>
      <span class="text-faint">Ctrl+点击逐个选择，Shift+点击选择范围</span>
      <button
        type="button"
        class="pb-btn h-7 px-2 py-0 text-[11px]"
        :disabled="allFilteredChecked || filtered.length === 0"
        @click="selectAllFiltered()"
      >
        全选当前 {{ filtered.length }} 个
      </button>
      <button type="button" class="pb-btn h-7 px-2 py-0 text-[11px]" @click="clearChecked()">清空</button>
      <span class="mx-1 h-5 w-px bg-line" />
      <select
        class="pb-input h-7 w-28 py-0 text-[11px]"
        :value="batchStatusChoice"
        :disabled="batchBusy"
        aria-label="批量设置评审状态"
        @change="applyBatchStatus"
      >
        <option value="">标记为…</option>
        <option v-for="status in ASSET_STATUSES" :key="status" :value="status">
          {{ t(`assetStatus.${status}`) }}
        </option>
      </select>
      <span class="mx-1 h-5 w-px bg-line" />
      <input
        v-model="batchTag"
        class="pb-input h-7 w-24 py-0 text-[11px]"
        maxlength="24"
        placeholder="标签"
        aria-label="批量标签"
        :disabled="batchBusy"
        @keydown.enter.prevent="applyBatchTag('add')"
      />
      <button
        type="button"
        class="pb-btn h-7 px-2 py-0 text-[11px]"
        :disabled="batchBusy || !batchTag.trim()"
        title="给所选素材添加这个标签"
        @click="applyBatchTag('add')"
      >
        加标签
      </button>
      <button
        type="button"
        class="pb-btn h-7 px-2 py-0 text-[11px]"
        :disabled="batchBusy || !batchTag.trim()"
        title="从所选素材移除这个标签"
        @click="applyBatchTag('remove')"
      >
        移除标签
      </button>
      <span class="mx-1 h-5 w-px bg-line" />
      <button
        type="button"
        class="pb-btn h-7 px-2 py-0 text-[11px]"
        :disabled="batchBusy"
        title="把所选素材的当前版本复制到 exports/"
        @click="exportChecked()"
      >
        <Loader2 v-if="batchBusy" :size="12" class="animate-spin" />
        <Download v-else :size="12" />
        批量导出
      </button>
      <button
        type="button"
        class="pb-btn h-7 px-2 py-0 text-[11px] hover:text-danger"
        :disabled="batchBusy"
        title="把所选素材的整个目录移到项目回收站"
        @click="deleteChecked()"
      >
        <Loader2 v-if="batchBusy" :size="12" class="animate-spin" />
        <Trash2 v-else :size="12" />
        删除
      </button>
    </div>

    <EmptyState
      v-if="store.assets.length === 0"
      title="还没有素材"
      hint="用 AI 生成或导入图片，再处理成调色板锁定的像素素材。"
    >
      <template #icon><Images :size="24" /></template>
      <template #action>
        <div class="flex flex-wrap justify-center gap-2">
          <button
            type="button"
            class="pb-btn pb-btn-primary text-xs"
            @click="store.setRoute('generate')"
          >
            <Sparkles :size="13" />
            AI 生成素材
          </button>
          <button type="button" class="pb-btn text-xs" :disabled="store.busy" @click="runImport()">
            <Upload :size="13" />
            导入素材
          </button>
          <button type="button" class="pb-btn text-xs" @click="openNewAsset()">
            <Plus :size="13" />
            手绘素材
          </button>
        </div>
      </template>
    </EmptyState>

    <EmptyState
      v-else-if="filtered.length === 0"
      title="没有匹配的素材"
      hint="换个关键词，或把类型与状态筛选恢复为「全部」。"
    >
      <template #icon><ImageOff :size="22" /></template>
    </EmptyState>

    <div
      v-else-if="viewMode === 'grid'"
      class="grid grid-cols-[repeat(auto-fill,minmax(158px,1fr))] gap-3"
    >
      <button
        v-for="asset in filtered"
        :key="asset.id"
        type="button"
        class="group relative flex flex-col overflow-hidden rounded-xl border bg-panel text-left transition-colors"
        :class="
          isChecked(asset.id)
            ? 'border-accent/70 bg-accent/5'
            : 'border-line hover:border-accent/40 hover:bg-panel-2'
        "
        @click="onCardClick(asset, $event)"
      >
        <button
          type="button"
          class="pb-icon-btn absolute top-1.5 right-1.5 z-10 size-6 opacity-0 transition-opacity group-hover:opacity-100"
          title="像素编辑"
          @click.stop="editAsset(asset)"
        >
          <Pencil :size="12" />
        </button>
        <span
          role="checkbox"
          :aria-checked="isChecked(asset.id)"
          :aria-label="`选择 ${asset.name}`"
          :title="isChecked(asset.id) ? '取消选择' : '加入批量选择（Ctrl+点击 / Shift+点击范围）'"
          class="absolute top-2 left-2 z-10 grid size-4 place-items-center rounded border transition-opacity"
          :class="
            isChecked(asset.id)
              ? 'border-accent bg-accent text-canvas opacity-100'
              : 'border-white/35 bg-black/45 text-transparent opacity-0 group-hover:opacity-100'
          "
          @click.stop="toggleChecked(asset.id)"
        >
          <Check :size="10" :stroke-width="3" />
        </span>
        <div class="p-2 pb-0">
          <div class="aspect-square w-full">
            <AssetThumb :asset="asset" size="fill" class="h-full w-full" />
          </div>
        </div>
        <div class="min-w-0 p-2.5">
          <div class="truncate text-xs font-medium text-ink">{{ asset.name }}</div>
          <div class="mt-1 flex items-center justify-between gap-1">
            <span class="text-[10px] text-faint">
              {{ t(`assetType.${asset.type}`) }} · {{ asset.dimensions.w }}×{{ asset.dimensions.h }}
              <template v-if="asset.animation">
                · 动画 {{ asset.animation.frameCount ?? '多' }} 帧
              </template>
            </span>
            <span class="pb-chip" :class="ASSET_STATUS_CLASS[asset.status]">
              {{ t(`assetStatus.${asset.status}`) }}
            </span>
          </div>
          <div v-if="asset.tags.length > 0" class="mt-1.5 flex flex-wrap gap-1">
            <span
              v-for="tag in asset.tags.slice(0, 3)"
              :key="tag"
              class="rounded bg-panel-3 px-1 py-0.5 text-[9px] text-faint"
            >
              {{ tag }}
            </span>
          </div>
        </div>
      </button>
    </div>

    <div v-else class="overflow-hidden rounded-xl border border-line bg-panel">
      <div
        class="hidden items-center gap-3 border-b border-line bg-panel-2/60 px-3 py-2 text-[10px] text-faint sm:flex"
      >
        <span class="w-4" />
        <span class="w-10" />
        <span class="flex-1">名称</span>
        <span class="w-16">类型</span>
        <span class="w-20">状态</span>
        <span class="hidden w-14 text-right sm:block">版本</span>
        <span class="w-24 text-right">尺寸</span>
        <span class="w-28 text-right">最近更新</span>
        <span class="w-8" />
      </div>
      <button
        v-for="asset in filtered"
        :key="asset.id"
        type="button"
        class="group flex w-full items-center gap-3 border-b border-line-soft px-3 py-2 text-left transition-colors last:border-b-0"
        :class="isChecked(asset.id) ? 'bg-accent/5' : 'hover:bg-panel-2'"
        @click="onCardClick(asset, $event)"
      >
        <span
          class="-my-2 -ml-3 flex w-9 shrink-0 cursor-pointer items-center justify-center self-stretch"
          :title="isChecked(asset.id) ? '取消选择' : '加入批量选择（Ctrl+点击 / Shift+点击范围）'"
          @click.stop="toggleChecked(asset.id)"
        >
          <span
            role="checkbox"
            :aria-checked="isChecked(asset.id)"
            :aria-label="`选择 ${asset.name}`"
            class="pointer-events-none grid size-4 place-items-center rounded border transition-colors"
            :class="
              isChecked(asset.id)
                ? 'border-accent bg-accent text-canvas'
                : 'border-line bg-panel-2 text-transparent group-hover:border-faint'
            "
          >
            <Check :size="10" :stroke-width="3" />
          </span>
        </span>
        <span class="size-10 shrink-0 overflow-hidden rounded-md border border-line bg-panel-2/40">
          <AssetThumb :asset="asset" :size="40" class="size-full" />
        </span>
        <span class="min-w-0 flex-1">
          <span class="block truncate text-xs font-medium text-ink">{{ asset.name }}</span>
          <span v-if="asset.tags.length > 0" class="mt-0.5 block truncate text-[9px] text-faint">
            {{ asset.tags.slice(0, 4).join(' · ') }}
          </span>
        </span>
        <span class="w-16 shrink-0 text-[10px] text-faint">{{ t(`assetType.${asset.type}`) }}</span>
        <span class="w-20 shrink-0">
          <span class="pb-chip" :class="ASSET_STATUS_CLASS[asset.status]">
            {{ t(`assetStatus.${asset.status}`) }}
          </span>
        </span>
        <span class="hidden w-14 shrink-0 text-right font-mono text-[10px] text-faint sm:block">
          {{ asset.currentVersion ? `v${asset.currentVersion}` : '—' }}
        </span>
        <span class="hidden w-24 shrink-0 text-right font-mono text-[10px] text-faint sm:block">
          {{ asset.dimensions.w }}×{{ asset.dimensions.h }}
        </span>
        <span class="hidden w-28 shrink-0 text-right text-[10px] text-faint sm:block">
          {{ relativeTime(asset.updatedAt) }}
        </span>
        <span class="flex w-8 shrink-0 justify-end">
          <button
            type="button"
            class="pb-icon-btn size-6 opacity-0 transition-opacity group-hover:opacity-100"
            title="像素编辑"
            @click.stop="editAsset(asset)"
          >
            <Pencil :size="12" />
          </button>
        </span>
      </button>
    </div>

    <AppModal
      :open="Boolean(selected)"
      wide
      :title="selected?.name ?? ''"
      :description="selected ? `素材 ID ${selected.id}` : ''"
      @update:open="onModalOpen"
    >
      <div v-if="selected" class="grid gap-5 sm:grid-cols-[240px_1fr]">
        <div class="sm:sticky sm:top-0 sm:self-start">
          <button
            type="button"
            class="group relative flex aspect-square w-full cursor-zoom-in items-center justify-center overflow-hidden rounded-xl border border-line bg-panel-2/30"
            :title="selected.animation ? `查看动画（${selected.animation.frameCount ?? '多'} 帧）` : '查看原图'"
            @click="openAssetPreview(selected)"
          >
            <AssetThumb :asset="selected" size="fill" :frame="false" class="size-full" />
            <span
              class="pointer-events-none absolute right-1.5 bottom-1.5 rounded-md bg-black/60 p-1 text-white/80 opacity-0 transition-opacity group-hover:opacity-100"
            >
              <Maximize2 :size="12" />
            </span>
          </button>
          <div class="mt-2 flex items-center justify-between text-[10px] text-faint">
            <span>{{ selected.dimensions.w }} × {{ selected.dimensions.h }} px</span>
            <span class="font-mono">pivot {{ selected.pivot.x }},{{ selected.pivot.y }}</span>
          </div>
          <div v-if="paletteColors.length > 0" class="mt-3">
            <div class="flex items-center justify-between">
              <div class="pb-label">调色板</div>
              <button
                type="button"
                class="text-[10px] text-accent hover:underline"
                title="打开调色板管理"
                @click="openPaletteSettings()"
              >
                管理
              </button>
            </div>
            <p
              class="mt-0.5 text-[10px] leading-relaxed text-faint"
              title="像素化会按这个调色板限色"
            >
              {{ selectedPalette?.name ?? '未命名' }} · {{ paletteColors.length }} 色
            </p>
            <div class="mt-1.5 flex flex-wrap gap-1">
              <span
                v-for="color in paletteColors"
                :key="color"
                :title="color"
                class="size-4 rounded border border-black/30"
                :style="{ background: color }"
              />
            </div>
          </div>

          <div class="mt-3 rounded-lg border border-line-soft bg-canvas/50 p-2.5">
            <div class="flex items-center justify-between">
              <div class="pb-label">质量</div>
              <button
                type="button"
                class="text-[10px] text-accent hover:underline disabled:opacity-50"
                :disabled="qualityBusy"
                title="重新测量当前版本"
                @click="loadQuality(selected.id)"
              >
                重测
              </button>
            </div>
            <p v-if="qualityBusy" class="mt-1 text-[10px] text-faint">测量中…</p>
            <template v-else-if="quality">
              <div class="mt-1 flex flex-wrap gap-1 font-mono text-[10px]">
                <span class="pb-chip">{{ quality.stats.colors }} 色</span>
                <span class="pb-chip" :class="quality.stats.semiAlpha > 0 ? 'text-amber' : ''">
                  半透明 {{ quality.stats.semiAlpha }}
                </span>
                <span class="pb-chip" :class="quality.stats.deadBlackPct > 2 ? 'text-amber' : ''">
                  死黑 {{ quality.stats.deadBlackPct }}%
                </span>
                <span class="pb-chip">
                  {{ quality.grid.scale > 1 ? `${quality.grid.scale}px 格` : '原生' }}
                </span>
                <span class="pb-chip">
                  浅底 {{ Math.round(quality.backdrops.lightShare * 100) }}% · 深底
                  {{ Math.round(quality.backdrops.darkShare * 100) }}%
                </span>
              </div>
              <ul v-if="quality.issues.length > 0" class="mt-1.5 space-y-0.5 text-[10px] text-amber">
                <li v-for="issue in quality.issues" :key="issue">· {{ issue }}</li>
              </ul>
              <p v-else class="mt-1.5 text-[10px] text-faint">各项指标合格。</p>
            </template>
            <p v-else class="mt-1 text-[10px] text-faint">打开后可测量。</p>
          </div>
        </div>

        <div class="space-y-3">
          <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5">
            <span class="pb-chip">{{ t(`assetType.${selected.type}`) }}</span>
            <span v-if="selected.animation" class="pb-chip">
              {{ animationLabel(selected.animation) }}
            </span>
            <span class="text-[11px] text-faint">许可证 {{ selected.license }}</span>
          </div>

          <div class="flex flex-wrap items-center gap-2 rounded-lg border border-line-soft bg-canvas/40 px-2.5 py-1.5">
            <span class="pb-label">评审状态</span>
            <select
              class="pb-input h-7 w-24 py-0 text-[11px]"
              :value="selected.status"
              :disabled="statusBusy || store.busy"
              @change="setStatus"
            >
              <option v-for="status in ASSET_STATUSES" :key="status" :value="status">
                {{ t(`assetStatus.${status}`) }}
              </option>
            </select>
            <span v-if="reviewLinkedCount > 0" class="text-[10px] text-accent">
              批准后，{{ reviewLinkedCount }} 条待验收任务会自动完成
            </span>
            <span v-else class="text-[10px] text-faint">批准后可进地图与导出</span>
          </div>

          <dl class="grid grid-cols-2 gap-x-4 gap-y-2 rounded-xl border border-line bg-panel-2/40 p-3 text-[11px]">
            <div>
              <dt class="text-faint">来源</dt>
              <dd class="mt-0.5 truncate font-mono text-[10px] text-ink">
                {{ SOURCE_KIND[selected.source.kind] ?? selected.source.kind }}
              </dd>
            </div>
            <div>
              <dt class="text-faint">提供方</dt>
              <dd class="mt-0.5 truncate font-mono text-[10px] text-ink">{{ selected.source.provider ?? '—' }}</dd>
            </div>
            <div>
              <dt class="text-faint">工作流</dt>
              <dd class="mt-0.5 truncate font-mono text-[10px] text-ink">{{ selected.source.workflow ?? '—' }}</dd>
            </div>
            <div>
              <dt class="text-faint">当前版本</dt>
              <dd class="mt-0.5 truncate font-mono text-[10px] text-ink">{{ selected.currentVersion ?? '无' }}</dd>
            </div>
            <div>
              <dt class="text-faint">创建</dt>
              <dd class="mt-0.5 truncate font-mono text-[10px] text-ink">{{ formatDate(selected.createdAt) }}</dd>
            </div>
            <div>
              <dt class="text-faint">更新</dt>
              <dd class="mt-0.5 truncate font-mono text-[10px] text-ink">{{ relativeTime(selected.updatedAt) }}</dd>
            </div>
          </dl>

          <div v-if="selected.tags.length > 0">
            <div class="pb-label">标签</div>
            <div class="mt-1.5 flex flex-wrap gap-1.5">
              <span v-for="tag in selected.tags" :key="tag" class="pb-chip">{{ tag }}</span>
            </div>
          </div>

          <div>
            <div
              class="pb-label"
              title="每次保存都会生成新版本，原图始终保留"
            >
              版本
              <span class="ml-1 font-mono text-[9px] text-faint">{{ selected.versions.length }}</span>
            </div>
            <p
              v-if="selected.versions.length === 0"
              class="mt-1.5 rounded-lg border border-dashed border-line px-3 py-3 text-[11px] text-faint"
            >
              还没有版本。保存一次就会出现在这里。
            </p>
            <ul v-if="selected.versions.length > 0" class="mt-1.5 divide-y divide-line-soft rounded-lg border border-line">
              <li
                v-for="version in selected.versions"
                :key="version.id"
                class="flex items-center gap-2 px-3 py-2 text-[11px]"
              >
                <span class="font-mono text-ink">v{{ version.id }}</span>
                <span
                  v-if="currentVersion?.id === version.id"
                  class="rounded bg-green/10 px-1 text-[9px] text-green"
                >
                  当前
                </span>
                <span class="ml-auto font-mono text-[10px] text-faint">{{ formatBytes(version.size) }}</span>
                <span class="font-mono text-[10px] text-faint">{{ version.hash.slice(0, 10) }}</span>
                <button
                  type="button"
                  class="pb-btn h-6 shrink-0 px-1.5 py-0 text-[10px]"
                  title="并排对比两个版本"
                  @click="openCompare(version.id)"
                >
                  对比
                </button>
                <button
                  v-if="currentVersion?.id !== version.id"
                  type="button"
                  class="pb-btn h-6 shrink-0 px-1.5 py-0 text-[10px]"
                  title="把这个版本恢复为当前版本（作为新版本追加，历史不丢）"
                  :disabled="store.busy"
                  @click="restoreVersion(version.id)"
                >
                  恢复
                </button>
                <button
                  v-if="currentVersion?.id !== version.id"
                  type="button"
                  class="pb-icon-btn size-6 shrink-0 text-danger"
                  title="删除此版本（移入项目回收站）"
                  @click="removeVersion(version)"
                >
                  <Trash2 :size="11" />
                </button>
              </li>
            </ul>
          </div>

          <div>
            <div class="pb-label">
              关联任务
              <span class="ml-1 font-mono text-[9px] text-faint">{{ linkedQuests.length }}</span>
            </div>
            <p v-if="linkedQuests.length === 0" class="mt-1.5 text-[11px] text-faint">没有关联任务</p>
            <ul v-else class="mt-1.5 space-y-1">
              <li
                v-for="quest in linkedQuests"
                :key="quest.id"
                class="rounded-md border border-line bg-panel-2/40 px-2.5 py-1.5 text-[11px] text-ink"
              >
                {{ quest.title }}
              </li>
            </ul>
          </div>

          <div>
            <div class="pb-label">
              设定引用
              <span class="ml-1 font-mono text-[9px] text-faint">{{ linkedEntities.length }}</span>
            </div>
            <p v-if="linkedEntities.length === 0" class="mt-1.5 text-[11px] text-faint">
              还没有设定使用这个素材。
            </p>
            <ul v-else class="mt-1.5 space-y-1">
              <li v-for="entity in linkedEntities" :key="entity.id">
                <button
                  type="button"
                  class="flex w-full items-center gap-2 rounded-md border border-line bg-panel-2/40 px-2.5 py-1.5 text-left text-[11px] text-ink transition-colors hover:border-accent/40"
                  @click="openEntity(entity.id)"
                >
                  <BookOpen :size="12" class="text-accent" />
                  <span class="min-w-0 flex-1 truncate">{{ entity.name }}</span>
                  <span class="text-[9px] text-faint">{{ t(`entityKind.${entity.kind}`) }}</span>
                </button>
              </li>
            </ul>
          </div>

          <div>
            <div class="flex items-center justify-between">
              <div class="pb-label">
                地图引用
                <span class="ml-1 font-mono text-[9px] text-faint">{{ currentMapRefs.length }}</span>
              </div>
              <span v-if="mapRefsLoading" class="text-[10px] text-faint">检查中…</span>
            </div>
            <p
              v-if="!mapRefsLoading && currentMapRefs.length === 0"
              class="mt-1.5 text-[11px] text-faint"
            >
              还没有地图引用这个素材。
            </p>
            <ul v-else-if="currentMapRefs.length > 0" class="mt-1.5 space-y-1">
              <li v-for="ref in currentMapRefs" :key="ref.id">
                <button
                  type="button"
                  class="flex w-full items-center gap-2 rounded-md border border-line bg-panel-2/40 px-2.5 py-1.5 text-left text-[11px] text-ink transition-colors hover:border-accent/40"
                  @click="openMapReference(ref)"
                >
                  <MapPin :size="12" class="text-accent" />
                  <span class="min-w-0 flex-1 truncate">{{ ref.name }}</span>
                  <span class="text-[9px] text-faint">{{ ref.roles.join(' / ') }}</span>
                </button>
              </li>
            </ul>
          </div>
        </div>
      </div>

      <template #footer>
        <div class="mr-auto flex flex-wrap items-center gap-3 text-[11px] text-faint">
          <button
            type="button"
            class="inline-flex items-center gap-1 text-danger transition-colors hover:text-danger"
            :disabled="batchBusy"
            title="把素材目录、原图与所有版本移到项目回收站"
            @click="deleteSelected()"
          >
            <Loader2 v-if="batchBusy" :size="12" class="animate-spin" />
            <Trash2 v-else :size="12" />
            删除素材
          </button>
          <button
            type="button"
            class="pb-icon-btn size-7"
            title="打开导出目录"
            @click="openExports()"
          >
            <FolderOpen :size="13" />
          </button>
        </div>
        <button
          type="button"
          class="pb-btn"
          :disabled="exportBusy || !selected?.currentVersion"
          :title="selected?.currentVersion ? '把当前版本复制到 exports/' : '还没有可导出的版本'"
          @click="exportSelected()"
        >
          <Loader2 v-if="exportBusy" :size="14" class="animate-spin" />
          <Download v-else :size="14" />
          导出
        </button>
        <button
          v-if="selected?.source.kind === 'generated' || selected?.source.kind === 'procedural'"
          type="button"
          class="pb-btn"
          :disabled="anyAssetModalOpen || !selected?.currentVersion || Boolean(selected?.animation)"
          :title="
            selected?.animation
              ? '动画素材暂不支持局部重绘'
              : selected?.currentVersion
                ? '涂出区域后重新生成，只替换标注的地方'
                : '先保存一个版本再局部重绘'
          "
          @click="openInpaint()"
        >
          <Wand2 :size="14" />
          局部重绘
        </button>
                <button
          type="button"
          class="pb-btn"
          :disabled="
            anyAssetModalOpen ||
            Boolean(selected?.animation) ||
            (selected?.source.kind === 'blank' && !selected?.currentVersion)
          "
          :title="
            selected?.animation
              ? '动画素材暂不支持像素化'
              : selected?.source.kind === 'blank' && !selected?.currentVersion
                ? '先在像素编辑器里画几笔并保存一个版本'
                : '像素完美后处理：量化、抖动、去杂点与描边'
          "
          @click="openPostProcess()"
        >
          <Sparkles :size="14" />
          像素化
        </button>
        <button
          v-if="nativeSource"
          type="button"
          class="pb-btn"
          :disabled="anyAssetModalOpen"
          title="从生成原图重新像素化；不包含后续手绘或局部重绘"
          @click="openPostProcess('native')"
        >
          <RefreshCw :size="14" />
          从生成原图重新像素化（{{ nativeSource.width }}×{{ nativeSource.height }}）
        </button>
        <button
          type="button"
          class="pb-btn pb-btn-primary"
          :disabled="anyAssetModalOpen"
          @click="openEditor()"
        >
          <Pencil :size="14" />
          像素编辑
        </button>
      </template>
    </AppModal>

    <InpaintDialog v-model:open="inpaintOpen" :asset="inpaintTarget" />


    <AppModal
      :open="newAssetOpen"
      title="新建素材"
      description="创建空白画布并直接打开像素编辑器。"
      @update:open="newAssetOpen = $event"
    >
      <div class="space-y-3">
        <label class="flex flex-col gap-1">
          <span class="pb-label">素材名称</span>
          <input
            v-model="newAsset.name"
            class="pb-input h-8 py-1 text-xs"
            maxlength="80"
            placeholder="例如：主角 / 传送门"
            aria-label="新建素材名称"
          />
        </label>
        <div class="grid grid-cols-2 gap-2">
          <label class="flex flex-col gap-1">
            <span class="pb-label">类型</span>
            <select v-model="newAsset.type" class="pb-input h-8 py-1 text-xs" aria-label="新建素材类型">
              <option v-for="type in ASSET_TYPES" :key="type" :value="type">
                {{ t(`assetType.${type}`) }}
              </option>
            </select>
          </label>
          <div class="flex flex-col gap-1">
            <span class="pb-label">快速尺寸</span>
            <div class="flex flex-wrap gap-1">
              <button
                v-for="size in [16, 24, 32, 48, 64]"
                :key="size"
                type="button"
                class="pb-chip px-1.5 py-0.5 font-mono text-[10px] hover:border-accent hover:text-accent"
                @click="applyNewAssetSize(size)"
              >
                {{ size }}
              </button>
            </div>
          </div>
        </div>
        <div class="grid grid-cols-2 gap-2">
          <label class="flex flex-col gap-1">
            <span class="pb-label">宽（px）</span>
            <input
              v-model.number="newAsset.width"
              type="number"
              min="1"
              max="2048"
              class="pb-input h-8 py-1 text-xs"
              aria-label="新建素材宽度"
            />
          </label>
          <label class="flex flex-col gap-1">
            <span class="pb-label">高（px）</span>
            <input
              v-model.number="newAsset.height"
              type="number"
              min="1"
              max="2048"
              class="pb-input h-8 py-1 text-xs"
              aria-label="新建素材高度"
            />
          </label>
        </div>
        <p v-if="newAssetError" class="rounded-lg border border-danger/25 bg-danger/10 px-3 py-2 text-xs text-danger">
          {{ newAssetError }}
        </p>
      </div>
      <template #footer>
        <button type="button" class="pb-btn" @click="newAssetOpen = false">取消</button>
        <button
          type="button"
          class="pb-btn pb-btn-primary"
          :disabled="store.busy"
          @click="createNewAsset()"
        >
          <Loader2 v-if="store.busy" :size="14" class="animate-spin" />
          <Plus v-else :size="14" />
          创建并开始绘制
        </button>
      </template>
    </AppModal>

    <AppModal
      :open="postOpen"
      wide
      title="像素完美处理"
      description="按原生网格重建并限色；结果可叠在浅底、深底上对照。"
      @update:open="onPostModal"
    >
      <div v-if="selected" class="grid gap-5 sm:grid-cols-[280px_1fr]">
        <div class="space-y-3">
          <div class="space-y-2">
            <label class="flex flex-col gap-1">
              <span class="pb-label">处理来源</span>
              <select
                :value="postSource"
                :disabled="postSaving"
                class="pb-input h-8 py-1 text-xs"
                aria-label="像素化处理来源"
                @change="selectPostSource(value($event) as PostProcessSource)"
              >
                <option value="current">当前图像</option>
                <option v-if="nativeSource" value="native">生成原图（{{ nativeSource.width }}×{{ nativeSource.height }}）</option>
              </select>
            </label>
            <p v-if="postSource === 'native'" class="text-xs text-amber" role="note">
              从生成原图重新像素化，不包含后续手绘或局部重绘。原图 {{ nativeSource?.width }}×{{ nativeSource?.height }}。
            </p>
          </div>
          <div class="flex items-center justify-between gap-2">
            <div class="pb-segmented" role="tablist" aria-label="像素化设置分页">
              <button
                v-for="tab in POST_TABS"
                :key="tab.id"
                type="button"
                role="tab"
                class="pb-segmented-item text-[10px]"
                :class="postTab === tab.id ? 'pb-segmented-item-active' : ''"
                :aria-selected="postTab === tab.id"
                @click="postTab = tab.id"
              >
                {{ tab.label }}
              </button>
            </div>
            <button
              type="button"
              class="pb-chip px-2 py-0.5 text-[10px] hover:border-accent hover:text-accent"
              :title="postRecommendation.hd2d ? '恢复当前项目的 HD-2D 推荐参数并重新预览' : '恢复适合当前素材的推荐参数并重新预览'"
              @click="applyRecommendedSettings()"
            >
              推荐设置
            </button>
          </div>
          <p v-if="postRecommendation.hd2d" class="text-xs text-muted" role="note">
            当前项目的 HD-2D 推荐：自动取色、不裁边、不清理细节；可手动调整，恢复推荐才会重置。
            {{ postRecommendation.warning }}
          </p>
          <div v-show="postTab === 'grid'" class="space-y-3">
          <div class="space-y-2 rounded-lg border border-line-soft bg-canvas/60 p-3">
            <div class="flex items-center justify-between">
              <span class="pb-label">像素网格</span>
              <span v-if="postPreview" class="font-mono text-[10px] text-faint">
                {{ postPreview.grid.scale > 1 ? `每格 ${postPreview.grid.scale}px` : '原生 1:1' }}
              </span>
            </div>
            <div class="flex flex-wrap gap-1">
              <button
                v-for="mode in GRID_MODES"
                :key="mode"
                type="button"
                class="pb-chip px-2 py-0.5 text-[10px]"
                :class="gridMode === mode ? 'border-accent text-accent' : ''"
                @click="gridMode = mode"
              >
                {{ GRID_LABELS[mode] }}
              </button>
            </div>
            <div v-if="gridMode === 'manual'" class="grid grid-cols-3 gap-2">
              <label class="flex flex-col gap-1">
                <span class="pb-label">格子</span>
                <input v-model.number="gridManual.scale" type="number" min="2" max="64" class="pb-input h-7 py-0 text-xs" />
              </label>
              <label class="flex flex-col gap-1">
                <span class="pb-label">X 偏移</span>
                <input v-model.number="gridManual.offsetX" type="number" min="0" max="63" class="pb-input h-7 py-0 text-xs" />
              </label>
              <label class="flex flex-col gap-1">
                <span class="pb-label">Y 偏移</span>
                <input v-model.number="gridManual.offsetY" type="number" min="0" max="63" class="pb-input h-7 py-0 text-xs" />
              </label>
            </div>
          </div>

          <div class="grid grid-cols-2 gap-2">
            <label class="flex flex-col gap-1">
              <span class="pb-label">目标宽</span>
              <input v-model.number="postOptions.width" type="number" min="1" max="2048" class="pb-input h-8 py-1 text-xs" />
            </label>
            <label class="flex flex-col gap-1">
              <span class="pb-label">目标高</span>
              <input v-model.number="postOptions.height" type="number" min="1" max="2048" class="pb-input h-8 py-1 text-xs" />
            </label>
          </div>

          <div class="flex flex-wrap items-center gap-1">
            <span class="pb-label mr-1">长边</span>
            <button
              type="button"
              class="pb-chip px-2 py-0.5 text-[10px] hover:border-accent hover:text-accent"
              title="保持网格重建后的原生尺寸"
              @click="useNativeSize()"
            >
              原生
            </button>
            <button
              v-for="size in SIZE_PRESETS"
              :key="size"
              type="button"
              class="pb-chip px-2 py-0.5 font-mono text-[10px] hover:border-accent hover:text-accent"
              :title="`把长边缩到 ${size}px 并重新预览`"
              @click="applySizePreset(size)"
            >
              {{ size }}
            </button>
          </div>

          </div>

          <div v-show="postTab === 'color'" class="space-y-3">
          <div class="grid grid-cols-2 gap-2">
            <label class="flex flex-col gap-1">
              <span class="pb-label">调色板</span>
              <select v-model="paletteMode" class="pb-input h-8 py-1 text-xs">
                <option value="palette">项目调色板</option>
                <option value="auto">自动取色</option>
              </select>
            </label>
            <label class="flex flex-col gap-1">
              <span class="pb-label">{{ paletteMode === 'auto' ? '颜色数' : '上限' }}</span>
              <input
                v-model.number="postOptions.maxColors"
                type="number"
                min="2"
                max="64"
                class="pb-input h-8 py-1 text-xs"
                :disabled="paletteMode === 'palette'"
                :title="
                  paletteMode === 'palette'
                    ? '使用项目调色板时，颜色由调色板本身决定'
                    : '自动取色时最多保留的颜色数'
                "
              />
            </label>
          </div>

          <div class="flex flex-wrap gap-1">
            <span
              v-for="color in paletteMode === 'palette' ? postOptions.colors : postPreview?.colors ?? []"
              :key="color"
              :title="color"
              class="size-4 rounded border border-black/30"
              :style="{ background: color }"
            />
          </div>

          </div>

          <div v-show="postTab === 'effect'" class="space-y-3">
          <div class="grid grid-cols-2 gap-2">
            <label class="flex flex-col gap-1">
              <span class="pb-label">抖动</span>
              <select v-model="postOptions.dither" class="pb-input h-8 py-1 text-xs">
                <option v-for="mode in DITHER_MODES" :key="mode" :value="mode">
                  {{ DITHER_LABELS[mode] }}
                </option>
              </select>
            </label>
            <label class="flex flex-col gap-1">
              <span class="pb-label">抖动强度</span>
              <input
                v-model.number="postOptions.ditherStrength"
                type="range"
                min="0.1"
                max="1"
                step="0.05"
                class="accent-[#f2b84b]"
                :disabled="postOptions.dither === 'none'"
              />
            </label>
          </div>

          <div class="grid grid-cols-2 gap-2">
            <label class="flex flex-col gap-1">
              <span class="pb-label">透明阈值</span>
              <input v-model.number="postOptions.alphaThreshold" type="number" min="1" max="255" class="pb-input h-8 py-1 text-xs" />
            </label>
            <label class="flex flex-col gap-1">
              <span class="pb-label">描边颜色</span>
              <ColorField v-model="postOptions.outlineColor" title="描边颜色" />
            </label>
          </div>

          <div class="space-y-2 rounded-lg border border-line-soft bg-canvas/60 p-3">
            <label class="flex items-center gap-2 text-xs text-muted">
              <input v-model="postOptions.trim" type="checkbox" class="size-4 accent-[#f2b84b]" />
              裁切透明边
            </label>
            <label class="flex items-center gap-2 text-xs text-muted">
              <input v-model="postOptions.cleanup" type="checkbox" class="size-4 accent-[#f2b84b]" />
              去杂点 / 去抗锯齿孤点
            </label>
            <label class="flex items-center gap-2 text-xs text-muted">
              <input v-model="postOptions.outline" type="checkbox" class="size-4 accent-[#f2b84b]" />
              1px 深色描边
            </label>
            <label class="flex items-center gap-2 text-xs text-muted">
              <input v-model="postOptions.checkSeam" type="checkbox" class="size-4 accent-[#f2b84b]" />
              瓦片接缝检查
            </label>
          </div>

          </div>

          <button type="button" class="pb-btn w-full" :disabled="postBusy" @click="runPreview()">
            <Loader2 v-if="postBusy" :size="14" class="animate-spin" />
            <RefreshCw v-else :size="14" />
            重新预览
          </button>
        </div>

        <div class="flex min-w-0 flex-col gap-3">
          <div class="flex flex-wrap items-center gap-2">
            <span class="pb-label">对比预览</span>
            <span class="hidden text-[10px] text-faint sm:inline">点图片看大图 · 空格拖动平移</span>
            <div class="ml-auto flex flex-wrap items-center gap-1">
              <button
                v-for="pane in BACKDROP_PANES"
                :key="pane"
                type="button"
                class="pb-segmented-item text-[10px]"
                :class="postBackdrop === pane ? 'pb-segmented-item-active !text-accent' : ''"
                :aria-pressed="postBackdrop === pane"
                :title="
                  pane === 'light'
                    ? '叠在浅宣纸底上：看暗边是否还清楚'
                    : pane === 'dark'
                      ? '叠在深战斗底上：看亮边是否还清楚'
                      : '带透明的原像素'
                "
                @click="postBackdrop = pane"
              >
                {{ BACKDROP_LABELS[pane] }}
              </button>
              <span class="mx-0.5 h-4 w-px bg-line"></span>
              <template v-if="postPreview">
                <button type="button" class="pb-icon-btn size-6 text-[12px]" title="缩小" @click="stepPostZoom(-1)">−</button>
                <span class="w-10 text-center font-mono text-[10px] text-ink">
                  {{ postFit ? '适应' : `${postZoom}×` }}
                </span>
                <button type="button" class="pb-icon-btn size-6 text-[12px]" title="放大" @click="stepPostZoom(1)">+</button>
                <button
                  type="button"
                  class="pb-icon-btn size-6"
                  :class="postFit ? 'pb-tool-active' : ''"
                  title="适应预览区 (F)"
                  @click="resetPostView()"
                >
                  <ViewFitIcon :size="12" />
                </button>
                <button
                  v-for="zoomLevel in POST_ZOOMS"
                  :key="zoomLevel"
                  type="button"
                  class="pb-chip px-1.5 py-0 text-[10px]"
                  :class="!postFit && postZoom === zoomLevel ? 'border-accent text-accent' : ''"
                  :disabled="postPreview.width * zoomLevel > 2048 || postPreview.height * zoomLevel > 2048"
                  :title="`按 ${zoomLevel}× 整数放大查看`"
                  @click="setPostZoom(zoomLevel)"
                >
                  {{ zoomLevel }}×
                </button>
              </template>
            </div>
          </div>

          <figure class="relative m-0 min-w-0">
            <button
              type="button"
              class="absolute top-2 right-2 z-10 rounded bg-black/55 p-1 text-white/80 transition-colors hover:bg-black/75 hover:text-white"
              title="查看大图"
              @click.stop="openPostPreview(postBackdrop === 'before' ? 'before' : 'result')"
            >
              <Maximize2 :size="11" />
            </button>
            <div
              class="transparency relative mx-auto overflow-hidden rounded-lg border border-line"
              :style="{
                cursor: postCursor,
                width: postFitWidth,
                aspectRatio: postPreview ? `${postPreview.width} / ${postPreview.height}` : '1 / 1',
              }"
              @wheel.prevent="onPostWheel"
              @pointerdown="onPostPointerDown"
              @pointermove="onPostPointerMove"
              @pointerup="onPostPointerUp"
              @pointercancel="onPostPointerUp"
              @pointerleave="onPostPointerUp"
              @click="openPostPreview(postBackdrop === 'before' ? 'before' : 'result')"
            >
              <div class="flex h-full w-full items-center justify-center p-2">
                <img
                  v-if="postBackdrop === 'before' ? postBeforeURL : postPreview && !postBusy"
                  :src="postBackdrop === 'before' ? postBeforeURL : postShown"
                  :alt="BACKDROP_LABELS[postBackdrop]"
                  class="pixelated block"
                  :class="postFit ? 'h-full w-full object-contain' : 'max-h-none max-w-none shrink-0'"
                  :style="postFit
                    ? {}
                    : {
                        width: postPreview ? `${postPreview.width}px` : 'auto',
                        height: postPreview ? `${postPreview.height}px` : 'auto',
                        ...postViewStyle,
                      }"
                />
                <Loader2 v-else-if="postBusy" :size="18" class="animate-spin text-faint" />
                <span v-else-if="!postPreview && postBackdrop !== 'before'" class="text-[11px] text-faint">
                  点击「重新预览」
                </span>
                <span v-else class="text-[11px] text-faint">加载中…</span>
              </div>
            </div>
          </figure>

          <div
            v-if="postPreview"
            class="grid grid-cols-2 gap-x-4 gap-y-1.5 rounded-lg border border-line-soft bg-canvas/40 px-3 py-2 font-mono text-[10px] sm:grid-cols-4"
          >
            <div class="flex items-baseline justify-between gap-2">
              <span class="text-faint">尺寸</span>
              <span class="text-ink">{{ postPreview.width }}×{{ postPreview.height }}</span>
            </div>
            <div class="flex items-baseline justify-between gap-2">
              <span class="text-faint">色数</span>
              <span class="text-ink">
                {{ postPreview.colors.length }}
                <span v-if="postPreview.sourceStats.colors > postPreview.colors.length" class="text-faint">
                  ← {{ postPreview.sourceStats.colors }}
                </span>
              </span>
            </div>
            <div
              class="flex items-baseline justify-between gap-2"
              :class="postPreview.stats.semiAlpha > 0 ? 'text-amber' : ''"
              title="像素画不应有半透明像素"
            >
              <span class="text-faint">半透明</span>
              <span>{{ postPreview.stats.semiAlpha }}</span>
            </div>
            <div
              class="flex items-baseline justify-between gap-2"
              :class="postPreview.stats.deadBlackPct > 2 ? 'text-amber' : ''"
              title="亮度低于 25 的像素占比"
            >
              <span class="text-faint">死黑</span>
              <span>{{ postPreview.stats.deadBlackPct }}%</span>
            </div>
            <div class="flex items-baseline justify-between gap-2">
              <span class="text-faint">网格</span>
              <span class="text-ink">
                {{ postPreview.grid.scale > 1 ? `${postPreview.grid.scale}px` : '原生' }}
              </span>
            </div>
            <div v-if="postBackdrop === 'light' || postBackdrop === 'dark'" class="flex items-baseline justify-between gap-2">
              <span class="text-faint">轮廓可读</span>
              <span class="text-ink">{{ Math.round(postBackdropShare * 100) }}%</span>
            </div>
            <div v-if="postOptions.checkSeam" class="col-span-2 flex items-baseline justify-between gap-2">
              <span class="text-faint">接缝</span>
              <span class="text-ink">
                左右 {{ Math.round(postPreview.seam.leftRight * 100) }}% · 上下
                {{ Math.round(postPreview.seam.topBottom * 100) }}%
              </span>
            </div>
            <div v-if="postPreview.simulated" class="col-span-2 text-accent">浏览器模拟预览</div>
          </div>
        </div>
      </div>

      <template #footer>
        <span v-if="postStale" class="mr-auto text-[11px] text-amber">
          参数已修改，先「重新预览」再保存。
        </span>
        <span v-else-if="postPreview?.simulated" class="mr-auto text-[11px] text-faint">
          浏览器模式无法栅格化，保存的是模拟版本。
        </span>
        <button type="button" class="pb-btn" @click="postOpen = false">取消</button>
        <button
          type="button"
          class="pb-btn pb-btn-primary"
          :disabled="!postCanSave"
          @click="savePostProcessed()"
        >
          <Loader2 v-if="postSaving" :size="14" class="animate-spin" />
          <Sparkles v-else :size="14" />
          保存为新版本
        </button>
      </template>
    </AppModal>

    <AppModal
      :open="compareOpen"
      wide
      title="版本对比"
      :description="selected ? `${selected.name} · 只读` : ''"
      @update:open="onCompareModal"
    >
      <div v-if="selected" class="space-y-3">
        <div class="grid grid-cols-2 gap-3">
          <label class="flex flex-col gap-1">
            <span class="pb-label">基准版本</span>
            <select v-model="compareBase" class="pb-input h-8 py-1 text-xs" @change="loadCompareImages()">
              <option v-for="version in selected.versions" :key="version.id" :value="version.id">
                v{{ version.id }}
              </option>
            </select>
          </label>
          <label class="flex flex-col gap-1">
            <span class="pb-label">对比版本</span>
            <select v-model="compareTarget" class="pb-input h-8 py-1 text-xs" @change="loadCompareImages()">
              <option v-for="version in selected.versions" :key="version.id" :value="version.id">
                v{{ version.id }}
              </option>
            </select>
          </label>
        </div>

        <div class="grid grid-cols-2 gap-3">
          <div>
            <div class="flex items-center justify-between text-[10px] text-faint">
              <span class="font-mono text-ink">v{{ compareBase }}</span>
              <span v-if="compareBase === selected.currentVersion">当前</span>
            </div>
            <div class="transparency mt-1 flex h-[260px] items-center justify-center rounded-lg border border-line p-2">
              <Loader2 v-if="compareBusy" :size="18" class="animate-spin text-faint" />
              <img
                v-else-if="compareUrls.base"
                :src="compareUrls.base"
                alt="基准版本"
                class="pixelated max-h-full w-auto max-w-full"
              />
              <span v-else class="text-[11px] text-faint">没有可显示的图片</span>
            </div>
          </div>
          <div>
            <div class="flex items-center justify-between text-[10px] text-faint">
              <span class="font-mono text-ink">v{{ compareTarget }}</span>
              <span v-if="compareTarget === selected.currentVersion">当前</span>
            </div>
            <div class="transparency mt-1 flex h-[260px] items-center justify-center rounded-lg border border-line p-2">
              <Loader2 v-if="compareBusy" :size="18" class="animate-spin text-faint" />
              <img
                v-else-if="compareUrls.target"
                :src="compareUrls.target"
                alt="对比版本"
                class="pixelated max-h-full w-auto max-w-full"
              />
              <span v-else class="text-[11px] text-faint">没有可显示的图片</span>
            </div>
          </div>
        </div>

        <p v-if="compareBase === compareTarget" class="text-[10px] text-faint">
          两侧选择了同一个版本；切换其中一个下拉框即可比较差异。
        </p>
        <p v-else class="text-[10px] text-faint">
          两版并排按最近邻显示。
          <template v-if="store.info.mode === 'browser'">浏览器预览用缩略图代替版本文件。</template>
        </p>
      </div>

      <template #footer>
        <button type="button" class="pb-btn" @click="compareOpen = false">关闭</button>
      </template>
    </AppModal>
  </div>
</template>
