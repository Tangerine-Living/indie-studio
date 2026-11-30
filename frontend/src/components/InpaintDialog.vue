<script setup lang="ts">
import { Eraser, Loader2, Pencil, Sparkles, Trash2, Undo2 } from 'lucide-vue-next'
import ZoomControls from './ZoomControls.vue'
import { EDIT_TOOLS } from '../lib/editingTools'
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import type { AIJob, AIJobRequest, Asset, AIProviderId } from '../domain/types'
import { platform } from '../platform'
import { useAppStore } from '../stores/app'
import { AppError } from '../lib/errors'
import { confirmDialog, createConfirmationController } from '../lib/dialogs'
import { createLocalPromptPreparation } from '../lib/localPromptPreparation'
import { lightboxState, openLightbox } from '../lib/lightbox'
import AppModal from './AppModal.vue'

const props = defineProps<{ open: boolean; asset: Asset | null }>()
const emit = defineEmits<{ 'update:open': [boolean] }>()

const store = useAppStore()

const baseImage = ref<HTMLImageElement | null>(null)
const baseURL = ref('')
const loading = ref(false)
const loadError = ref('')

const display = ref<HTMLCanvasElement | null>(null)
let maskCanvas: HTMLCanvasElement | null = null
let tintCanvas: HTMLCanvasElement | null = null
const brushSize = ref(12)
const paintMode = ref<'paint' | 'erase'>('paint')
/** 遮罩的撤销栈与涂抹覆盖率，决定能否提交。 */
const maskUndo: ImageData[] = []
const maskCoverage = ref(0)
const maskHasContent = computed(() => maskCoverage.value > 0.0001)
const cloudModel = computed(
  () =>
    store.aiSettings?.openai.editModel?.trim() ||
    store.aiSettings?.openai.model?.trim() ||
    '',
)
const painting = ref(false)
let renderHandle = 0
/** 遮罩画布的视图变换：空格加拖动平移，滚轮缩放。 */
const zoom = ref(1)
const pan = reactive({ x: 0, y: 0 })
const spaceDown = ref(false)
const panning = ref<{ x: number; y: number } | null>(null)
const viewStyle = computed(() => ({
  transform: `translate(${pan.x}px, ${pan.y}px) scale(${zoom.value})`,
  transformOrigin: '0 0',
}))
const canvasCursor = computed(() => {
  if (panning.value) return 'grabbing'
  if (spaceDown.value) return 'grab'
  return 'crosshair'
})

function resetView() {
  zoom.value = 1
  pan.x = 0
  pan.y = 0
  panning.value = null
}

/** 以指针为基准缩放，让该图像点始终留在光标下。 */
function onWheel(event: WheelEvent) {
  const el = display.value
  const container = el?.parentElement
  if (!el || !container) return
  const next = Math.min(8, Math.max(1, zoom.value * (event.deltaY < 0 ? 1.15 : 1 / 1.15)))
  if (Math.abs(next - zoom.value) < 0.001) return
  const crect = container.getBoundingClientRect()
  const rect = el.getBoundingClientRect()
  const cx = (event.clientX - rect.left) / zoom.value
  const cy = (event.clientY - rect.top) / zoom.value
  zoom.value = next
  pan.x = event.clientX - crect.left - cx * next
  pan.y = event.clientY - crect.top - cy * next
}

function onViewKeyDown(event: KeyboardEvent) {
  if (!props.open || lightboxState.open) return
  const target = event.target as HTMLElement | null
  if (target && /^(INPUT|TEXTAREA|SELECT)$/.test(target.tagName)) return
  if (event.code === 'Space') {
    spaceDown.value = true
    event.preventDefault()
    return
  }
  const mod = event.ctrlKey || event.metaKey
  const key = event.key.toLowerCase()
  if (mod && key === 'z') {
    event.preventDefault()
    undoMask()
    return
  }
  if (mod || event.altKey) return
  switch (key) {
    case 'b':
      paintMode.value = 'paint'
      break
    case 'e':
      paintMode.value = 'erase'
      break
    case '[':
      brushSize.value = Math.max(2, brushSize.value - 2)
      break
    case ']':
      brushSize.value = Math.min(80, brushSize.value + 2)
      break
    case 'f':
      resetView()
      break
  }
}

function onViewKeyUp(event: KeyboardEvent) {
  if (event.code !== 'Space') return
  spaceDown.value = false
  panning.value = null
}

function onViewBlur() {
  spaceDown.value = false
  panning.value = null
}

const prompt = ref('')
const provider = ref<AIProviderId>('comfyui')
const submitting = ref(false)
const jobId = ref<string | null>(null)
const resultURL = ref('')
const compositeURL = ref('')
const error = ref('')
const notice = ref('')
const promptPreparation = createLocalPromptPreparation()
const generationConfirmation = createConfirmationController(confirmDialog)
const maskRevision = ref(0)
let mounted = true
let preparationRevision = 0
let loadRevision = 0
function cancelPreparation() {
  ++preparationRevision
  promptPreparation.cancel()
  generationConfirmation.cancel()
}
function preparationSignature() {
  return JSON.stringify({
    open: props.open,
    asset: props.asset,
    image: baseURL.value,
    prompt: prompt.value,
    provider: provider.value,
    projectId: store.session?.project.id,
    projectPath: store.session?.path,
    style: store.session?.project.settings.styleGuide,
    profile: store.session?.project.settings.generation,
    settings: store.aiSettings,
    maskRevision: maskRevision.value,
  })
}
watch(preparationSignature, cancelPreparation, { flush: 'sync' })

const displayWidth = computed(() => {
  const image = baseImage.value
  if (!image) return 480
  const naturalWidth = Math.max(1, image.naturalWidth)
  const naturalHeight = Math.max(1, image.naturalHeight)
  // 小素材放大到 480px 再涂；高瘦素材限制高度，避免超出对话框。
  let width = Math.min(720, Math.max(520, naturalWidth))
  const maxHeight = 520
  if ((width * naturalHeight) / naturalWidth > maxHeight) {
    width = Math.max(160, Math.floor((maxHeight * naturalWidth) / naturalHeight))
  }
  return width
})
const displayHeight = computed(() => {
  const image = baseImage.value
  if (!image) return 360
  const scale = displayWidth.value / Math.max(1, image.naturalWidth)
  return Math.max(120, Math.round(image.naturalHeight * scale))
})

const job = computed<AIJob | null>(() =>
  jobId.value ? store.aiJobs.find((item) => item.id === jobId.value) ?? null : null,
)
const busyJob = computed(() => job.value?.state === 'queued' || job.value?.state === 'running')

function reset() {
  ++loadRevision
  cancelPreparation()
  ++maskRevision.value
  loading.value = false
  baseImage.value = null
  baseURL.value = ''
  loadError.value = ''
  resultURL.value = ''
  compositeURL.value = ''
  jobId.value = null
  error.value = ''
  notice.value = ''
  paintMode.value = 'paint'
  brushSize.value = 12
  maskCoverage.value = 0
  maskUndo.length = 0
  resetView()
  maskCanvas = null
  tintCanvas = null
  if (renderHandle) {
    cancelAnimationFrame(renderHandle)
    renderHandle = 0
  }
}

async function loadAsset() {
  const asset = props.asset
  if (!asset) return
  reset()
  const token = loadRevision
  const current = asset.currentVersion
  const isCurrent = () => mounted && props.open && token === loadRevision && props.asset?.id === asset.id && props.asset?.currentVersion === current
  if (!current) {
    loadError.value = '这个素材还没有版本，先在像素编辑器里画几笔并保存。'
    return
  }
  loading.value = true
  prompt.value = `${asset.name} 局部重绘`
  provider.value = store.aiSettings?.defaultProvider ?? 'comfyui'
  try {
    const url = await platform.assetURL(asset.id, `versions/${current}/output.png`)
    if (!isCurrent()) return
    baseURL.value = url
    const image = await loadImage(url)
    if (!isCurrent()) return
    if (!image) {
      loadError.value = '无法读取当前版本的图片'
    } else {
      baseImage.value = image
      await nextTick()
      if (isCurrent()) setupCanvases()
    }
  } catch (raw) {
    if (isCurrent()) loadError.value = raw instanceof AppError ? raw.message : '无法读取当前版本的图片'
  } finally {
    if (token === loadRevision) loading.value = false
  }
}

function loadImage(url: string): Promise<HTMLImageElement | null> {
  return new Promise((resolve) => {
    try {
      const image = new Image()
      image.onload = () => resolve(image)
      image.onerror = () => resolve(null)
      image.src = url
    } catch {
      resolve(null)
    }
  })
}

function setupCanvases() {
  const el = display.value
  const image = baseImage.value
  if (!el || !image) return
  ++maskRevision.value
  el.width = displayWidth.value
  el.height = displayHeight.value
  maskCanvas = document.createElement('canvas')
  maskCanvas.width = el.width
  maskCanvas.height = el.height
  // 遮罩像素在绘制前是透明的；alpha 表示绘制的强度。
  tintCanvas = document.createElement('canvas')
  tintCanvas.width = el.width
  tintCanvas.height = el.height
  maskUndo.length = 0
  updateMaskCoverage()
  schedulePaint()
}

function schedulePaint() {
  if (renderHandle) return
  renderHandle = requestAnimationFrame(() => {
    renderHandle = 0
    paint()
  })
}

function paint() {
  const el = display.value
  const image = baseImage.value
  if (!el || !image) return
  const ctx = el.getContext('2d')
  const mask = maskCanvas
  const tint = tintCanvas
  if (!ctx || !mask || !tint) return
  ctx.imageSmoothingEnabled = false
  ctx.clearRect(0, 0, el.width, el.height)
  ctx.drawImage(image, 0, 0, el.width, el.height)
  const tctx = tint.getContext('2d')
  if (tctx) {
    tctx.clearRect(0, 0, tint.width, tint.height)
    tctx.drawImage(mask, 0, 0)
    // 只在遮罩有 alpha（已绘制区域）的位置保留红色。
    tctx.globalCompositeOperation = 'source-in'
    tctx.fillStyle = 'rgba(255, 93, 93, 0.9)'
    tctx.fillRect(0, 0, tint.width, tint.height)
    tctx.globalCompositeOperation = 'source-over'
    ctx.save()
    ctx.globalAlpha = 0.5
    ctx.drawImage(tint, 0, 0)
    ctx.restore()
  }
}

function displayPoint(event: PointerEvent): { x: number; y: number } | null {
  const el = display.value
  if (!el) return null
  const rect = el.getBoundingClientRect()
  if (rect.width <= 0 || rect.height <= 0) return null
  const x = ((event.clientX - rect.left) / rect.width) * el.width
  const y = ((event.clientY - rect.top) / rect.height) * el.height
  return { x, y }
}

function paintAt(point: { x: number; y: number }, last?: { x: number; y: number }) {
  const mask = maskCanvas
  if (!mask) return
  const ctx = mask.getContext('2d')
  if (!ctx) return
  ++maskRevision.value
  const erasing = paintMode.value === 'erase'
  ctx.globalCompositeOperation = erasing ? 'destination-out' : 'source-over'
  ctx.strokeStyle = '#fff'
  ctx.fillStyle = '#fff'
  ctx.lineWidth = brushSize.value
  ctx.lineCap = 'round'
  ctx.lineJoin = 'round'
  if (last) {
    ctx.beginPath()
    ctx.moveTo(last.x, last.y)
    ctx.lineTo(point.x, point.y)
    ctx.stroke()
  } else {
    ctx.beginPath()
    ctx.arc(point.x, point.y, brushSize.value / 2, 0, Math.PI * 2)
    ctx.fill()
  }
  ctx.globalCompositeOperation = 'source-over'
}

let lastPoint: { x: number; y: number } | null = null

/** 每次落笔前保存一份遮罩，Ctrl+Z 可以逐步退回。 */
function pushMaskUndo(): void {
  const mask = maskCanvas
  const ctx = mask?.getContext('2d')
  if (!mask || !ctx) return
  maskUndo.push(ctx.getImageData(0, 0, mask.width, mask.height))
  if (maskUndo.length > 20) maskUndo.shift()
}

function updateMaskCoverage(): void {
  const mask = maskCanvas
  const ctx = mask?.getContext('2d')
  if (!mask || !ctx) {
    maskCoverage.value = 0
    return
  }
  const data = ctx.getImageData(0, 0, mask.width, mask.height).data
  let painted = 0
  // 每 4 个像素抽样一次；覆盖率用于提示与按钮门控，不需要逐像素精确。
  for (let i = 3; i < data.length; i += 16) {
    if (data[i] > 0) painted += 1
  }
  maskCoverage.value = painted / Math.max(1, Math.floor((mask.width * mask.height) / 4))
}

function undoMask(): void {
  const mask = maskCanvas
  const ctx = mask?.getContext('2d')
  const previous = maskUndo.pop()
  if (!mask || !ctx || !previous) return
  ++maskRevision.value
  ctx.putImageData(previous, 0, 0)
  updateMaskCoverage()
  resultURL.value = ''
  compositeURL.value = ''
  schedulePaint()
}

function onPointerDown(event: PointerEvent) {
  if (!maskCanvas) return
  if (spaceDown.value || event.button === 1) {
    panning.value = { x: event.clientX, y: event.clientY }
    ;(event.currentTarget as HTMLCanvasElement).setPointerCapture(event.pointerId)
    event.preventDefault()
    return
  }
  if (event.button !== 0) return
  const point = displayPoint(event)
  if (!point) return
  ;(event.currentTarget as HTMLCanvasElement).setPointerCapture(event.pointerId)
  painting.value = true
  pushMaskUndo()
  lastPoint = point
  paintAt(point)
  schedulePaint()
}

function onPointerMove(event: PointerEvent) {
  if (panning.value) {
    pan.x += event.clientX - panning.value.x
    pan.y += event.clientY - panning.value.y
    panning.value = { x: event.clientX, y: event.clientY }
    return
  }
  if (!painting.value) return
  const point = displayPoint(event)
  if (!point) return
  paintAt(point, lastPoint ?? point)
  lastPoint = point
  schedulePaint()
}

function onPointerUp() {
  if (painting.value) {
    painting.value = false
    updateMaskCoverage()
    resultURL.value = ''
    compositeURL.value = ''
  }
  lastPoint = null
  panning.value = null
}

function clearMask() {
  const mask = maskCanvas
  if (!mask) return
  const ctx = mask.getContext('2d')
  if (!ctx) return
  pushMaskUndo()
  ++maskRevision.value
  ctx.clearRect(0, 0, mask.width, mask.height)
  updateMaskCoverage()
  resultURL.value = ''
  compositeURL.value = ''
  schedulePaint()
}

/** 把遮罩绘制到图像尺寸的 alpha 画布上，用于合成。 */
function alphaMaskCanvas(width: number, height: number): HTMLCanvasElement | null {
  const mask = maskCanvas
  if (!mask) return null
  const scaled = document.createElement('canvas')
  scaled.width = width
  scaled.height = height
  const sctx = scaled.getContext('2d')
  if (!sctx) return null
  sctx.imageSmoothingEnabled = false
  sctx.drawImage(mask, 0, 0, width, height)
  const data = sctx.getImageData(0, 0, width, height)
  for (let i = 0; i < data.data.length; i += 4) {
    const value = data.data[i] ?? 0
    data.data[i] = 255
    data.data[i + 1] = 255
    data.data[i + 2] = 255
    data.data[i + 3] = value
  }
  sctx.putImageData(data, 0, 0)
  return scaled
}

function baseCanvas(): HTMLCanvasElement | null {
  const image = baseImage.value
  if (!image) return null
  const canvas = document.createElement('canvas')
  canvas.width = image.naturalWidth
  canvas.height = image.naturalHeight
  const ctx = canvas.getContext('2d')
  if (!ctx) return null
  ctx.imageSmoothingEnabled = false
  ctx.drawImage(image, 0, 0)
  return canvas
}

function maskDataURL(): string | null {
  const image = baseImage.value
  const mask = maskCanvas
  if (!image || !mask) return null
  const scaled = document.createElement('canvas')
  scaled.width = image.naturalWidth
  scaled.height = image.naturalHeight
  const ctx = scaled.getContext('2d')
  if (!ctx) return null
  ctx.imageSmoothingEnabled = false
  ctx.fillStyle = '#000'
  ctx.fillRect(0, 0, scaled.width, scaled.height)
  ctx.drawImage(mask, 0, 0, scaled.width, scaled.height)
  try {
    return scaled.toDataURL('image/png')
  } catch {
    return null
  }
}

async function submit() {
  if (submitting.value || busyJob.value || loading.value || painting.value) return
  const asset = props.asset
  const image = baseImage.value
  if (!asset || !image) return
  error.value = ''
  notice.value = ''
  const base = baseCanvas()
  const mask = maskDataURL()
  if (!base || !mask) {
    error.value = '无法读取画布或蒙版'
    return
  }
  if (!maskHasContent.value) {
    error.value = '先在图上涂出要重新生成的区域'
    return
  }
  if (!prompt.value.trim()) {
    error.value = '请先填写重绘提示词'
    return
  }
  let baseData = ''
  try {
    baseData = base.toDataURL('image/png')
  } catch {
    error.value = '无法导出原图'
    return
  }
  const signature = preparationSignature()
  const revision = preparationRevision
  const isCurrent = () => mounted && props.open && revision === preparationRevision && signature === preparationSignature() && baseImage.value === image
  const request: AIJobRequest = {
    provider: provider.value,
    prompt: prompt.value.trim(),
    negativePrompt: '',
    width: image.naturalWidth,
    height: image.naturalHeight,
    count: 1,
    seed: Math.floor(Math.random() * 1_000_000_000),
    assetType: asset.type,
    name: asset.name,
    mode: 'inpaint',
    targetAssetId: asset.id,
    baseImage: baseData,
    mask,
  }
  submitting.value = true
  try {
    if (store.session) {
      await store.saveNow()
      if (!isCurrent()) return
      if (store.error || store.saveState !== 'saved') throw store.error || new Error('项目尚未保存，请重试')
    }
    let preview = { prompt: request.prompt, negative: request.negativePrompt }
    const local = request.provider === 'comfyui'
    if (local) {
      const prepared = await promptPreparation.prepare({ prompt: request.prompt, negativePrompt: request.negativePrompt, mode: 'inpaint' }, isCurrent)
      if (!prepared || !isCurrent()) return
      request.preparedPromptId = prepared.preparedId
      preview = { prompt: prepared.prompt, negative: prepared.negative }
    }
    if (!isCurrent()) return
    const ok = await generationConfirmation.confirm({
      title: local ? '发送到本地 ComfyUI' : '发送局部重绘到云 API',
      message: local
        ? '只把原图、蒙版和下列内容交给本机 ComfyUI，不上传网络。'
        : '本次请求可能产生费用，将上传当前原图、所绘蒙版和下列内容；不发送其他素材、项目文件或本地路径。',
      detail: `模型：${local ? 'SDXL（本地）' : cloudModel.value || '自动匹配'}\n提示词：${preview.prompt}\n负面提示词：${preview.negative || '（空）'}\n尺寸：${request.width}×${request.height}，数量 1，种子 ${request.seed}`,
      confirmText: local ? '开始生成' : '发送请求',
    })
    if (!ok || !isCurrent()) return
    const job = await store.submitAIJob(request)
    if (!isCurrent()) {
      if (job) await store.cancelAIJob(job.id)
      return
    }
    if (!job) throw store.error || new Error('局部重绘请求未提交')
    jobId.value = job.id
    resultURL.value = ''
    compositeURL.value = ''
  } catch (raw) {
    if (isCurrent()) error.value = raw instanceof Error ? raw.message : '局部重绘提交失败，请重试'
  } finally {
    promptPreparation.release()
    submitting.value = false
  }
}

watch(display, (el) => {
  if (el && baseImage.value) setupCanvases()
})

watch(job, async (current) => {
  if (!current) return
  if (current.state === 'failed') {
    error.value = current.error || '局部重绘失败'
    return
  }
  if (current.state !== 'done') return
  const image = current.images[0]
  if (!image) {
    error.value = '生成服务没有返回图片'
    return
  }
  resultURL.value = image.url
  await composeResult(image.url)
})

async function composeResult(resultUrl: string) {
  const base = baseCanvas()
  const image = baseImage.value
  if (!base || !image) return
  const alpha = alphaMaskCanvas(base.width, base.height)
  if (!alpha) return
  const revision = preparationRevision
  const result = await loadImage(resultUrl)
  if (!mounted || !props.open || revision !== preparationRevision || baseImage.value !== image) return
  if (!result) {
    error.value = '无法读取重绘结果'
    return
  }
  const layer = document.createElement('canvas')
  layer.width = base.width
  layer.height = base.height
  const lctx = layer.getContext('2d')
  if (!lctx) return
  lctx.imageSmoothingEnabled = false
  lctx.drawImage(result, 0, 0, layer.width, layer.height)
  lctx.globalCompositeOperation = 'destination-in'
  lctx.drawImage(alpha, 0, 0)
  lctx.globalCompositeOperation = 'source-over'

  const out = document.createElement('canvas')
  out.width = base.width
  out.height = base.height
  const octx = out.getContext('2d')
  if (!octx) return
  octx.drawImage(base, 0, 0)
  octx.drawImage(layer, 0, 0)
  try {
    compositeURL.value = out.toDataURL('image/png')
  } catch {
    error.value = '无法合成重绘结果'
  }
}

async function saveVersion() {
  const asset = props.asset
  if (!asset || !compositeURL.value) return
  submitting.value = true
  try {
    const saved = await store.saveAssetVersion(asset.id, compositeURL.value)
    if (saved) {
      notice.value = `已保存 v${saved.currentVersion} 局部重绘版本`
      close()
    }
  } finally {
    submitting.value = false
  }
}

async function cancelJob() {
  if (jobId.value && busyJob.value) {
    await store.cancelAIJob(jobId.value)
  }
  jobId.value = null
  resultURL.value = ''
  compositeURL.value = ''
}

function close() {
  ++loadRevision
  cancelPreparation()
  if (busyJob.value && jobId.value) void store.cancelAIJob(jobId.value)
  emit('update:open', false)
}

watch(
  () => [props.open, props.asset?.id, props.asset?.currentVersion] as const,
  ([open]) => {
    if (open) void loadAsset()
    else reset()
  },
  { immediate: true },
)

onMounted(() => {
  window.addEventListener('keydown', onViewKeyDown)
  window.addEventListener('keyup', onViewKeyUp)
  window.addEventListener('blur', onViewBlur)
})

onBeforeUnmount(() => {
  mounted = false
  ++loadRevision
  cancelPreparation()
  window.removeEventListener('keydown', onViewKeyDown)
  window.removeEventListener('keyup', onViewKeyUp)
  window.removeEventListener('blur', onViewBlur)
  if (renderHandle) cancelAnimationFrame(renderHandle)
  if (busyJob.value && jobId.value) void store.cancelAIJob(jobId.value)
})
</script>

<template>
  <AppModal
    :open="props.open"
    wide
    title="局部重绘"
    :description="props.asset ? `${props.asset.name} · 只替换涂成红色的区域` : '标注区域后重新生成，未标注的像素保持不变'"
    @update:open="(next: boolean) => (next ? emit('update:open', true) : close())"
  >
    <div v-if="loading" class="flex items-center gap-2 py-10 text-xs text-muted">
      <Loader2 :size="15" class="animate-spin" /> 正在读取素材…
    </div>
    <div v-else-if="loadError" class="rounded-lg border border-amber/30 bg-amber/10 px-3 py-2 text-xs text-amber">
      {{ loadError }}
    </div>
    <div v-else-if="baseImage" class="grid gap-4 lg:grid-cols-[minmax(0,1fr)_280px]">
      <div class="min-w-0">
        <div class="pb-label mb-1">① 涂抹要替换的区域</div>
        <div class="flex flex-wrap items-center gap-2">
          <div class="pb-segmented" role="group" aria-label="涂抹模式">
            <button
              type="button"
              class="pb-segmented-item flex items-center gap-1"
              :class="paintMode === 'paint' ? 'pb-segmented-item-active' : ''"
              :aria-pressed="paintMode === 'paint'"
              :title="`涂抹（${EDIT_TOOLS.draw.key}）`"
              @click="paintMode = 'paint'"
            >
              <Pencil :size="12" /> 涂抹
            </button>
            <button
              type="button"
              class="pb-segmented-item flex items-center gap-1"
              :class="paintMode === 'erase' ? 'pb-segmented-item-active' : ''"
              :aria-pressed="paintMode === 'erase'"
              :title="`擦除（${EDIT_TOOLS.erase.key}）`"
              @click="paintMode = 'erase'"
            >
              <Eraser :size="12" /> 擦除
            </button>
          </div>
          <label class="flex items-center gap-1 text-[10px] text-faint">
            笔刷
            <input v-model.number="brushSize" type="range" min="2" max="80" step="1" class="w-24 accent-[var(--color-accent)]" />
            <span class="w-6 font-mono">{{ brushSize }}</span>
          </label>
          <button
            type="button"
            class="pb-btn h-7 px-2 text-[11px]"
            :disabled="maskUndo.length === 0"
            title="撤销上一笔涂抹 (Ctrl+Z)"
            @click="undoMask()"
          >
            <Undo2 :size="12" /> 撤销
          </button>
          <button type="button" class="pb-btn h-7 px-2 text-[11px]" title="清空整张蒙版" @click="clearMask()">
            <Trash2 :size="12" /> 清空
          </button>
          <span
            class="font-mono text-[10px]"
            :class="maskHasContent ? 'text-ink' : 'text-faint'"
            title="已涂抹区域占整张图的比例"
          >
            已涂 {{ (maskCoverage * 100).toFixed(1) }}%
          </span>
          <ZoomControls
            compact
            class="ml-auto"
            :zoom="zoom"
            :fit-disabled="zoom === 1 && pan.x === 0 && pan.y === 0"
            @zoom-out="zoom = Math.max(1, zoom / 1.15)"
            @zoom-in="zoom = Math.min(8, zoom * 1.15)"
            @fit="resetView()"
          />
        </div>
        <div
          class="relative mx-auto mt-2 max-w-full overflow-hidden rounded-lg border border-line"
          :style="{ width: `${displayWidth}px`, height: `${displayHeight}px` }"
          @wheel.prevent="onWheel"
        >
          <canvas
            ref="display"
            class="absolute top-0 left-0 block touch-none"
            :style="{ width: `${displayWidth}px`, height: `${displayHeight}px`, ...viewStyle, cursor: canvasCursor }"
            @pointerdown="onPointerDown"
            @pointermove="onPointerMove"
            @pointerup="onPointerUp"
            @pointercancel="onPointerUp"
            @pointerleave="onPointerUp"
            @contextmenu.prevent
          />
        </div>
        <p class="mt-1.5 text-[10px] text-faint">
          在图上涂出要重新生成的区域（红色）；未涂抹的地方保持原样。B 涂抹 / E 擦除 / [ ] 笔刷 /
          Ctrl+Z 撤销，空格拖动平移，滚轮缩放。
        </p>
      </div>

      <div class="space-y-3">
        <div class="pb-label">② 描述与通道</div>
        <label class="flex flex-col gap-1">
          <span class="pb-label">重绘提示词</span>
          <textarea
            v-model="prompt"
            class="pb-input min-h-20 py-1.5 text-xs"
            placeholder="例如：把右手改成握着灯笼"
            aria-label="重绘提示词"
          ></textarea>
        </label>
        <label class="flex flex-col gap-1">
          <span class="pb-label">生成通道</span>
          <select v-model="provider" class="pb-input h-8 py-1 text-xs" aria-label="局部重绘通道">
            <option value="comfyui">ComfyUI（本地工作流）</option>
            <option value="openai">OpenAI 兼容（/images/edits）</option>
          </select>
        </label>
        <p v-if="provider === 'openai'" class="text-[10px] text-faint">
          模型：{{ cloudModel || '未配置（设置 → 通用设置 → 模型配置）' }}
        </p>
        <p v-else class="text-[10px] text-faint">本地工作流：需要标题含 IMAGE / MASK 的节点</p>
        <details class="rounded-lg border border-line-soft bg-canvas/40 px-2.5 py-1.5">
          <summary class="cursor-pointer text-[10px] text-faint">通道要求</summary>
          <p class="mt-1 text-[10px] leading-relaxed text-faint">
            ComfyUI 需要一条含 IMAGE / MASK 节点标题的局部重绘工作流；OpenAI 兼容接口要求图像模型支持
            /images/edits。MiniMax Image 等不支持蒙版编辑的模型会返回 400，请换用 gpt-image 系列或改用
            ComfyUI。
          </p>
        </details>

        <div v-if="error" class="rounded-lg border border-danger/25 bg-danger/10 px-2.5 py-2 text-[11px] text-danger">
          {{ error }}
        </div>
        <div v-if="notice" class="rounded-lg border border-green/25 bg-green/10 px-2.5 py-2 text-[11px] text-green">
          {{ notice }}
        </div>

        <div v-if="busyJob" class="rounded-lg border border-line bg-panel-2/60 px-2.5 py-2 text-[11px]">
          <div class="flex items-center gap-1.5 text-muted">
            <Loader2 :size="12" class="animate-spin" />
            {{ job?.stage || '排队中' }} · {{ job?.progress ?? 0 }}%
          </div>
          <button type="button" class="mt-1.5 text-faint hover:text-danger" @click="cancelJob()">取消任务</button>
        </div>

        <div v-if="compositeURL" class="space-y-2">
          <div class="pb-label">③ 结果预览（红色区域已替换）</div>
          <button
            type="button"
            class="group relative block w-full cursor-zoom-in overflow-hidden rounded-lg border border-line focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
            aria-label="放大查看局部重绘结果"
            title="放大查看局部重绘结果"
            @click="openLightbox(compositeURL, `${props.asset?.name ?? '素材'} · 局部重绘结果`)"
          >
            <img :src="compositeURL" alt="局部重绘结果" class="max-h-52 w-full object-contain [image-rendering:pixelated]" />
            <span class="absolute right-1.5 bottom-1.5 rounded bg-black/65 px-1.5 py-0.5 text-[10px] text-white/80 group-hover:text-white">点击放大</span>
          </button>
          <div class="flex gap-2">
            <button type="button" class="pb-btn pb-btn-primary h-8 flex-1 py-1 text-xs" :disabled="submitting" @click="saveVersion()">
              <Loader2 v-if="submitting" :size="13" class="animate-spin" />
              <Sparkles v-else :size="13" />
              采用为新版本
            </button>
            <button
              type="button"
              class="pb-btn h-8 py-1 text-xs"
              :disabled="submitting || busyJob || !maskHasContent"
              :title="maskHasContent ? '用当前提示词再生成一次' : '先在图上涂出区域'"
              @click="submit()"
            >
              重新生成
            </button>
          </div>
        </div>
        <button
          v-else
          type="button"
          class="pb-btn pb-btn-primary h-9 w-full py-1 text-xs"
          :disabled="submitting || busyJob || !maskHasContent"
          :title="maskHasContent ? '把涂抹区域送去重绘' : '先在图上涂出要重绘的区域'"
          @click="submit()"
        >
          <Loader2 v-if="submitting || busyJob" :size="14" class="animate-spin" />
          <Sparkles v-else :size="14" />
          提交局部重绘
        </button>
      </div>
    </div>
  </AppModal>
</template>
