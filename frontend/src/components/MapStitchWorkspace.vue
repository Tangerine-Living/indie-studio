<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { ChevronLeft, Download, ImagePlus, LoaderCircle, Plus, Sparkles, Trash2 } from 'lucide-vue-next'
import type { GameMap } from '../domain/types'
import { platform } from '../platform'
import { useAppStore } from '../stores/app'
import { useMapStitchStore } from '../stores/mapStitch'
import type { MapStitchBlock, MapStitchPreview, MapStitchUpdate, StitchRect } from '../maps/stitchTypes'
import { confirmDialog } from '../lib/dialogs'
import { mapSnapshotKey } from '../maps/sourceSnapshot'
import ZoomControls from './ZoomControls.vue'
import { modalStackSize } from '../lib/modalStack'

const props = defineProps<{ map: GameMap; sourcePNG: () => Promise<string>; dirty: boolean }>()
const emit = defineEmits<{ close: []; applied: [map: GameMap] }>()
const app = useAppStore()
const stitch = useMapStitchStore()
const workspace = computed(() => stitch.current)
const preview = ref<MapStitchPreview | null>(null)
/** 本地渲染的中心图：打开瞬间就能看到地图，后端合成预览随后覆盖它。 */
const centerImage = ref('')
let centerPromise: Promise<string> | null = null
/** 中心图只渲染一次：既用于建立拼接工作区，也用于本地即时显示。 */
function centerSource(): Promise<string> {
  if (!centerPromise) {
    centerPromise = props.sourcePNG().then((url) => {
      if (alive) centerImage.value = url
      return url
    })
  }
  return centerPromise
}
const previewing = ref(false)
const error = ref('')
const selected = ref('center')
/** 生成提示词：默认由项目调色板、瓦片尺寸和风格指南拼成，用户可改。 */
const paletteColors = computed(() => {
  const paletteId = app.session?.project.settings.defaultPaletteId
  const palette = app.palettes.find((item) => item.id === paletteId) ?? app.palettes[0]
  return (palette?.colors ?? []).slice(0, 16)
})
function buildStitchPrompt(): string {
  const tile = props.map.tileSize
  const colors = paletteColors.value.join(', ')
  const lines = [
    'Continue this top-down 2.5D pixel-art game map into the transparent masked area.',
    `Match the reference exactly: ${tile}px tile grid, the same palette${colors ? ` (${colors})` : ''}, the same light direction, outline weight and texture density.`,
    'Connect roads, rivers, cliffs and terrain edges across the seam so no break is visible.',
    'Fill only the masked region; keep the supplied reference pixels untouched and do not shift them.',
    'Output the same image size as the input.',
    'Pixel-aligned hard edges: no anti-aliasing, no gradients, no blur, no text, no UI, no borders, no grid lines, no watermark.',
  ]
  const style = app.styleGuideText()
  if (style) lines.push(`Style: ${style}.`)
  return lines.join(' ')
}
const prompt = ref(buildStitchPrompt())
const provider = ref<'comfyui' | 'openai'>(
  app.editorSettings?.stitchProvider === 'comfyui' || app.editorSettings?.stitchProvider === 'openai'
    ? app.editorSettings.stitchProvider
    : (app.aiSettings?.defaultProvider ?? 'comfyui'),
)
// 文案、通道、目标块变化或离开工作区时撤回旧文字授权。
watch([prompt, provider, selected], () => stitch.cancelPromptPreparation(), { flush: 'sync' })
const fileInput = ref<HTMLInputElement | null>(null)
const stage = ref<HTMLDivElement | null>(null)
/** 拼接画布的视图：界面上看到的位移与缩放，和像素编辑/地图同一套手感。 */
const view = reactive({ x: 0, y: 0, scale: 0.35 })
let sequence = 0
let alive = true
let pan: { clientX: number; clientY: number; x: number; y: number } | null = null
const spaceDown = ref(false)
/** 自适应：窗口/面板变化时保持整张中心图可见，直到用户自己缩放或平移。 */
const autoFit = ref(true)
/** 首次适配完成前先不显示画面，避免先用默认视图闪一下再跳。 */
const ready = ref(false)
let stageObserver: ResizeObserver | null = null
const center = computed(() => ({ id: 'center', x: 0, y: 0, width: props.map.width * props.map.tileSize, height: props.map.height * props.map.tileSize, hasImage: true, hasCandidate: false, feather: {top:0,right:0,bottom:0,left:0} } as MapStitchBlock))
const blocks = computed(() => [center.value, ...(workspace.value?.blocks ?? []).filter((b) => b.id !== 'center')])
const block = computed(() => blocks.value.find((b) => b.id === selected.value) ?? center.value)
const busy = computed(() => stitch.busy || app.mapStitchBusy)
const pending = computed(() => Boolean(workspace.value?.blocks.some((b) => b.jobId)))
const selectedJob = computed(() => app.aiJobs.find((job) => job.id === block.value.jobId))
const bounds = computed(() => {
  const rects = blocks.value
  const x = Math.min(0, ...rects.map((b) => b.x)), y = Math.min(0, ...rects.map((b) => b.y))
  return {x,y,width: Math.max(...rects.map((b) => b.x + b.width)) - x, height: Math.max(...rects.map((b) => b.y + b.height)) - y}
})
const stale = computed(() => props.dirty || Boolean(workspace.value && mapSnapshotKey(workspace.value.sourceMap) !== mapSnapshotKey(props.map)))
const previewRevision = ref(-1)
const hasCandidate = computed(() => workspace.value?.blocks.some((b) => b.hasCandidate))
const layoutLocked = computed(() => Boolean(workspace.value?.blocks.some((b) => b.hasImage || b.hasCandidate)))
const blockNumber = computed(() => {
  const index = workspace.value?.blocks.findIndex((b) => b.id === block.value.id) ?? -1
  return index < 0 ? '' : `${index + 1} / ${workspace.value?.blocks.length}`
})
/** 把后端的状态提示翻译成下一步操作，而不是常驻一个看不出用途的警告框。 */
const emptyHint = computed(() => {
  const warning = preview.value?.warning ?? ''
  if (warning.includes('非透明')) return '还没有已确认的新分块：先在周边分块生成或上传图片，点「确认并写回地图」后会自动切片并保存地图。'
  if (warning.includes('正在生成')) return '分块生成中：完成后先检查接缝并确认，再采用拼接。'
  if (warning.includes('已变化')) return '来源地图或图集已变化：请「存档并重新开始」，以当前地图建立新快照。'
  if (warning.includes('已应用')) return '这份草稿已采用：返回地图检查，或基于当前地图重新开始。'
  return warning
})
function rectStyle(rect: StitchRect) {
  return {
    left: `${rect.x - bounds.value.x}px`,
    top: `${rect.y - bounds.value.y}px`,
    width: `${rect.width}px`,
    height: `${rect.height}px`,
  }
}
/**
 * 适应窗口：把中心图铺满可视区并居中。周边分块用滚轮/拖动查看，
 * 这样打开后看到的是可编辑的地图本身，而不是缩成一团的整块包围盒。
 */
function fitStitchView() {
  const box = stage.value
  if (!box) return
  const pad = 40
  const target = center.value
  const scale = Math.min(
    (box.clientWidth - pad) / target.width,
    (box.clientHeight - pad) / target.height,
  )
  if (!Number.isFinite(scale) || scale <= 0) return
  view.scale = Math.min(4, Math.max(0.05, scale))
  view.x = (box.clientWidth - target.width * view.scale) / 2 - (target.x - bounds.value.x) * view.scale
  view.y = (box.clientHeight - target.height * view.scale) / 2 - (target.y - bounds.value.y) * view.scale
  ready.value = true
}

/** 以舞台上的某一点为中心缩放，滚轮与按钮共用。 */
function zoomAt(nextScale: number, anchorX?: number, anchorY?: number) {
  const box = stage.value
  if (!box) return
  autoFit.value = false
  const scale = Math.min(4, Math.max(0.05, nextScale))
  const ax = anchorX ?? box.clientWidth / 2
  const ay = anchorY ?? box.clientHeight / 2
  const worldX = (ax - view.x) / view.scale
  const worldY = (ay - view.y) / view.scale
  view.scale = scale
  view.x = ax - worldX * scale
  view.y = ay - worldY * scale
}
function download(dataURL: string, name: string) {
  const a = document.createElement('a'); a.href = dataURL; a.download = name; a.click()
}
async function refreshPreview() {
  const ws = workspace.value
  if (!ws) return
  const request = ++sequence
  previewing.value = true
  error.value = ''
  try {
    // 空参数表示合成全部候选：预览始终显示确认后会得到的结果。
    const result = await platform.previewMapStitch(ws.mapId, ws.id, ws.revision, '')
    if (request !== sequence || !alive) return
    preview.value = result; previewRevision.value = ws.revision
  } catch (raw) {
    if (request === sequence && alive) { preview.value = null; error.value = raw instanceof Error ? raw.message : '无法合成预览' }
  } finally { if (request === sequence) previewing.value = false }
}
async function mutate(update: MapStitchUpdate) {
  const before = workspace.value
  const next = await stitch.update(update)
  if (next && update.action === 'expand' && update.blockId) {
    const added = next.blocks.find((item) => !before?.blocks.some((old) => old.id === item.id))
    if (added) selected.value = added.id
  }
}
/** 分块布局选项：大图会自动细分，超出预设值时也要能显示当前值。 */
const splitOptions = computed(() => {
  const base = [4, 8, 12, 16, 20, 24, 32]
  const current = workspace.value?.split
  return current && !base.includes(current) ? [...base, current].sort((a, b) => a - b) : base
})
function setLayout(split = workspace.value?.split ?? 4, x = workspace.value?.overlapX ?? 15, y = workspace.value?.overlapY ?? 15) {
  void mutate({ action: 'layout', split, overlapX: x, overlapY: y })
}
async function upload(event: Event) {
  error.value = ''
  const input = event.target as HTMLInputElement, file = input.files?.[0]
  input.value = ''
  const ws = workspace.value, target = block.value
  if (!file || !ws || target.id === 'center') return
  if (file.size > 32 * 1024 * 1024) { error.value = '单块图片不能超过 32 MB'; return }
  // 捕获目标和版本，读取文件时切块/改布局不会把结果写到另一块。
  const data = await new Promise<string>((resolve, reject) => {
    const reader = new FileReader(); reader.onload = () => resolve(String(reader.result)); reader.onerror = () => reject(new Error('读取图片失败')); reader.readAsDataURL(file)
  }).catch((raw) => { error.value = String(raw); return '' })
  if (!alive || !data) return
  if (workspace.value?.id !== ws.id || workspace.value.revision !== ws.revision || selected.value !== target.id) {
    error.value = '读取图片期间分块已变化，未写入；请重新选择该块上传'
    return
  }
  await mutate({action:'upload',blockId:target.id,imageDataURL:data})
  selected.value = target.id
}
async function removeContent() {
  if (!await confirmDialog({title:'移除此分块内容',message:'这会从草稿中移除该块的已确认图片和候选。原地图不变；尚未采用的地图也不会写入。',confirmText:'移除分块内容',tone:'danger'})) return
  await mutate({action:'remove',blockId:block.value.id})
}
async function getTemplate() {
  error.value = ''
  const ws = workspace.value, item = block.value
  if (!ws || item.id === 'center') return
  try {
    const frames = await platform.getMapStitchTemplate(ws.mapId, ws.id, ws.revision, item.id)
    if (!alive || workspace.value?.id !== ws.id || workspace.value.revision !== ws.revision || block.value.id !== item.id) throw new Error('分块布局已变化，请重新下载当前版本的模板')
    download(frames.base, 'map-overlap-template.png')
    download(frames.mask, 'map-generation-mask.png')
  } catch (raw) { error.value = raw instanceof Error ? raw.message : '无法下载参考模板' }
}
async function generate() { error.value = ''; await stitch.generate(block.value.id, provider.value, prompt.value) }
async function apply(silent = false) {
  error.value = ''
  if (props.dirty || hasCandidate.value || previewRevision.value !== workspace.value?.revision) return false
  if (!silent) {
    const ok = await confirmDialog({ title:'采用地图拼接', message:'只把已确认分块的新增像素精确切片到新图集，原地图格子保持不变。采用后可在地图中撤销；继续向外拼接需建立新的中心快照。', confirmText:'采用拼接' })
    if (!ok) return false
  }
  const result = await stitch.apply()
  if (!result || !alive) return false
  emit('applied', result)
  return true
}

/** 确认分块后直接写回地图：不必再点「存档并重新开始」，也不会丢工作区。 */
async function confirmBlock() {
  error.value = ''
  if (!block.value.hasCandidate || busy.value) return
  const confirmed = await stitch.update({ action: 'confirm', blockId: block.value.id })
  if (!confirmed) return
  // 先等预览算完，确保写回的像素与用户刚看到的一致。
  await refreshPreview()
  if (!preview.value?.canApply) {
    error.value = preview.value?.warning || '该分块没有新增像素可写回；已保留确认结果，可继续补其它分块'
    return
  }
  await apply(true)
}
async function reset() {
  error.value = ''
  if (await stitch.reset()) {
    if (props.dirty) emit('close')
    else await open()
  }
}
async function open() {
  const opened = await stitch.open(props.map, centerSource)
  if (!alive) return
  if (!opened) { emit('close'); return }
  selected.value = workspace.value?.blocks.find((b) => b.hasCandidate || b.jobId)?.id ?? 'center'
  // 草稿加载完成后再对齐一次：分块集合可能刚建立，视口应按它重新适配。
  if (autoFit.value) fitStitchView()
  await refreshPreview()
}
function pointerDown(event: PointerEvent) {
  if (!stage.value) return
  const wantPan = event.button === 1 || event.altKey || spaceDown.value
  if (!wantPan) return
  event.preventDefault()
  try {
    stage.value.setPointerCapture(event.pointerId)
  } catch {
    /* 指针捕获不可用时仍靠 window 上的拖动 */
  }
  pan = { clientX: event.clientX, clientY: event.clientY, x: view.x, y: view.y }
}

/** 滚轮以光标为中心缩放，与地图画布一致。 */
function onWheel(event: WheelEvent) {
  const box = stage.value
  if (!box) return
  const rect = box.getBoundingClientRect()
  const factor = event.deltaY < 0 ? 1.15 : 1 / 1.15
  zoomAt(view.scale * factor, event.clientX - rect.left, event.clientY - rect.top)
}
/** 侧栏收缩、窗口缩放都会改变舞台尺寸；自适应状态下重新对齐。 */
function onStageResize() {
  if (autoFit.value) fitStitchView()
}
/** 工具栏的「适应窗口」：恢复自适应并重新居中。 */
function fitFromButton() {
  autoFit.value = true
  fitStitchView()
}
function onSpaceDown(event: KeyboardEvent) {
  if (event.code === 'Space') spaceDown.value = true
}
function onSpaceUp() {
  spaceDown.value = false
}
function onViewKey(event: KeyboardEvent) {
  const target = event.target as HTMLElement | null
  if (target && /^(INPUT|TEXTAREA|SELECT)$/.test(target.tagName)) return
  if (event.ctrlKey || event.metaKey || event.altKey) return
  // Esc 只有在没有更高层对话框时才返回地图：确认框优先。
  if (event.key === 'Escape') {
    if (modalStackSize() > 0) return
    event.preventDefault()
    emit('close')
    return
  }
  const key = event.key.toLowerCase()
  if (key === 'f') {
    event.preventDefault()
    autoFit.value = true
    fitStitchView()
    return
  }
  if (key === '=' || key === '+') { event.preventDefault(); zoomAt(view.scale * 1.3); return }
  if (key === '-') { event.preventDefault(); zoomAt(view.scale / 1.3) }
}
function pointerMove(event: PointerEvent) {
  if (!pan) return
  autoFit.value = false
  view.x = pan.x + (event.clientX - pan.clientX)
  view.y = pan.y + (event.clientY - pan.clientY)
}
watch([() => workspace.value?.id, () => workspace.value?.revision], () => { void refreshPreview() })
onMounted(() => {
  // 中心图来自已保存地图的纯美术快照，本地同步开始渲染，不等任何请求。
  void centerSource().catch(() => {
    /* 渲染失败时保持棋盘格，合成预览到达后仍会显示 */
  })
  // 先用已有的中心图尺寸适配，避免第一帧用默认缩放闪一下。
  fitStitchView()
  void nextTick(() => fitStitchView())
  if (typeof ResizeObserver !== 'undefined' && stage.value) {
    stageObserver = new ResizeObserver(() => {
      if (autoFit.value) fitStitchView()
    })
    stageObserver.observe(stage.value)
  }
  void open()
  window.addEventListener('keydown', onViewKey)
  window.addEventListener('resize', onStageResize)
  window.addEventListener('keydown', onSpaceDown)
  window.addEventListener('keyup', onSpaceUp)
  window.addEventListener('blur', onSpaceUp)
})
onBeforeUnmount(() => {
  stitch.cancelPromptPreparation()
  stageObserver?.disconnect()
  stageObserver = null
  alive = false
  ++sequence
  window.removeEventListener('keydown', onViewKey)
  window.removeEventListener('resize', onStageResize)
  window.removeEventListener('keydown', onSpaceDown)
  window.removeEventListener('keyup', onSpaceUp)
  window.removeEventListener('blur', onSpaceUp)
})
const sides = [{id:'top',label:'上'},{id:'right',label:'右'},{id:'bottom',label:'下'},{id:'left',label:'左'}] as const
</script>

<template>
  <section class="flex h-full min-h-0 flex-1 flex-col bg-canvas" aria-label="地图拼接工作区">
    <header class="pb-editor-bar flex-wrap gap-3 px-3">
      <button type="button" class="pb-btn h-8 px-2 py-0 text-xs" :disabled="busy" @click="emit('close')"><ChevronLeft :size="14"/>返回地图</button>
      <h2 class="text-sm font-semibold text-ink">地图拼接</h2>
      <span class="text-[11px] text-faint">原地图锁定 · 修改自动保存为拼接草稿</span>
      <button type="button" class="pb-btn ml-auto h-8 px-2.5 py-0 text-xs" :disabled="busy || pending" @click="reset">{{workspace?.applied?'以当前地图重新开始':'存档并重新开始'}}</button>
    </header>
    <p v-if="platform.kind==='mock'" class="border-b border-line px-4 py-1 text-[10px] text-faint">浏览器演示只验证分块操作；真实合成采用由桌面 Go 后端执行。</p>
    <div class="flex min-h-0 flex-1 max-[900px]:flex-col">
      <main class="flex min-h-0 min-w-0 flex-1 flex-col">
        <div class="pb-editor-bar h-auto flex-wrap gap-3 border-b border-line-soft bg-panel/40 py-1.5 text-[11px]">
          <label>周边 <select aria-label="周边分块布局" class="pb-input h-7 py-0" :disabled="busy || pending || layoutLocked" :title="layoutLocked ? '已有图片，布局锁定；可替换分块或存档重建' : '大图会自动细分，保证每块不超过模型能生成的上限'" :value="workspace?.split ?? 4" @change="setLayout(Number(($event.target as HTMLSelectElement).value))"><option v-for="n in splitOptions" :key="n" :value="n">{{ n }} 块</option></select></label>
          <label>横向重叠 <input aria-label="横向重叠百分比" class="pb-input h-7 w-14 py-0" type="number" min="0" max="50" :disabled="busy || pending || layoutLocked" :value="workspace?.overlapX ?? 15" @change="setLayout(workspace?.split, Number(($event.target as HTMLInputElement).value), workspace?.overlapY)"/>%</label>
          <label>纵向重叠 <input aria-label="纵向重叠百分比" class="pb-input h-7 w-14 py-0" type="number" min="0" max="50" :disabled="busy || pending || layoutLocked" :value="workspace?.overlapY ?? 15" @change="setLayout(workspace?.split, workspace?.overlapX, Number(($event.target as HTMLInputElement).value))"/>%</label>
          <ZoomControls
            compact
            class="ml-auto"
            :zoom="view.scale"
            @zoom-out="zoomAt(view.scale / 1.3)"
            @zoom-in="zoomAt(view.scale * 1.3)"
            @fit="fitFromButton()"
          />
          <button type="button" class="pb-btn h-7 px-2 py-0 text-[11px]" :disabled="!preview" @click="preview && download(preview.imageDataURL,'stitched-map.png')"><Download :size="12"/>导出预览 PNG</button>
        </div>
        <div
          ref="stage"
          class="transparency relative min-h-[240px] flex-1 overflow-hidden"
          :style="{ cursor: pan ? 'grabbing' : spaceDown ? 'grab' : 'default' }"
          @pointerdown="pointerDown"
          @pointermove="pointerMove"
          @pointerup="pan = null"
          @pointercancel="pan = null"
          @wheel.prevent="onWheel"
        >
          <div
            class="absolute top-0 left-0 origin-top-left"
            :class="ready ? '' : 'invisible'"
            :style="{
              transform: `translate(${view.x}px, ${view.y}px) scale(${view.scale})`,
              width: `${bounds.width}px`,
              height: `${bounds.height}px`,
            }"
          >
            <img v-if="preview" :src="preview.imageDataURL" alt="已确认分块与所选候选的拼接效果" class="pixelated pointer-events-none absolute max-w-none" :style="rectStyle(preview.bounds)"/>
            <button v-for="item in blocks" :key="item.id" type="button" :aria-label="item.id==='center'?'选择中心图':`选择分块 ${item.id}`" class="absolute overflow-hidden border border-dashed text-left transition-colors hover:bg-accent/10" :class="[selected===item.id?'border-accent ring-1 ring-accent':'border-white/35',!item.hasImage&&!item.hasCandidate?'bg-panel/15':'']" :style="rectStyle(item)" @click="selected=item.id; error=''">
              <img
                v-if="item.id === 'center' && !preview && centerImage"
                :src="centerImage"
                alt=""
                class="pixelated pointer-events-none absolute inset-0 size-full"
              />
              <span class="absolute left-1 top-1 max-w-full truncate rounded bg-black/70 px-1.5 py-0.5 text-[10px] text-white">{{item.id==='center'?'中心图':`${(workspace?.blocks.findIndex((entry)=>entry.id===item.id) ?? 0)+1}`}} · {{item.hasCandidate?'候选待确认':item.jobId?'生成中':item.hasImage?'已确认':'待补图'}}</span>
            </button>
          </div>
        </div>
        <footer class="pb-editor-status h-auto flex-wrap gap-3 border-t border-line bg-panel/70 px-3 py-2 text-[11px]">
          <span v-if="previewing">合成预览中…</span><span v-else-if="preview">新增 {{preview.newCells}} 格 · {{preview.uniqueTiles}} 种精确图块 · {{preview.requiredTilesets}} 个新图集</span>
          <button type="button" class="pb-btn pb-btn-primary ml-auto h-8 px-3 py-0 text-xs" :disabled="busy || pending || stale || hasCandidate || previewing || !preview?.canApply || previewRevision!==workspace?.revision" @click="apply()">采用拼接到地图</button>
        </footer>
      </main>
      <aside class="flex w-[300px] shrink-0 flex-col gap-3 overflow-y-auto border-l border-line bg-panel p-3 max-[900px]:max-h-[40vh] max-[900px]:w-full">
        <div v-if="error || stitch.error" role="alert" class="rounded-md border border-danger/40 p-2 text-[11px] text-danger">{{error || stitch.error}}<button type="button" class="pb-btn mt-2" @click="stitch.retryResults()">重新读取</button></div>
        <p v-else-if="preview && !preview.canApply && preview.warning" class="rounded-md border border-line bg-panel-2/60 p-2 text-[11px] leading-relaxed text-muted">{{emptyHint}}</p>
        <p v-if="workspace?.applied" class="text-[11px] text-muted">这份草稿已采用并保存到地图。继续拼接会以当前地图自动建立新中心，不必手动存档。</p>
        <p v-if="stale" class="text-[11px] text-danger">当前地图有未保存编辑，不能采用旧拼接。请返回保存并基于新快照重新开始。</p>
        <h3 class="text-xs font-semibold">{{block.id==='center'?'中心地图':`分块 ${blockNumber}`}}</h3>
        <p
          class="text-[10px] text-faint"
          title="空格 / Alt / 中键拖动平移，滚轮以光标为中心缩放，F 适应窗口。重叠区是参考上下文，不保证任意模型一次无缝。"
        >
          {{block.width}}×{{block.height}} px · 位置 {{block.x}}, {{block.y}}
        </p>
        <div class="grid grid-cols-3 gap-1"><button v-for="item in blocks" :key="item.id" type="button" class="truncate rounded border px-1 py-1.5 text-[10px]" :class="selected===item.id?'border-accent text-ink':'border-line text-muted'" @click="selected=item.id; error=''">{{item.id==='center'?'中心图':`${(workspace?.blocks.findIndex((entry)=>entry.id===item.id) ?? 0)+1}`}}</button></div>
        <template v-if="block.id!=='center'">
          <input ref="fileInput" class="hidden" type="file" accept="image/png,image/jpeg" @change="upload"/>
          <button type="button" class="pb-btn justify-center" :disabled="busy || pending || workspace?.applied" @click="fileInput?.click()"><ImagePlus :size="13"/>上传分块图片</button>
          <button type="button" class="pb-btn justify-center" :disabled="busy" @click="getTemplate"><Download :size="13"/>下载透明参考与蒙版</button>
          <label class="text-[11px] text-muted">
            <span class="flex items-center justify-between">
              分块提示词
              <button
                type="button"
                class="text-[10px] text-accent hover:underline"
                title="按当前调色板、瓦片尺寸与风格指南重建提示词"
                @click="prompt = buildStitchPrompt()"
              >
                恢复默认
              </button>
            </span>
            <textarea
              v-model="prompt"
              rows="5"
              class="pb-input mt-1 w-full resize-y text-[11px]"
              title="风格能否一致取决于模型：建议用支持蒙版编辑的图像模型，或本机 ComfyUI 的 inpaint 工作流"
            />
          </label>
          <label class="text-[11px] text-muted">生成来源<select v-model="provider" class="pb-input mt-1 w-full" :disabled="busy"><option value="comfyui">本机 ComfyUI</option><option value="openai">云端 OpenAI</option></select></label>
          <p v-if="provider==='openai'" class="rounded-md border border-line bg-panel-2/60 p-2 text-[10px] leading-relaxed text-muted">
            分块生成走 /images/edits 蒙版编辑：需要在「设置 → 模型配置」把图像/编辑模型设为支持编辑的模型（如 gpt-image 系列）。当前编辑模型：{{app.aiSettings?.openai.editModel || app.aiSettings?.openai.model || '未配置'}}。不支持时请改用本机 ComfyUI，或下载参考模板到外部工具生成后上传。
          </p>
          <button type="button" class="pb-btn justify-center" :disabled="busy || pending || block.hasCandidate || workspace?.applied || stale" @click="generate"><Sparkles :size="13"/>{{block.hasImage?'重新生成此块':'生成此块'}}</button>
          <div v-if="block.jobId" class="rounded border border-line p-2 text-[11px]"><LoaderCircle :size="12" class="inline"/>{{selectedJob?.stage || '等待任务状态'}}<button v-if="selectedJob && ['queued','running'].includes(selectedJob.state)" type="button" class="pb-btn ml-2" @click="app.cancelAIJob(selectedJob.id)">取消</button></div>
          <div v-if="block.hasCandidate" class="grid grid-cols-2 gap-2"><button type="button" class="pb-btn pb-btn-primary justify-center" :disabled="busy" @click="confirmBlock()">确认并写回地图</button><button type="button" class="pb-btn justify-center" :disabled="busy" @click="mutate({action:'discardCandidate',blockId:block.id})">丢弃候选</button></div>
          <section class="space-y-2 border-t border-line pt-3"><h4 class="text-[11px] font-semibold">重叠边缘羽化</h4><label v-for="side in sides" :key="side.id" class="flex items-center gap-2 text-[11px] text-muted">{{side.label}}<input :aria-label="`${side.label}边羽化`" class="min-w-0 flex-1 accent-accent" type="range" min="0" max="50" step="5" :disabled="busy || pending || layoutLocked" :value="block.feather[side.id]" @change="mutate({action:'feather',blockId:block.id,feather:{...block.feather,[side.id]:Number(($event.target as HTMLInputElement).value)}})"/><span>{{block.feather[side.id]}}%</span></label></section>
          <button type="button" class="pb-btn justify-center" :disabled="busy || pending || !block.hasImage || block.hasCandidate" @click="mutate({action:'expand',blockId:block.id})"><Plus :size="13"/>从此块继续向外</button>
          <button type="button" class="pb-btn justify-center text-danger" :disabled="busy || pending || (!block.hasImage && !block.hasCandidate)" @click="removeContent()"><Trash2 :size="13"/>移除此块内容</button>
        </template>
        <p v-else class="text-[11px] leading-relaxed text-muted">中心图来自已保存地图的纯美术快照，不包含透明棋盘格、碰撞、物件文字。点击周边空块，下载邻块透明参考或直接生成，再检查接缝并确认。</p>
      </aside>
    </div>
  </section>
</template>
