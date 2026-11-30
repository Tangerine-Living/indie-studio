<script setup lang="ts">
import {
  Ban,
  Bot,
  Check,
  ChevronDown,
  Dices,
  Grid3x3,
  Images,
  Loader2,
  Map as MapIcon,
  Palette,
  Search,
  Sparkles,
  Trash2,
  Wand2,
  X,
} from 'lucide-vue-next'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type {
  AIJob,
  AIJobImage,
  AIJobRequest,
  AIJobState,
  AIProviderId,
  Asset,
  AssetQuality,
  AssetType,
  GenerateIntent,
  MapGenerateIntent,
} from '../domain/types'
import {
  AI_PROVIDERS,
  ASSET_TYPES,
} from '../domain/types'
import { platform } from '../platform'
import { useAppStore } from '../stores/app'
import { confirmDialog, dialogState, settleDialog } from '../lib/dialogs'
import { createLocalPromptPreparation } from '../lib/localPromptPreparation'
import { openLightbox } from '../lib/lightbox'
import { readView, writeView } from '../lib/viewState'
import { projectStyleFragment, projectStyleNegative } from '../lib/promptGlossary'
import {
  ASSET_STYLES,
  styleIdForGuide,
  applyAssetStyle,
  clearAssetStyle,
  type AssetStyleTemplate,
} from '../lib/assetStyles'
import { PERSPECTIVES } from '../lib/styleOptions'
import { composeHD2DDraft, DEFAULT_CHARACTER_PROMPT } from '../lib/hd2dComposition'
import AppModal from '../components/AppModal.vue'

import StyleTemplateGrid from '../components/StyleTemplateGrid.vue'
import GenerationJobList from '../components/GenerationJobList.vue'
import PageHeader from '../components/PageHeader.vue'
import ReferenceImagePicker from '../components/ReferenceImagePicker.vue'
import type { ReferenceImage } from '../lib/referenceImage'

const store = useAppStore()

/* ------------------------------------------------------------ AI 草稿 */

const notice = ref<string | null>(null)
const noticeMapId = ref<string | null>(null)
let noticeTimer: ReturnType<typeof setTimeout> | null = null

const ASSET_TYPE_LABELS: Record<AssetType, string> = {
  sprite: '角色/精灵',
  building: '建筑',
  tile: '瓦片',
  prop: '道具',
  ui: 'UI 图标',
  fx: '特效',
  other: '其他',
}

const JOB_STATE_LABEL: Record<AIJobState, string> = {
  queued: '排队中',
  running: '生成中',
  done: '已完成',
  failed: '失败',
  canceled: '已取消',
}

const JOB_STATE_TONE: Record<AIJobState, string> = {
  queued: 'text-faint',
  running: 'text-accent',
  done: 'text-green',
  failed: 'text-danger',
  canceled: 'text-faint',
}

const AI_SIZES = [
  { w: 512, h: 512, label: '512²' },
  { w: 768, h: 512, label: '768×512' },
  { w: 512, h: 768, label: '512×768' },
  { w: 768, h: 768, label: '768²' },
  { w: 1024, h: 1024, label: '1024²' },
] as const

const aiProvider = ref<AIProviderId>('comfyui')
/** 文生图的可选参考图：不给就是纯文字，给了就提示词 + 图片参考。 */
const referenceImage = ref<ReferenceImage | null>(null)
const referenceBusy = ref(false)
/** IP-Adapter 权重；只对 ComfyUI 生效，云端没有对应参数。 */
const referenceWeight = ref(0.7)
const referenceProjectId = store.session?.project.id
watch(() => store.session?.project.id, (id) => {
  if (id !== referenceProjectId) referenceImage.value = null
})
const aiProviderTouched = ref(false)
const aiPrompt = ref('')
// 空值就是不发送负面词；模板负面必须在主动选中时可见填入。
const aiNegative = ref('')
const aiWidth = ref(512)
const aiHeight = ref(512)
const aiCount = ref(1)
// 0 表示“每次运行都随机”；固定值会复现同一张图像。
const aiSeed = ref(0)
const aiAssetType = ref<AssetType>('sprite')
const aiName = ref('')
const aiSubmitting = ref(false)
const aiAdoptTarget = ref<{ job: AIJob; image: AIJobImage } | null>(null)
const aiAdoptName = ref('')
/** 采用时写入素材库的类型；默认沿用生成任务的类型。 */
const aiAdoptType = ref<AssetType>('sprite')

/** 切换页面会卸载本页；草稿表单按会话保存，回来时接着填。 */
interface GenerateViewState {
  reference?: ReferenceImage | null
  referenceProjectId?: string
  referenceWeight?: number
  provider: AIProviderId
  providerTouched: boolean
  prompt: string
  negative: string
  templateNegative?: { before: string; after: string }
  width: number
  height: number
  count: number
  seed: number
  assetType: AssetType
  name: string
}
const GENERATE_VIEW_KEY = 'generate:form'

function saveGenerateForm() {
  writeView<GenerateViewState>(GENERATE_VIEW_KEY, {
    reference: referenceImage.value,
    referenceProjectId,
    referenceWeight: referenceWeight.value,
    provider: aiProvider.value,
    providerTouched: aiProviderTouched.value,
    prompt: aiPrompt.value,
    negative: aiNegative.value,
    templateNegative: templateNegative ?? undefined,
    width: aiWidth.value,
    height: aiHeight.value,
    count: aiCount.value,
    seed: aiSeed.value,
    assetType: aiAssetType.value,
    name: aiName.value,
  })
}

function restoreGenerateForm() {
  const saved = readView<GenerateViewState>(GENERATE_VIEW_KEY)
  if (!saved) return
  if (saved.referenceProjectId === store.session?.project.id) {
    referenceImage.value = saved.reference ?? null
    referenceWeight.value = saved.referenceWeight ?? 0.7
  }
  aiProvider.value = saved.provider
  aiProviderTouched.value = saved.providerTouched
  aiPrompt.value = saved.prompt
  aiNegative.value = saved.negative
  if (saved.referenceProjectId === store.session?.project.id) {
    templateNegative = saved.templateNegative ?? null
    if (!store.session?.project.settings.styleGuide.stylePrompt.trim()) removeTemplateNegative()
  }
  aiWidth.value = saved.width
  aiHeight.value = saved.height
  aiCount.value = saved.count
  aiSeed.value = saved.seed
  aiAssetType.value = saved.assetType
  aiName.value = saved.name
}

watch(
  () => store.aiSettings,
  (settings) => {
    if (settings && !aiProviderTouched.value) aiProvider.value = settings.defaultProvider
  },
  { immediate: true },
)

/** 地图内联扩边/拼接在地图页预览，不进入生成台的任务列表，避免被当作普通素材采用。 */
const INLINE_MAP_PURPOSES: ReadonlySet<string> = new Set(['outpaint', 'stitch'])
const draftJobs = computed(() =>
  store.aiJobs.filter((job) => !job.mapPurpose || !INLINE_MAP_PURPOSES.has(job.mapPurpose)),
)

const activeJobs = computed(() =>
  draftJobs.value.filter((job) => job.state === 'queued' || job.state === 'running'),
)

/* --------------------------------------------------------- 风格模板 */

const styleOpen = ref(false)
const styleGuide = computed(() => store.session?.project.settings.styleGuide ?? null)
const currentStyleId = computed(() => styleIdForGuide(styleGuide.value))
const currentStyle = computed(
  () => ASSET_STYLES.find((style) => style.id === currentStyleId.value) ?? null,
)
/** 项目风格锚点，提交时追加到提示词末尾。 */
const styleGuideText = computed(() => projectStyleFragment(styleGuide.value))
const promptHasStyle = computed(
  () => Boolean(styleGuideText.value) && aiPrompt.value.includes(styleGuideText.value),
)

// 仅撤回本轮可明确识别的模板预填，不清洗用户改写后的文字。
let templateNegative: { before: string; after: string } | null = null
function removeTemplateNegative() {
  if (templateNegative && aiNegative.value === templateNegative.after) aiNegative.value = templateNegative.before
  templateNegative = null
}

/** 主动选风格才可见填入其负面词，提交不再隐藏补词。 */
function applyStyle(template: AssetStyleTemplate) {
  const guide = styleGuide.value
  if (!guide) return
  removeTemplateNegative()
  const before = aiNegative.value
  const negative = projectStyleNegative({ ...guide, ...template.guide })
  const typed = before.trim()
  const existing = new Set(typed.split(/[,，]/).map((part) => part.trim()))
  const additions = negative.split(/[,，]/).map((part) => part.trim()).filter((part) => part && !existing.has(part))
  if (additions.length) {
    aiNegative.value = [typed, additions.join(', ')].filter(Boolean).join(', ')
    templateNegative = { before, after: aiNegative.value }
  }
  store.patchSettings({ styleGuide: applyAssetStyle(guide, template) })
  styleOpen.value = false
}

/** 取消风格锚点与模板预填；保留用户内容和编辑元数据。 */
function clearStyle() {
  const guide = styleGuide.value
  if (!guide) return
  removeTemplateNegative()
  store.patchSettings({ styleGuide: clearAssetStyle(guide) })
  styleOpen.value = false
}

/** 视角直接决定构图，放在生成台；写进项目风格，所有生成共用。 */
function setPerspective(event: Event) {
  const guide = styleGuide.value
  if (!guide) return
  store.patchSettings({
    styleGuide: { ...guide, perspective: (event.target as HTMLSelectElement).value },
  })
}

/** 提交时把项目风格追加到提示词；草稿里已经写了同一段就不重复。 */
/** 实际发送的提示词：风格词由后端 ApplyStyle 统一追加（英文），避免重复。 */
function promptForJob(): string {
  return composeHD2DDraft({
    prompt: aiPrompt.value.trim(), assetType: aiAssetType.value, guide: styleGuide.value,
    mapIntent: Boolean(mapIntent.value),
    atlas: ['character4', 'character8', 'tileset', 'prop', 'fx'].includes(aiPresetKey.value),
  })
}

/** 确认弹窗里展示的负载：把后端会附加的风格词一并显示，所见即所得。 */
function promptPreview(): string {
  const prompt = promptForJob()
  const style = styleGuideText.value
  return style && !prompt.toLowerCase().includes(style.toLowerCase()) ? `${prompt}, ${style}` : prompt
}

/** 风格附加说明放在提示词框的悬浮提示里，不再常驻占一行。 */
const promptTitle = computed(() => {
  if (!styleGuideText.value) return undefined
  const suffix = promptHasStyle.value ? '（草稿已包含，不重复）' : ''
  return `提交时附加风格：${styleGuideText.value}${suffix}`
})
/** 云通道的发送范围与费用确认，同样只在悬浮时说明。 */
const submitTitle = computed(() =>
  aiProvider.value === 'openai'
    ? `提交到队列 (Ctrl+Enter)。云调用会发送提示词与生成参数${referenceImage.value ? '、所选参考图' : ''}，提交前确认内容和费用。`
    : '提交到队列 (Ctrl+Enter)',
)

/** 实际发送的负面词。 */
function negativeForJob(): string {
  return aiNegative.value.trim()
}

/** 空负面保持空，确认和提交使用同一份输入。 */
function negativePreview(): string {
  return negativeForJob()
}

/* ----------------------------------------------------- AI 素材预设 */

interface AIPreset {
  key: string
  label: string
  group: string
  type: AssetType
  width: number
  height: number
  prompt: string
}

/**
 * 一键起点。它们填充类型、尺寸与提示词；图集
 * 的切片布局在采纳时再选择。
 */
const AI_PRESETS: AIPreset[] = [
  {
    key: 'character',
    group: '角色',
    label: '单帧角色',
    type: 'sprite',
    width: 512,
    height: 512,
    prompt: DEFAULT_CHARACTER_PROMPT,
  },
  {
    key: 'character4',
    group: '角色',
    label: '角色 · 4 向',
    type: 'sprite',
    width: 768,
    height: 512,
    prompt:
      '同一角色的 4 个方向行走帧，4 列 × 1 行等距排列，从左到右依次为正面、左侧、背面、右侧，每格主体居中、脚底对齐、比例一致，纯色背景，无文字无边框无格线',
  },
  {
    key: 'character8',
    group: '角色',
    label: '角色 · 8 向',
    type: 'sprite',
    // SD1.5 的舒适区：4×2 格正好每格 128×128。
    width: 512,
    height: 512,
    prompt:
      '同一角色的 8 个方向行走帧，4 列 × 2 行等距排列，每格主体居中、脚底对齐、比例一致，纯色背景，无文字无边框无格线',
  },
  {
    key: 'tileset',
    group: '场景',
    label: '地形图集',
    type: 'tile',
    width: 1024,
    height: 1024,
    prompt:
      '像素风俯视地形图集，草地、泥路、水面、石地、树篱等成组排列，按网格排布，相邻边缘可无缝拼接、无阴影溢出，格线对齐，无文字',
  },
  {
    key: 'building',
    group: '场景',
    label: '建筑',
    type: 'building',
    width: 768,
    height: 768,
    prompt:
      '像素风俯视游戏建筑，木结构杂货铺，暖色招牌，屋顶与墙体分层清晰，主体居中、底边对齐，统一光源方向，纯色背景，无文字',
  },
  {
    key: 'prop',
    group: '物件与特效',
    label: '道具套装',
    type: 'prop',
    width: 512,
    height: 512,
    prompt: '像素风游戏道具组合（木箱、木桶、路灯、摊位），单件主体居中、底边对齐，统一光源方向，纯色背景，无文字',
  },
  {
    key: 'ui',
    group: '物件与特效',
    label: 'UI 图标',
    type: 'ui',
    width: 512,
    height: 512,
    prompt: '像素风游戏 UI 图标，单个图标居中，线宽与圆角统一，高对比、深色描边，纯色背景，无文字',
  },
  {
    key: 'fx',
    group: '物件与特效',
    label: '特效序列',
    type: 'fx',
    width: 768,
    height: 512,
    prompt: '像素风游戏特效序列 4 帧，横向等距排列，帧间过渡连贯，粒子轮廓清晰，纯色背景，无文字，无时间轴与 UI',
  },
]

const aiPresetKey = ref('')
const templateOpen = ref(false)
const templateQuery = ref('')
const templateSearchRef = ref<HTMLInputElement | null>(null)
const selectedTemplateKey = ref('')
const activePreset = computed(
  () => AI_PRESETS.find((preset) => preset.key === aiPresetKey.value) ?? null,
)

const PRESET_GROUPS = ['角色', '场景', '物件与特效'].map((label) => ({
  label,
  items: AI_PRESETS.filter((preset) => preset.group === label),
}))

const filteredTemplateGroups = computed(() => {
  const needle = templateQuery.value.trim().toLowerCase()
  return PRESET_GROUPS.map((group) => ({
    label: group.label,
    items: group.items.filter(
      (preset) =>
        !needle ||
        [preset.label, preset.group, preset.prompt].some((part) =>
          part.toLowerCase().includes(needle),
        ),
    ),
  })).filter((group) => group.items.length > 0)
})

const visibleTemplates = computed(() =>
  filteredTemplateGroups.value.flatMap((group) => group.items),
)
const previewTemplate = computed(
  () =>
    visibleTemplates.value.find((preset) => preset.key === selectedTemplateKey.value) ??
    visibleTemplates.value[0] ??
    null,
)

watch([templateQuery, visibleTemplates], () => {
  if (!visibleTemplates.value.some((preset) => preset.key === selectedTemplateKey.value)) {
    selectedTemplateKey.value = visibleTemplates.value[0]?.key ?? ''
  }
})

function openTemplatePicker() {
  templateQuery.value = ''
  selectedTemplateKey.value = aiPresetKey.value || AI_PRESETS[0]?.key || ''
  templateOpen.value = true
  void nextTick(() => templateSearchRef.value?.focus())
}

function moveTemplateSelection(step: number) {
  const items = visibleTemplates.value
  if (!items.length) return
  const index = Math.max(
    0,
    items.findIndex((preset) => preset.key === selectedTemplateKey.value),
  )
  const next = items[(index + step + items.length) % items.length]!
  selectedTemplateKey.value = next.key
}

function useTemplate(preset: AIPreset) {
  applyAIPreset(preset)
  templateOpen.value = false
}

function useSelectedTemplate() {
  if (previewTemplate.value) useTemplate(previewTemplate.value)
}

/** 移除模板，并重置它填入的类型、尺寸与提示词。 */
function clearTemplate() {
  aiPresetKey.value = ''
  aiPrompt.value = ''
  aiAssetType.value = 'sprite'
  aiWidth.value = 512
  aiHeight.value = 512
  templateOpen.value = false
}

function onTemplateModal(open: boolean) {
  templateOpen.value = open
}

function applyAIPreset(preset: AIPreset) {
  aiPresetKey.value = preset.key
  aiAssetType.value = preset.type
  aiWidth.value = preset.width
  aiHeight.value = preset.height
  aiPrompt.value = preset.prompt
}

/* ------------------------------------------------------- 任务交接 */

const questIntent = ref<GenerateIntent | null>(null)

/** 应用任务简报：AI 模式、素材类型、名称、尺寸与提示词。 */
function adoptQuestIntent(intent: GenerateIntent) {
  questIntent.value = intent
  aiAssetType.value = intent.assetType || 'other'
  // 任务带有标题；设定条目与表格行带有来源标签。
  const label = intent.questTitle.trim() || intent.sourceLabel?.trim() || ''
  if (label) aiName.value = label
  aiPrompt.value = [intent.prompt, intent.style].filter(Boolean).join('，')
  if (!aiPrompt.value) fillFromStyleGuide()
}

function goQuests() {
  store.setRoute('quests')
}

function dismissQuestIntent() {
  questIntent.value = null
}

/* ---------------------------------------------------------- 地图交接 */

const mapIntent = ref<MapGenerateIntent | null>(null)

/** 应用地图上下文：AI 模式、图块/特效类型、尺寸与场景提示词。 */
function adoptMapIntent(intent: MapGenerateIntent) {
  mapIntent.value = intent
  aiAssetType.value = intent.assetType
  aiName.value = intent.whole ? `${intent.mapName} 整图` : `${intent.mapName} 扩展素材`
  aiPrompt.value = intent.prompt
  if (intent.whole) {
    // 从地图的像素尺寸向下取整一档，让请求保持在
    // 1024px 以内；地图构建器会用最近邻再放大回来。
    const pixelW = intent.width * intent.tileSize
    const pixelH = intent.height * intent.tileSize
    const factor = Math.max(1, Math.ceil(Math.max(pixelW, pixelH) / 1024))
    const snap = (value: number) => Math.max(64, Math.round(value / 8) * 8)
    aiWidth.value = snap(pixelW / factor)
    aiHeight.value = snap(pixelH / factor)
  }
}

function goMaps() {
  store.setRoute('maps')
}

function dismissMapIntent() {
  mapIntent.value = null
}

function setAIProvider() {
  aiProviderTouched.value = true
}

function setAISize(w: number, h: number) {
  aiWidth.value = w
  aiHeight.value = h
}

const ASSET_SUBJECTS: Record<AssetType, string> = {
  sprite: '游戏角色，全身',
  building: '游戏建筑，完整外立面',
  tile: '地形瓦片，边缘可拼接',
  prop: '单个道具，主体居中',
  ui: '游戏 UI 图标',
  fx: '游戏特效序列',
  other: '游戏素材',
}

/**
 * 依据项目风格指南填充提示词。风格词不再写进提示词：提交时由后端
 * ApplyStyle 统一追加（且是英文），避免重复与中英混杂。这里只负责
 * 保证主体内容存在。
 */
function fillFromStyleGuide() {
  const type = aiAssetType.value
  const subject = aiPrompt.value.trim() || aiName.value.trim() || ASSET_SUBJECTS[type]
  aiPrompt.value = subject
  aiPresetKey.value = ''
}

/** 预览固定快照：本地展示已核对的执行英文，云端展示原发送范围。 */
async function confirmSend(
  request: AIJobRequest,
  preview: { prompt: string; negative: string },
  isCurrent: () => boolean,
  source?: ReferenceImage,
): Promise<boolean> {
  const local = request.provider === 'comfyui'
  // 模型名由后端按当前项目档案与引擎路由解析，和真正执行走同一条链路。
  let model = ''
  try {
    model = (await platform.previewAIJobModel(request)).trim()
  } catch {
    model = ''
  }
  if (!isCurrent()) return false
  const detail = [
    `模型：${model || '自动匹配'}（${local ? '本地' : '云端'}）`,
    `提示词：${preview.prompt}`,
    `负面提示词：${preview.negative || '（空）'}`,
    `尺寸：${request.width}×${request.height}，数量 ${request.count}，种子 ${request.seed}`,
    ...(source ? [
      `参考图：${source.name}（${source.width}×${source.height}）`,
      local
        ? `参考方式：IP-Adapter，权重 ${(request.referenceWeight ?? 0.7).toFixed(2)}；仍按提示词生成新图`
        : '参考方式：作为图像编辑输入上传；不发送文件路径。',
    ] : []),
  ].join('\n')
  const previous = dialogState.resolve
  const pending = confirmDialog({
    title: local ? '发送到本地 ComfyUI' : '发送到云 API',
    message: local
      ? '只把下列内容交给本机的 ComfyUI，不上传网络。'
      : source
        ? '本次请求可能产生费用，将上传所选参考图及下列内容。不会发送其他素材、项目文件或本地路径。'
        : '本次请求可能产生费用，只发送下列内容。不会发送项目文件、素材原件或本地路径。',
    detail,
    confirmText: local ? '开始生成' : '发送请求',
  })
  const resolver = dialogState.resolve !== previous ? dialogState.resolve : null
  generationResolver = resolver
  try { return await pending }
  finally { if (generationResolver === resolver) generationResolver = null }
}

const translating = ref(false)
const promptPreparation = createLocalPromptPreparation()
let generationResolver: typeof dialogState.resolve = null
function cancelGenerationConfirmation() {
  if (generationResolver && dialogState.resolve === generationResolver) settleDialog(false)
  generationResolver = null
}
let mounted = true
let preparationRevision = 0

// 不比较 session 对象身份：保存项目会替换对象，但不改变已冻结的发送内容。
function generationSnapshot() {
  return {
    projectId: store.session?.project.id,
    projectPath: store.session?.path,
    style: store.session?.project.settings.styleGuide,
    profile: store.session?.project.settings.generation,
    aiSettings: store.aiSettings,
    provider: aiProvider.value,
    prompt: aiPrompt.value,
    negative: aiNegative.value,
    width: aiWidth.value,
    height: aiHeight.value,
    count: aiCount.value,
    seed: aiSeed.value,
    reference: referenceImage.value,
    referenceWeight: referenceWeight.value,
    assetType: aiAssetType.value,
    presetKey: aiPresetKey.value,
    name: aiName.value,
    mapIntent: mapIntent.value,
  }
}
const generationSignature = () => JSON.stringify(generationSnapshot())
watch(generationSignature, () => {
  ++preparationRevision
  promptPreparation.cancel()
  cancelGenerationConfirmation()
}, { flush: 'sync' })
onBeforeUnmount(() => {
  mounted = false
  ++preparationRevision
  promptPreparation.cancel()
  cancelGenerationConfirmation()
})

/** 手动准备成功后保留缓存，不覆盖中文原稿，下次生成复用。 */
async function translatePrompts() {
  if (translating.value || aiSubmitting.value || referenceBusy.value) return
  if (!aiPrompt.value.trim()) {
    showNotice('先写提示词')
    return
  }
  translating.value = true
  const signature = generationSignature()
  const revision = preparationRevision
  const isCurrent = () => mounted && revision === preparationRevision && signature === generationSignature()
  let retained = false
  try {
    await store.saveNow()
    if (!isCurrent()) return
    if (store.error || store.saveState !== 'saved') throw store.error || new Error('项目尚未保存，请重试')
    const prepared = await promptPreparation.prepare({ prompt: promptForJob(), negativePrompt: negativeForJob() }, isCurrent)
    if (!prepared || !isCurrent()) return
    retained = true
    showNotice('已准备英文提示词，中文原稿保持不变；下次生成将复用。')
  } catch (cause) {
    if (isCurrent()) showNotice(cause instanceof Error ? cause.message : '提示词准备失败，请重试')
  } finally {
    if (!retained) promptPreparation.release()
    translating.value = false
  }
}

async function submitAI() {
  if (aiSubmitting.value || translating.value || referenceBusy.value) return
  if (!aiPrompt.value.trim()) {
    showNotice('请先填写提示词')
    return
  }
  // 请求与预览在任何 await 前冻结；之后逐次检查，避免迟到响应提交新输入。
  const source = referenceImage.value ? { ...referenceImage.value } : undefined
  const signature = generationSignature()
  const revision = preparationRevision
  const isCurrent = () => mounted && revision === preparationRevision && signature === generationSignature()
  let preview = { prompt: promptPreview(), negative: negativePreview() }
  aiSubmitting.value = true
  try {
    const size = (value: number) => Math.floor(Math.min(2048, Math.max(64, asNumber(value, 512))) / 8) * 8
    const width = size(aiWidth.value)
    const height = size(aiHeight.value)
    const count = Math.min(4, Math.max(1, Math.trunc(asNumber(aiCount.value, 1))))
    const seed = Math.trunc(asNumber(aiSeed.value, 0))
    const request: AIJobRequest = {
      provider: aiProvider.value,
      prompt: promptForJob(),
      negativePrompt: negativeForJob(),
      width,
      height,
      count,
      seed,
      assetType: aiAssetType.value,
      name: aiName.value.trim(),
      mapId: mapIntent.value?.mapId,
      mapPurpose: mapIntent.value
        ? mapIntent.value.whole
          ? 'map'
          : aiAssetType.value === 'tile'
            ? 'tile'
            : aiAssetType.value === 'fx'
              ? 'fx'
              : 'prop'
        : undefined,
    }
    if (source) {
      // 图片只作风格/主体参考，不改输出尺寸、不从原图 latent 出发。
      request.referenceImage = source.dataURL
      if (request.provider === 'comfyui') request.referenceWeight = referenceWeight.value
    }
    // 后端准备和生成都读取已保存的项目风格；saveNow 会吞错，必须检查状态。
    await store.saveNow()
    if (!isCurrent()) return
    if (store.error || store.saveState !== 'saved') throw store.error || new Error('项目尚未保存，请重试')
    if (request.provider === 'comfyui') {
      const prepared = await promptPreparation.prepare({ prompt: request.prompt, negativePrompt: request.negativePrompt }, isCurrent)
      if (!prepared || !isCurrent()) return
      request.preparedPromptId = prepared.preparedId
      preview = { prompt: prepared.prompt, negative: prepared.negative }
    }
    if (!(await confirmSend(request, preview, isCurrent, source)) || !isCurrent()) return
    const job = await store.submitAIJob(request)
    if (isCurrent() && job) showNotice('已提交到生成队列；完成后可在下方采用为草稿素材。')
  } catch (cause) {
    if (isCurrent()) showNotice(cause instanceof Error ? cause.message : '提交失败，请重试')
  } finally {
    promptPreparation.release()
    aiSubmitting.value = false
  }
}

/** Ctrl/Cmd+Enter 直接打开确认弹窗；有对话框时不重复触发。 */
function onGenerateShortcut(event: KeyboardEvent): void {
  if (!(event.ctrlKey || event.metaKey) || event.key !== 'Enter') return
  if (document.querySelector('[role="dialog"]')) return
  event.preventDefault()
  if (!aiSubmitting.value) void submitAI()
}

onMounted(() => window.addEventListener('keydown', onGenerateShortcut))
onBeforeUnmount(() => window.removeEventListener('keydown', onGenerateShortcut))

function openAIAdopt(job: AIJob, imageIndex: number) {
  const image = job.images.find((item) => item.index === imageIndex)
  if (!image) return
  aiAdoptTarget.value = { job, image }
  aiAdoptName.value = `${job.name.trim() || 'AI 素材'} ${imageIndex + 1}`
  // 类型在“进素材库”这一刻才真正生效，默认沿用生成时的类型。
  aiAdoptType.value = job.assetType
}

function adoptedAsset(image: AIJobImage): Asset | null {
  if (!image.adoptedAssetId) return null
  return store.assets.find((asset) => asset.id === image.adoptedAssetId) ?? null
}

/**
 * 在采纳时测量的像素评审数据，以素材为键。测量
 * 只做一次，而不是每次渲染都做，因为它要解码 PNG。
 */
const qualityByAsset = ref<Record<string, AssetQuality>>({})

function qualityFor(image: AIJobImage): AssetQuality | null {
  const id = image.adoptedAssetId
  return id ? qualityByAsset.value[id] ?? null : null
}

/** 结果进入素材库后，评审者可以立即采取行动的一行提示。 */
function qualitySummary(quality: AssetQuality): string {
  const parts = [
    `${quality.stats.colors} 色`,
    `半透明 ${quality.stats.semiAlpha}`,
    `死黑 ${quality.stats.deadBlackPct}%`,
  ]
  if (quality.grid.scale > 1) parts.push(`未按 ${quality.grid.scale}px 网格重建`)
  return parts.join(' · ')
}

function isAdopted(image: AIJobImage): boolean {
  return adoptedAsset(image) !== null
}

function openAdopted(image: AIJobImage) {
  const asset = adoptedAsset(image)
  if (!asset) return
  store.requestFocus('asset', asset.id)
  store.setRoute('assets')
}

function onAIAdoptModal(open: boolean) {
  if (!open) aiAdoptTarget.value = null
}

async function confirmAIAdopt() {
  const target = aiAdoptTarget.value
  if (!target) return
  const saved = await store.adoptAIJobImage(
    target.job.id,
    target.image.index,
    aiAdoptName.value,
    aiAdoptType.value,
  )
  if (!saved) return
  aiAdoptTarget.value = null
  noticeMapId.value = null
  const quality = await store.inspectAssetQuality(saved.id)
  if (quality) qualityByAsset.value = { ...qualityByAsset.value, [saved.id]: quality }
  const summary = quality ? `检测：${qualitySummary(quality)}。` : ''
  const linkedMap = saved && target.job.mapId
    ? await store.attachAIAssetToMap(target.job, saved)
    : null
  if (linkedMap) {
    const text =
      target.job.mapPurpose === 'map'
        ? `已用这张设计重建地图「${linkedMap}」的瓦片。${summary}`
        : `「${saved.name}」已保存为草稿素材，并加入地图「${linkedMap}」。${summary}`
    showNotice(text, target.job.mapId ?? null)
  } else {
    showNotice(`已把「${saved.name}」保存为草稿素材。${summary}可在素材库中像素化或继续编辑。`)
  }
}

function openLinkedMap() {
  const id = noticeMapId.value
  if (!id) return
  store.requestFocus('map', id)
  store.setRoute('maps')
}

/** 数字输入被清空时得到 ''；Go 绑定需要真正的数字。 */
function asNumber(value: unknown, fallback: number): number {
  const parsed = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(parsed) ? parsed : fallback
}

function showNotice(text: string, mapId: string | null = null) {
  noticeMapId.value = mapId
  notice.value = text
  if (noticeTimer) clearTimeout(noticeTimer)
  noticeTimer = setTimeout(() => {
    if (notice.value === text) notice.value = null
  }, 6000)
}

function goAssets() {
  store.setRoute('assets')
}

/** 跳转到扩绘任务所精修的素材。 */
function openInpaintTarget(job: AIJob) {
  if (!job.targetAssetId) return
  store.requestFocus('asset', job.targetAssetId)
  store.setRoute('assets')
}

onMounted(() => {
  const mapHandoff = store.consumeMapGenerateIntent()
  const questHandoff = store.consumeGenerateIntent()
  if (mapHandoff) adoptMapIntent(mapHandoff)
  else if (questHandoff) adoptQuestIntent(questHandoff)
  // 没有外部跳转时回到上次填了一半的草稿。
  else restoreGenerateForm()
  if (!store.aiSettings) void store.loadAISettings()
  void store.refreshAIJobs()
})

onBeforeUnmount(saveGenerateForm)
</script>

<template>
  <div class="space-y-4">
    <PageHeader title="生成台">
      <template #meta>
        <span v-if="draftJobs.length" class="pb-page-meta">
          {{ activeJobs.length }} 进行中，共 {{ draftJobs.length }} 个
        </span>
      </template>
      <template #actions>
        <button
          type="button"
          class="pb-btn pb-page-action"
          :title="
            currentStyle
              ? `当前风格：${currentStyle.name}。点击换一个风格模板`
              : '选择风格模板，写入项目风格指南'
          "
          @click="styleOpen = true"
        >
          <Palette :size="13" />
          {{ currentStyle ? `风格 · ${currentStyle.name}` : '风格' }}
        </button>
        <div class="relative">
          <button
            type="button"
            class="pb-btn pb-page-action"
            title="选择素材模板，填入类型、尺寸和提示词"
            @click="openTemplatePicker()"
          >
            <Grid3x3 :size="13" />
            {{ activePreset ? activePreset.label : '模板' }}
          </button>
          <button
            v-if="activePreset"
            type="button"
            class="absolute -top-2 -right-2 z-10 flex size-[18px] items-center justify-center rounded-full border border-line bg-panel-3 text-muted shadow-sm transition-colors hover:border-accent/50 hover:bg-panel-2 hover:text-ink"
            title="清除模板，并复位类型、尺寸和提示词"
            aria-label="清除模板"
            @click="clearTemplate()"
          >
            <X :size="10" />
          </button>
        </div>
      </template>
    </PageHeader>
    <div
      v-if="mapIntent"
      class="pb-fade-in flex flex-wrap items-center gap-2 rounded-lg border border-accent/30 bg-accent-soft px-3 py-2 text-[11px]"
    >
      <MapIcon :size="13" class="shrink-0 text-accent" />
      <span class="text-ink">来自地图「{{ mapIntent.mapName }}」</span>
      <span class="pb-chip font-mono">{{ mapIntent.width }}×{{ mapIntent.height }} 格</span>
      <span class="pb-chip font-mono">{{ mapIntent.tileSize }}px</span>
      <span v-if="mapIntent.whole" class="pb-chip">整张地图</span>
      <span v-else class="pb-chip">{{ ASSET_TYPE_LABELS[mapIntent.assetType] }}</span>
      <span class="flex-1"></span>
      <button type="button" class="text-accent hover:underline" @click="goMaps()">回到地图</button>
      <button type="button" class="text-faint hover:text-ink" @click="dismissMapIntent()">清除</button>
    </div>

    <div
      v-if="questIntent"
      class="pb-fade-in flex flex-wrap items-center gap-2 rounded-lg border border-accent/30 bg-accent-soft px-3 py-2 text-[11px]"
    >
      <Wand2 :size="13" class="shrink-0 text-accent" />
      <span v-if="questIntent.sourceKind === 'entity'" class="text-ink">
        来自设定「{{ questIntent.sourceLabel }}」
      </span>
      <span v-else-if="questIntent.sourceKind === 'table'" class="text-ink">
        来自数值表「{{ questIntent.sourceLabel }}」
      </span>
      <span v-else class="text-ink">来自任务「{{ questIntent.questTitle }}」</span>
      <span class="pb-chip font-mono">
        {{ questIntent.assetType ? ASSET_TYPE_LABELS[questIntent.assetType] : '未指定类型' }}
      </span>
      <span class="pb-chip font-mono">{{ questIntent.tileSize }}px</span>
      <span v-if="questIntent.style" class="min-w-0 max-w-64 truncate text-faint" :title="questIntent.style">
        {{ questIntent.style }}
      </span>
      <span
        v-if="questIntent.aiFallback"
        class="pb-chip font-mono text-amber"
        :title="questIntent.aiFallbackDetail
          ? `AI 起稿失败：${questIntent.aiFallbackDetail}；提示词已改用记录原文`
          : 'AI 起稿不可用，提示词由记录内容直接拼成；在「设置 → AI 生成」配置文本模型后重新生成'"
      >
        本地拼装
      </span>
      <span class="flex-1"></span>
      <button
        v-if="!questIntent.sourceKind"
        type="button"
        class="text-accent hover:underline"
        @click="goQuests()"
      >
        回到任务
      </button>
      <button type="button" class="text-faint hover:text-ink" @click="dismissQuestIntent()">清除</button>
    </div>

    <div
      v-if="notice"
      class="pb-fade-in flex items-center gap-2 rounded-lg border border-line bg-panel-2 px-3 py-2 text-[11px] text-ink"
    >
      <Check :size="13" class="text-green" />
      <span class="flex-1">{{ notice }}</span>
      <button
        v-if="noticeMapId"
        type="button"
        class="inline-flex items-center gap-1 text-accent hover:underline"
        @click="openLinkedMap()"
      >
        <MapIcon :size="12" />
        回到地图
      </button>
      <button
        type="button"
        class="inline-flex items-center gap-1 text-accent hover:underline"
        @click="goAssets()"
      >
        <Images :size="12" />
        查看素材
      </button>
    </div>

    <div class="grid gap-4 lg:grid-cols-[340px_minmax(0,1fr)]">
      <section class="pb-card h-fit space-y-4 p-4 lg:sticky lg:top-3 lg:max-h-[calc(100vh-6rem)] lg:overflow-y-auto">
        <div class="flex items-center justify-between">
          <h3 class="text-sm font-semibold text-ink">生成参数</h3>
          <span class="font-mono text-[10px] text-faint">
            {{ aiProvider === 'comfyui' ? '本地推理' : '云 API' }}
          </span>
        </div>

        <div class="grid gap-2 sm:grid-cols-2">
        <label class="flex flex-col gap-1">
          <span class="pb-label">供应商</span>
          <select v-model="aiProvider" class="pb-input h-8 py-1 text-xs" @change="setAIProvider()">
            <option v-for="provider in AI_PROVIDERS" :key="provider" :value="provider">
              {{ provider === 'comfyui' ? 'ComfyUI' : 'OpenAI 兼容' }}
            </option>
          </select>
        </label>

        <label class="flex flex-col gap-1">
          <span class="flex items-center justify-between">
            <span class="pb-label">视角</span>
            <span class="truncate text-[10px] text-faint" title="写入项目风格，所有生成共用">项目共用</span>
          </span>
          <select
            :value="styleGuide?.perspective"
            class="pb-input h-8 py-1 text-xs"
            title="决定画面的观察角度；风格模板也会一并设置"
            @change="setPerspective($event)"
          >
            <option v-for="[key, label] in PERSPECTIVES" :key="key" :value="key">
              {{ label }}
            </option>
          </select>
        </label>
        </div>

        <ReferenceImagePicker v-model="referenceImage" :disabled="aiSubmitting || translating" @busy="referenceBusy = $event" />
        <label
          v-if="referenceImage && aiProvider === 'comfyui'"
          class="flex items-center gap-2"
          title="参考图对画面的影响强度（IP-Adapter）；仍按提示词生成新图"
        >
          <span class="pb-label shrink-0">参考权重</span>
          <input v-model.number="referenceWeight" aria-label="参考权重" type="range" min="0.05" max="1.5" step="0.05" class="min-w-0 flex-1 accent-accent" :disabled="aiSubmitting || translating" />
          <output class="w-9 text-right font-mono text-[10px] text-muted">{{ referenceWeight.toFixed(2) }}</output>
        </label>

        <label class="flex flex-col gap-1">
          <span class="flex items-center justify-between">
            <span class="pb-label">提示词</span>
            <button
              type="button"
              class="inline-flex items-center gap-1 text-[10px] text-accent hover:underline disabled:opacity-50"
              :disabled="translating || aiSubmitting || referenceBusy"
              title="准备英文提示词并保留中文原稿，下次本地生成复用"
              @click="translatePrompts()"
            >
              <Wand2 :size="11" />
              {{ translating ? '翻译中' : '翻译提示词' }}
            </button>
          </span>
          <textarea
            v-model="aiPrompt"
            rows="5"
            class="pb-input resize-y text-xs leading-relaxed"
            placeholder="例如：杂货铺，3/4 俯视像素风，木结构，暖色招牌，16 色以内，纯色背景"
            :title="promptTitle"
            @input="aiPresetKey = ''"
          />
        </label>
        <label class="flex flex-col gap-1">
          <span class="flex items-center justify-between">
            <span class="pb-label">负面提示词</span>
            <span class="text-[10px] text-faint">可选</span>
          </span>
          <textarea
            v-model="aiNegative"
            rows="2"
            class="pb-input resize-y text-[11px] leading-relaxed"
            placeholder="要避免的内容；留空不追加负面词"
          />
        </label>

        <div class="grid grid-cols-2 gap-3">
          <label class="flex flex-col gap-1">
            <span class="pb-label">宽（px）</span>
            <input v-model.number="aiWidth" type="number" min="64" max="2048" step="64" class="pb-input h-8 py-1 text-xs" />
          </label>
          <label class="flex flex-col gap-1">
            <span class="pb-label">高（px）</span>
            <input v-model.number="aiHeight" type="number" min="64" max="2048" step="64" class="pb-input h-8 py-1 text-xs" />
          </label>
        </div>
        <div class="flex flex-wrap gap-1">
          <button
            v-for="preset in AI_SIZES"
            :key="`${preset.w}x${preset.h}`"
            type="button"
            class="rounded-md border px-2 py-0.5 font-mono text-[10px] transition-colors"
            :class="aiWidth === preset.w && aiHeight === preset.h
              ? 'border-accent/60 bg-accent/15 text-ink'
              : 'border-line-soft text-faint hover:text-ink'"
            @click="setAISize(preset.w, preset.h)"
          >
            {{ preset.label }}
          </button>
        </div>

        <div class="grid grid-cols-2 gap-3">
          <label class="flex flex-col gap-1">
            <span class="pb-label">数量</span>
            <input v-model.number="aiCount" type="number" min="1" max="4" class="pb-input h-8 py-1 text-xs" />
          </label>
          <label class="flex flex-col gap-1">
            <span class="pb-label">种子</span>
            <div class="flex items-center gap-1">
              <input v-model.number="aiSeed" type="number" min="0" class="pb-input h-8 py-1 text-xs" />
              <button
                type="button"
                class="pb-icon-btn size-8 shrink-0"
                title="生成一个固定种子"
                @click="aiSeed = Math.floor(Math.random() * 1_000_000_000)"
              >
                <Dices :size="13" />
              </button>
            </div>
            <span class="cursor-help text-[10px] text-faint" title="0 = 每次随机；固定值可复现（ComfyUI 生效）">种子</span>
          </label>
        </div>

        <label class="flex flex-col gap-1">
          <span class="pb-label">素材名（可选）</span>
          <input v-model="aiName" class="pb-input h-8 py-1 text-xs" placeholder="例如：杂货铺" />
        </label>

        <div class="sticky bottom-0 -mx-4 -mb-4 space-y-1.5 border-t border-line bg-panel/95 px-4 py-2.5 backdrop-blur">
          <button
            type="button"
            class="pb-btn pb-btn-primary h-9 w-full py-1 text-xs"
            :disabled="aiSubmitting || translating || referenceBusy || !aiPrompt.trim()"
            :title="submitTitle"
            @click="submitAI()"
          >
            <Loader2 v-if="aiSubmitting" :size="14" class="animate-spin" />
            <Sparkles v-else :size="14" />
            提交到队列
            <span class="ml-1 font-mono text-[9px] opacity-70">Ctrl+Enter</span>
          </button>
          <p v-if="aiProvider === 'openai' && !store.aiSettings?.openai.hasKey" class="text-[10px] leading-relaxed text-[#e0a05a]">
            云接口尚未保存 API Key，请先到「设置 → AI 生成」配置。
          </p>
        </div>
      </section>

      <section class="min-w-0 space-y-3">
        <GenerationJobList v-if="draftJobs.length" :jobs="draftJobs" title="生成队列">
          <template #expanded="{ job, expanded }">
            <div v-if="expanded" class="mt-2 grid grid-cols-[repeat(auto-fill,minmax(160px,1fr))] gap-2 border-t border-line-soft pt-2">
              <figure
                v-for="image in job.images"
                :key="image.index"
                class="overflow-hidden rounded-lg border border-line-soft"
              >
                <button
                  type="button"
                  class="transparency relative flex h-36 w-full cursor-zoom-in items-center justify-center p-2"
                  title="点击查看原图"
                  @click="openLightbox(image.url, `${job.name.trim() || job.prompt} ${image.index + 1}`)"
                >
                  <span
                    v-if="isAdopted(image)"
                    class="pointer-events-none absolute top-1.5 right-1.5 rounded bg-black/60 px-1.5 py-0.5 text-[9px] text-white/75"
                  >
                    已采用
                  </span>
                  <img
                    :src="image.url"
                    :alt="`AI 结果 ${image.index + 1}`"
                    class="pixelated max-h-full w-auto max-w-full"
                    :style="{ imageRendering: 'pixelated' }"
                  />
                </button>
                <figcaption class="flex items-center justify-between gap-1 border-t border-line-soft px-2 py-1">
                  <span class="min-w-0 truncate font-mono text-[9px] text-faint">
                    {{ image.width }}×{{ image.height }}
                  </span>
                  <div class="flex shrink-0 items-center gap-1">
                    <template v-if="job.mode === 'inpaint' && job.mapPurpose !== 'outpaint'">
                      <button
                        type="button"
                        class="pb-btn shrink-0 px-2 py-0.5 text-[10px] whitespace-nowrap"
                        title="回到素材详情采用为新版本"
                        @click="openInpaintTarget(job)"
                      >
                        <Check :size="11" />
                        查看素材
                      </button>
                    </template>
                    <template v-else>
                      <span
                        v-if="qualityFor(image)"
                        class="pb-chip shrink-0 px-1.5 py-0 font-mono text-[9px]"
                        :class="qualityFor(image)!.issues.length > 0 ? 'text-amber' : 'text-faint'"
                        :title="qualityFor(image)!.issues.join('；') || '色数、半透明与双底色都合格'"
                      >
                        {{ qualityFor(image)!.stats.colors }} 色
                      </span>
                      <button
                        v-if="isAdopted(image)"
                        type="button"
                        class="pb-btn shrink-0 px-2 py-0.5 text-[10px] whitespace-nowrap text-green"
                        title="在素材库中打开"
                        @click="openAdopted(image)"
                      >
                        <Check :size="11" />
                        已采用
                      </button>
                      <button
                        v-else
                        type="button"
                        class="pb-btn shrink-0 px-2 py-0.5 text-[10px] whitespace-nowrap"
                        @click="openAIAdopt(job, image.index)"
                      >
                        <Check :size="11" />
                        采用
                      </button>
                    </template>
                  </div>
                </figcaption>
              </figure>
            </div>
          </template>
        </GenerationJobList>

        <div
          v-if="!draftJobs.length"
          class="pb-card flex h-64 flex-col items-center justify-center gap-3 text-center"
        >
          <Bot :size="24" class="text-faint" />
          <p class="text-sm text-muted">还没有 AI 草稿</p>
          <p class="max-w-sm text-[11px] leading-relaxed text-faint">
            先在「设置 → AI 生成」里配置 ComfyUI 或云接口，然后填写左侧提示词提交到队列。
          </p>
        </div>
      </section>
    </div>

    <AppModal
      :open="styleOpen"
      title="风格模板"
      description="套用会更新项目风格指南里的描边、受光、色数与提示词；之后仍可在项目设置里手改。"
      @update:open="styleOpen = $event"
    >
      <StyleTemplateGrid
        :active-id="currentStyleId"
        @pick="applyStyle"
        @clear="clearStyle"
      />
    </AppModal>

    <AppModal
      :open="templateOpen"
      title="素材模板"
      description="选择后填入素材类型、尺寸和提示词。"
      @update:open="onTemplateModal"
    >
      <div class="space-y-3">
        <div class="relative">
          <Search :size="14" class="absolute top-1/2 left-3 -translate-y-1/2 text-faint" />
          <input
            ref="templateSearchRef"
            v-model="templateQuery"
            class="pb-input h-9 pr-8 pl-8 text-xs"
            placeholder="搜索模板名称、类型或提示词…"
            aria-label="搜索素材模板"
            @keydown.enter.prevent="useSelectedTemplate()"
            @keydown.down.prevent="moveTemplateSelection(1)"
            @keydown.up.prevent="moveTemplateSelection(-1)"
          />
          <button
            v-if="templateQuery"
            type="button"
            class="absolute top-1/2 right-2 -translate-y-1/2 text-faint transition-colors hover:text-ink"
            title="清除搜索"
            @click="templateQuery = ''"
          >
            <X :size="13" />
          </button>
        </div>

        <div
          v-if="visibleTemplates.length"
          class="grid gap-3 lg:grid-cols-[250px_minmax(0,1fr)]"
        >
          <div class="max-h-[52vh] space-y-3 overflow-y-auto pr-1">
            <div v-for="group in filteredTemplateGroups" :key="group.label">
              <p class="pb-label">
                {{ group.label }}
                <span class="ml-1 font-mono text-[9px] text-faint">{{ group.items.length }}</span>
              </p>
              <div class="mt-1 space-y-1">
                <button
                  v-for="preset in group.items"
                  :key="preset.key"
                  type="button"
                  class="flex w-full items-center justify-between gap-2 rounded-lg border px-2.5 py-1.5 text-left text-xs transition-colors"
                  :class="previewTemplate?.key === preset.key
                    ? 'border-accent/60 bg-accent/15 text-ink'
                    : 'border-line bg-panel-2/40 text-muted hover:border-accent/40 hover:text-ink'"
                  @click="selectedTemplateKey = preset.key"
                  @dblclick="useTemplate(preset)"
                >
                  <span class="min-w-0 truncate">{{ preset.label }}</span>
                  <span class="flex shrink-0 items-center gap-1">
                    <span
                      v-if="aiPresetKey === preset.key"
                      class="rounded bg-accent/20 px-1 text-[9px] text-accent"
                    >
                      当前
                    </span>
                    <span class="font-mono text-[9px] text-faint">
                      {{ preset.width }}×{{ preset.height }}
                    </span>
                  </span>
                </button>
              </div>
            </div>
          </div>

          <div v-if="previewTemplate" class="rounded-xl border border-line bg-panel-2/40 p-3">
            <div class="flex items-start justify-between gap-3">
              <div class="min-w-0">
                <h3 class="text-sm font-medium text-ink">{{ previewTemplate.label }}</h3>
                <div class="mt-1.5 flex flex-wrap gap-1.5">
                  <span class="pb-chip text-[10px]">
                    {{ ASSET_TYPE_LABELS[previewTemplate.type] }}
                  </span>
                  <span class="pb-chip font-mono text-[10px]">
                    {{ previewTemplate.width }} × {{ previewTemplate.height }}
                  </span>
                </div>
              </div>
              <span
                v-if="aiPresetKey === previewTemplate.key"
                class="pb-chip shrink-0 text-[10px] text-accent"
              >
                当前使用
              </span>
            </div>
            <div class="mt-3">
              <p class="pb-label">会写入的提示词</p>
              <p
                class="mt-1 max-h-44 overflow-y-auto rounded-lg border border-line-soft bg-canvas/60 p-2.5 text-[11px] leading-relaxed whitespace-pre-wrap text-muted"
              >
                {{ previewTemplate.prompt }}
              </p>
            </div>
            <div class="mt-3 flex items-center justify-between gap-2">
              <span class="text-[10px] text-faint">双击列表项也可直接应用</span>
              <button
                type="button"
                class="pb-btn pb-btn-primary h-8 px-3 text-xs"
                @click="useSelectedTemplate()"
              >
                使用此模板
              </button>
            </div>
          </div>
        </div>

        <p
          v-else
          class="rounded-lg border border-line bg-panel-2/30 px-3 py-8 text-center text-xs text-faint"
        >
          没有匹配的模板
        </p>
      </div>
    </AppModal>

    <AppModal :open="aiAdoptTarget !== null" title="采用到素材" @update:open="onAIAdoptModal">
      <div v-if="aiAdoptTarget" class="space-y-3">
        <div class="grid grid-cols-[minmax(0,1fr)_128px] gap-2">
          <label class="flex min-w-0 flex-col gap-1">
            <span class="pb-label">名称</span>
            <input
              v-model="aiAdoptName"
              class="pb-input h-8 py-1 text-xs"
              placeholder="例如：杂货铺草稿"
              @keydown.enter="confirmAIAdopt()"
            />
          </label>
          <label class="flex min-w-0 flex-col gap-1">
            <span class="pb-label">类型</span>
            <select v-model="aiAdoptType" class="pb-input h-8 py-1 text-xs" aria-label="采用类型">
              <option v-for="type in ASSET_TYPES" :key="type" :value="type">
                {{ ASSET_TYPE_LABELS[type] }}
              </option>
            </select>
          </label>
        </div>
        <div class="flex justify-end gap-2">
          <button type="button" class="pb-btn" @click="aiAdoptTarget = null">取消</button>
          <button
            type="button"
            class="pb-btn pb-btn-primary"
            :disabled="store.busy || !aiAdoptName.trim()"
            @click="confirmAIAdopt()"
          >
            <Loader2 v-if="store.busy" :size="14" class="animate-spin" />
            <Check v-else :size="14" />
            采用
          </button>
        </div>
      </div>
    </AppModal>

  </div>
</template>
