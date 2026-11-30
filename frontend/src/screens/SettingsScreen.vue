<script setup lang="ts">
import {
  Check,
  FileText,
  Info,
  RefreshCw,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { DEFAULT_NEGATIVE_PROMPT, ENGINES, TILE_SIZES } from '../domain/types'
import type {
  EditorSettings,
  Engine,
  GenerationProfile,
  PackCheckResult,
  UpdateSettings,
} from '../domain/types'
import { platform } from '../platform'
import { useAppStore } from '../stores/app'
import { shortPath } from '../lib/utils'
import { applyAssetStyle, clearAssetStyle, styleIdForGuide, type AssetStyleTemplate } from '../lib/assetStyles'
import { LIGHTS, OUTLINES } from '../lib/styleOptions'
import FieldBox from '../components/FieldBox.vue'
import StyleTemplateGrid from '../components/StyleTemplateGrid.vue'
import SectionHeader from '../components/SectionHeader.vue'
import PageHeader from '../components/PageHeader.vue'
import AISettingsPanel from '../components/AISettingsPanel.vue'
import PaletteManager from '../components/PaletteManager.vue'
import ExportScreen from './ExportScreen.vue'

const store = useAppStore()


const project = computed(() => store.session?.project ?? null)
const settings = computed(() => project.value?.settings ?? null)
const style = computed(() => settings.value?.styleGuide ?? null)

const notice = ref<string | null>(null)
let noticeTimer: ReturnType<typeof setTimeout> | null = null

/** 防抖后的项目保存落地后，显示一条简短确认。 */
const savedHint = ref(false)
let savedHintTimer: ReturnType<typeof setTimeout> | null = null
watch(
  () => store.saveState,
  (next, previous) => {
    if (next !== 'saved' || previous !== 'saving') return
    savedHint.value = true
    if (savedHintTimer) clearTimeout(savedHintTimer)
    savedHintTimer = setTimeout(() => {
      savedHint.value = false
    }, 2000)
  },
)

const TABS = [
  { id: 'project', label: '项目设置' },
  { id: 'general', label: '通用设置' },
] as const
type SettingsTab = (typeof TABS)[number]['id']

/** 每个顶级页签下显示的分类。 */
const SECTIONS = {
  project: [
    { id: 'basic', label: '基本信息' },
    { id: 'style', label: '风格指南' },
    { id: 'generation', label: '生成档案' },
    { id: 'palettes', label: '调色板' },
    { id: 'export', label: '导出' },
  ],
  general: [
    { id: 'models', label: '模型配置' },
    { id: 'generation', label: '生成与队列' },
    { id: 'editor', label: '编辑器' },
    { id: 'updates', label: '应用与更新' },
  ],
} as const

const activeTab = ref<SettingsTab>('project')
const activeSection = ref<string>(SECTIONS.project[0].id)

function switchTab(tab: SettingsTab) {
  activeTab.value = tab
  activeSection.value = SECTIONS[tab][0].id
}

function showNotice(text: string) {
  notice.value = text
  if (noticeTimer) clearTimeout(noticeTimer)
  noticeTimer = setTimeout(() => {
    if (notice.value === text) notice.value = null
  }, 4000)
}

onBeforeUnmount(() => {
  if (noticeTimer) clearTimeout(noticeTimer)
  if (savedHintTimer) clearTimeout(savedHintTimer)
})

function value(event: Event): string {
  return (event.target as HTMLInputElement | HTMLSelectElement).value
}

function setProjectName(event: Event) {
  const name = value(event)
  store.patchProject((current) => ({ ...current, name }))
}

function setEngine(event: Event) {
  const engine = value(event) as Engine
  store.patchProject((current) => ({ ...current, engine }))
}

function setVersionLimit(event: Event) {
  const limit = Math.max(0, Math.min(200, Math.trunc(Number(value(event)) || 0)))
  store.patchSettings({ versionLimit: limit })
}

function setTileSize(event: Event) {
  store.patchSettings({ tileSize: Number(value(event)) })
}

function setStyle(key: 'outline' | 'light', event: Event) {
  const current = style.value
  if (!current) return
  store.patchSettings({ styleGuide: { ...current, [key]: value(event) } })
}

function setStylePrompt(event: Event) {
  const current = style.value
  if (!current) return
  const { styleId: _identity, ...custom } = current
  store.patchSettings({
    styleGuide: {
      ...custom,
      stylePrompt: (event.target as HTMLTextAreaElement).value,
    },
  })
}

function setNegativePrompt(event: Event) {
  const current = style.value
  if (!current) return
  store.patchSettings({
    styleGuide: {
      ...current,
      negativePrompt: (event.target as HTMLTextAreaElement).value,
    },
  })
}

function setMaxColors(event: Event) {
  const current = style.value
  if (!current) return
  store.patchSettings({
    styleGuide: {
      ...current,
      maxColors: Math.min(64, Math.max(2, Number(value(event)) || 16)),
    },
  })
}

/** 套用风格模板：只覆盖模板声明过的字段，视角等保持项目原设定。 */
function applyStyleTemplate(template: AssetStyleTemplate) {
  const current = style.value
  if (!current) return
  store.patchSettings({ styleGuide: applyAssetStyle(current, template) })
}

/** 当前风格对应哪张模板；手改过风格锚点则为空。 */
const currentStyleId = computed(() => styleIdForGuide(style.value))

/** 取消风格，仅清显式锚点和模板负面，保留编辑元数据。 */
function clearStyleTemplate() {
  const current = style.value
  if (!current) return
  store.patchSettings({ styleGuide: clearAssetStyle(current) })
}

async function openLogs() {
  if (store.info.mode === 'browser') {
    showNotice('浏览器预览模式没有本地日志目录')
    return
  }
  try {
    await platform.openLogsFolder()
    showNotice('已打开日志目录')
  } catch (raw) {
    store.setError(raw)
  }
}

const updateSettings = computed(() => store.updateSettings)
const updateStatus = computed(() => store.updateStatus)
const updateBusy = computed(() => store.updateBusy)
const downloadedPath = computed(() => store.updateDownloadPath)

const generation = computed<GenerationProfile>(
  () => settings.value?.generation ?? { trigger: '', seed: 0 },
)
const checkBusy = ref(false)
const checkResult = ref<PackCheckResult | null>(null)

function patchGeneration(patch: Partial<GenerationProfile>) {
  const current = generation.value
  store.patchSettings({
    generation: {
      trigger: current.trigger ?? '',
      seed: current.seed ?? 0,
      ...patch,
    },
  })
  checkResult.value = null
}

function setTrigger(event: Event) {
  patchGeneration({ trigger: value(event) })
}

function setGenSeed(event: Event) {
  const seed = Math.max(0, Math.trunc(Number(value(event)) || 0))
  patchGeneration({ seed })
}

async function checkDependencies() {
  if (checkBusy.value) return
  checkBusy.value = true
  checkResult.value = null
  try {
    checkResult.value = await platform.checkGenerationProfile({ ...generation.value })
  } catch (raw) {
    store.setError(raw)
  } finally {
    checkBusy.value = false
  }
}

watch(
  () => store.settingsSection,
  (target) => {
    if (!target) return
    const match = SECTIONS[target.tab].find((item) => item.id === target.section)
    activeTab.value = target.tab
    activeSection.value = match?.id ?? SECTIONS[target.tab][0].id
    store.clearSettingsSection()
  },
  { immediate: true },
)

onMounted(() => {
  if (!store.updateSettings) void store.loadUpdateSettings()
  if (!store.editorSettings) void store.loadEditorSettings()
})

const EDITOR_DEFAULTS: EditorSettings = {
  showGrid: true,
  openMode: 'fit',
  shortcuts: {},
  confirmDeleteJob: true,
  stitchOverlap: 15,
  stitchFeather: 10,
  stitchProvider: '',
}

const editorPrefs = computed<EditorSettings>(() => ({
  ...EDITOR_DEFAULTS,
  ...(store.editorSettings ?? {}),
}))

async function patchEditor(patch: Partial<EditorSettings>) {
  const saved = await store.saveEditorSettings({ ...editorPrefs.value, ...patch })
  if (saved) showNotice('编辑器设置已保存')
}

function setShowGrid(event: Event) {
  void patchEditor({ showGrid: (event.target as HTMLInputElement).checked })
}

function setOpenMode(event: Event) {
  void patchEditor({ openMode: value(event) === 'actual' ? 'actual' : 'fit' })
}

function setConfirmDeleteJob(event: Event) {
  void patchEditor({ confirmDeleteJob: (event.target as HTMLInputElement).checked })
}

function clampStitchPercent(raw: string): number {
  const parsed = Number.parseInt(raw, 10)
  if (!Number.isFinite(parsed)) return 0
  return Math.min(50, Math.max(0, parsed))
}

function setStitchOverlap(event: Event) {
  void patchEditor({ stitchOverlap: clampStitchPercent(value(event)) })
}

function setStitchFeather(event: Event) {
  void patchEditor({ stitchFeather: clampStitchPercent(value(event)) })
}

function setStitchProvider(event: Event) {
  const next = value(event)
  void patchEditor({ stitchProvider: next === 'comfyui' || next === 'openai' ? next : '' })
}

async function saveUpdate(patch: Partial<UpdateSettings>) {
  await store.saveUpdateSettings(patch)
}

function setUpdateChannel(event: Event) {
  void saveUpdate({ channel: value(event) === 'dev' ? 'dev' : 'stable' })
}

function setUpdateAuto(event: Event) {
  void saveUpdate({ autoCheck: (event.target as HTMLInputElement).checked })
}

async function checkUpdates() {
  const status = await store.checkUpdates()
  if (status?.message) showNotice(status.message)
}

async function downloadUpdate() {
  const path = await store.downloadUpdate()
  if (path) showNotice('已下载并校验更新文件')
}

</script>

<template>
  <div v-if="project && settings && style && store.session" class="space-y-4">
    <PageHeader title="设置">
      <template #meta>
        <span class="pb-page-meta">{{ project.name }}</span>
      </template>
      <template #actions>
        <span
          v-if="savedHint"
          class="pb-fade-in flex items-center gap-1 rounded-md border border-green/30 bg-green/10 px-2.5 py-1 text-[11px] text-green"
        >
          <Check :size="11" />
          设置已保存
        </span>
        <span
          v-if="notice"
          class="pb-fade-in rounded-md border border-line bg-panel-2 px-2.5 py-1 text-[11px] text-ink"
        >
          {{ notice }}
        </span>
      </template>
    </PageHeader>

    <div class="space-y-2">
      <div class="pb-segmented" role="tablist" aria-label="设置分类">
        <button
          v-for="tab in TABS"
          :key="tab.id"
          type="button"
          role="tab"
          class="pb-segmented-item h-7 px-3"
          :class="activeTab === tab.id ? '!bg-accent !text-canvas' : ''"
          :aria-selected="activeTab === tab.id"
          @click="switchTab(tab.id)"
        >
          {{ tab.label }}
        </button>
      </div>
      <div
        class="pb-segmented ml-1 w-fit"
        role="tablist"
        :aria-label="`${TABS.find((tab) => tab.id === activeTab)?.label ?? ''}分节`"
      >
        <button
          v-for="section in SECTIONS[activeTab]"
          :key="section.id"
          type="button"
          role="tab"
          class="pb-segmented-item"
          :class="activeSection === section.id ? 'pb-segmented-item-active' : ''"
          :aria-selected="activeSection === section.id"
          @click="activeSection = section.id"
        >
          {{ section.label }}
        </button>
      </div>
    </div>

    <section v-if="activeTab === 'project' && activeSection === 'basic'" class="pb-card p-4">
      <SectionHeader title="项目" hint="作为导出与生成的默认值" />
      <div class="mt-4 grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
        <FieldBox label="项目名称">
          <input class="pb-input pb-input-sm" :value="project.name" maxlength="80" @input="setProjectName" />
        </FieldBox>
        <FieldBox label="目标引擎">
          <select class="pb-input pb-input-sm" :value="project.engine" @change="setEngine">
            <option v-for="engine in ENGINES" :key="engine" :value="engine">
              {{ engine === 'godot' ? 'Godot 4' : engine === 'tiled' ? 'Tiled' : '通用格式' }}
            </option>
          </select>
        </FieldBox>
        <FieldBox label="瓦片尺寸">
          <select class="pb-input pb-input-sm" :value="settings.tileSize" @change="setTileSize">
            <option v-for="size in TILE_SIZES" :key="size" :value="size">{{ size }} × {{ size }} px</option>
          </select>
        </FieldBox>
        <FieldBox
          label="版本保留上限"
          hint="0 = 不限制；超出的旧版本移入回收站"
        >
          <input
            type="number"
            min="0"
            max="200"
            class="pb-input pb-input-sm"
            aria-label="版本保留上限"
            :value="settings.versionLimit ?? 20"
            @change="setVersionLimit"
          />
        </FieldBox>
        </div>
    </section>

    <section v-if="activeTab === 'project' && activeSection === 'style'" class="pb-card p-4">
      <SectionHeader title="风格指南" hint="生成与后处理会按它约束结果" />
      <div class="mt-4 rounded-lg border border-line-soft bg-panel-2/30 p-3">
        <div class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
          <span class="pb-label">风格模板</span>
          <span class="text-[10px] text-faint">覆盖描边、受光、色数与提示词；视角在生成台调整</span>
        </div>
        <StyleTemplateGrid
          class="mt-2"
          :active-id="currentStyleId"
          @pick="applyStyleTemplate"
          @clear="clearStyleTemplate"
        />
      </div>
      <div class="mt-4 grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
        <FieldBox label="描边">
          <select class="pb-input pb-input-sm" :value="style.outline" @change="setStyle('outline', $event)">
            <option v-for="[key, label] in OUTLINES" :key="key" :value="key">{{ label }}</option>
          </select>
        </FieldBox>
        <FieldBox label="受光方向">
          <select class="pb-input pb-input-sm" :value="style.light" @change="setStyle('light', $event)">
            <option v-for="[key, label] in LIGHTS" :key="key" :value="key">{{ label }}</option>
          </select>
        </FieldBox>
        <FieldBox label="最大颜色数">
          <input
            type="number"
            min="2"
            max="64"
            class="pb-input pb-input-sm"
            :value="style.maxColors"
            @change="setMaxColors"
          />
        </FieldBox>
      </div>
      <div class="mt-3">
        <FieldBox
          label="风格锚点"
          hint="每次生成都会带上的固定画风词"
        >
          <textarea
            class="pb-input h-16 resize-y font-mono text-xs leading-relaxed"
            :value="style.stylePrompt"
            placeholder="例如：高清像素风，新世代幻想，纯色背景，高饱和但克制的配色"
            @change="setStylePrompt"
          />
        </FieldBox>
      </div>
      <div class="mt-3">
        <FieldBox label="默认负面提示词" hint="选择风格模板时在生成台显示；负面词留空不追加">
          <textarea
            class="pb-input h-20 resize-y font-mono text-xs leading-relaxed"
            :value="style.negativePrompt"
            :placeholder="DEFAULT_NEGATIVE_PROMPT"
            @change="setNegativePrompt"
          />
        </FieldBox>
      </div>
    </section>

    <section v-if="activeTab === 'project' && activeSection === 'generation'" class="pb-card p-4">
      <SectionHeader title="生成档案" hint="需要控制的生成参数；模型内置且固定" />
      <div class="mt-4 grid gap-3 sm:grid-cols-2">
        <FieldBox label="基准 seed" hint="0 = 随机">
          <input
            type="number"
            min="0"
            class="pb-input pb-input-sm"
            :value="generation.seed ?? 0"
            @change="setGenSeed"
          />
        </FieldBox>
        <FieldBox label="触发词（可选）" hint="追加到每次生成的提示词末尾">
          <input
            class="pb-input pb-input-sm font-mono"
            :value="generation.trigger ?? ''"
            placeholder="pixelstyle"
            @change="setTrigger($event)"
          />
        </FieldBox>
      </div>

      <div class="mt-3 flex flex-wrap items-center gap-2 text-[11px]">
        <button type="button" class="pb-btn h-7 px-2 py-0 text-[11px]" :disabled="checkBusy" @click="checkDependencies">
          <RefreshCw :size="12" :class="checkBusy ? 'animate-spin' : ''" />
          检查依赖
        </button>
        <span v-if="checkResult" class="text-[11px]" :class="checkResult.ok ? 'text-green' : 'text-danger'">
          {{ checkResult.message }}
        </span>
      </div>
      <div v-if="checkResult && !checkResult.ok" class="mt-2 space-y-1 text-[11px] text-muted">
        <p v-if="checkResult.missingNodes?.length">缺少节点：{{ checkResult.missingNodes.join('、') }}</p>
        <p v-if="checkResult.missingModels?.length">服务器上没有模型：{{ checkResult.missingModels.join('、') }}</p>
      </div>
    </section>

    <PaletteManager v-if="activeTab === 'project' && activeSection === 'palettes'" />

    <ExportScreen v-if="activeTab === 'project' && activeSection === 'export'" embedded />

    <AISettingsPanel v-if="activeTab === 'general' && activeSection === 'models'" />

    <section v-if="activeTab === 'general' && activeSection === 'generation'" class="pb-card p-4">
      <SectionHeader title="生成与队列" hint="生成任务的删除确认与拼接默认参数" />
      <div class="mt-4 space-y-3">
        <label class="pb-toggle-row">
          <span>
            删除任务二次确认
            <span class="mt-0.5 block text-[10px] text-faint">关闭后删除/清空生成任务不再弹出确认</span>
          </span>
          <input
            type="checkbox"
            class="size-3.5 accent-[var(--color-accent)]"
            :checked="editorPrefs.confirmDeleteJob"
            @change="setConfirmDeleteJob"
          />
        </label>
        <div class="grid grid-cols-2 gap-3">
          <FieldBox label="拼接默认重叠 %">
            <input
              type="number"
              min="0"
              max="50"
              step="1"
              class="pb-input pb-input-xs"
              :value="editorPrefs.stitchOverlap"
              @change="setStitchOverlap"
            />
          </FieldBox>
          <FieldBox label="拼接默认羽化 %">
            <input
              type="number"
              min="0"
              max="50"
              step="1"
              class="pb-input pb-input-xs"
              :value="editorPrefs.stitchFeather"
              @change="setStitchFeather"
            />
          </FieldBox>
        </div>
        <FieldBox label="拼接默认生成来源">
          <select
            class="pb-input pb-input-xs"
            :value="editorPrefs.stitchProvider"
            @change="setStitchProvider"
          >
            <option value="">跟随默认</option>
            <option value="comfyui">本机 ComfyUI</option>
            <option value="openai">云端 OpenAI</option>
          </select>
        </FieldBox>
      </div>
    </section>

    <section v-if="activeTab === 'general' && activeSection === 'editor'" class="pb-card p-4">
      <SectionHeader title="编辑器" hint="只影响像素编辑器的打开方式与画布显示" />
      <div class="mt-4 space-y-3">
        <label class="pb-toggle-row">
          显示像素网格
          <input
            type="checkbox"
            class="size-3.5 accent-[var(--color-accent)]"
            :checked="editorPrefs.showGrid"
            @change="setShowGrid"
          />
        </label>
        <FieldBox label="打开素材时">
          <select class="pb-input pb-input-xs" :value="editorPrefs.openMode" @change="setOpenMode">
            <option value="fit">适应窗口</option>
            <option value="actual">100%</option>
          </select>
        </FieldBox>
      </div>
    </section>

    <section v-if="activeTab === 'general' && activeSection === 'updates'" class="pb-card p-4">
        <SectionHeader title="应用" />
        <dl class="mt-3 grid grid-cols-2 gap-x-4 gap-y-2 text-[11px]">
          <div class="flex items-baseline justify-between gap-2 border-b border-line-soft pb-1.5">
            <dt class="text-faint">版本</dt>
            <dd class="truncate text-right font-mono text-[10px] text-ink">{{ store.info.version }}</dd>
          </div>
          <div class="flex items-baseline justify-between gap-2 border-b border-line-soft pb-1.5">
            <dt class="text-faint">平台</dt>
            <dd class="truncate text-right font-mono text-[10px] text-ink">{{ store.info.platform }}</dd>
          </div>
        </dl>
        <div v-if="updateSettings" class="mt-4 space-y-2.5 rounded-lg border border-line bg-panel-2/40 px-3 py-2.5">
          <div class="flex items-center justify-between gap-2">
            <span class="text-[11px] text-muted">更新通道</span>
            <select class="pb-input pb-input-xs w-28" :value="updateSettings.channel" @change="setUpdateChannel">
              <option value="stable">稳定版</option>
              <option value="dev">开发版</option>
            </select>
          </div>
          <label class="flex items-center justify-between gap-2 text-[11px] text-muted">
            启动时检查更新
            <input
              type="checkbox"
              class="size-3.5 accent-[var(--color-accent)]"
              :checked="updateSettings.autoCheck"
              @change="setUpdateAuto"
            />
          </label>
          <div class="flex flex-wrap items-center gap-2 pt-0.5">
            <button type="button" class="pb-btn h-7 px-2 py-0 text-[11px]" :disabled="updateBusy" @click="checkUpdates()">
              <RefreshCw :size="12" :class="updateBusy ? 'animate-spin' : ''" />
              检查更新
            </button>
            <button
              v-if="updateStatus?.available && updateStatus.downloadUrl"
              type="button"
              class="pb-btn pb-btn-primary h-7 px-2 py-0 text-[11px]"
              :disabled="updateBusy"
              @click="downloadUpdate()"
            >
              下载并校验
            </button>
            <span v-if="updateStatus" class="text-[10px]" :class="updateStatus.available ? 'text-accent' : 'text-faint'">
              {{ updateStatus.message }}
            </span>
          </div>
          <p v-if="updateStatus?.available && updateStatus.notes" class="text-[10px] leading-relaxed text-muted">
            {{ updateStatus.notes }}
          </p>
          <p v-if="downloadedPath" class="break-all font-mono text-[10px] text-green" :title="downloadedPath">
            已校验：{{ shortPath(downloadedPath, 46) }}
          </p>
        </div>
        <div class="mt-4 flex flex-wrap gap-2">
          <button type="button" class="pb-btn h-8 px-3 py-0 text-xs" @click="openLogs()">
            <FileText :size="13" />
            打开日志目录
          </button>
        </div>
        <p class="mt-3 flex items-start gap-1.5 text-[11px] leading-relaxed text-faint">
          <Info :size="12" class="mt-0.5 shrink-0" />
          更新包经签名校验后才会下载，安装由你手动执行；应用不发送遥测。
        </p>
      </section>
  </div>
</template>
