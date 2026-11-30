<script setup lang="ts">
import {
  Bot,
  Check,
  Cpu,
  Download,
  FolderOpen,
  Image as ImageIcon,
  Loader2,
  MessageSquareText,
  Radar,
  Save,
  Wifi,
  X,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { AI_PROVIDERS } from '../domain/types'
import type {
  AIProviderId,
  AIEditProviderMode,
  AISettings,
  AISettingsInput,
  AITestResult,
  AITextProviderMode,
  ComfySetupProgress,
  ComfySetupStatus,
} from '../domain/types'
import { platform } from '../platform'
import { useAppStore } from '../stores/app'
import FieldBox from './FieldBox.vue'
import SectionHeader from './SectionHeader.vue'

const store = useAppStore()

const aiForm = reactive<AISettingsInput>({
  defaultProvider: 'comfyui',
  comfy: {
    baseUrl: 'http://127.0.0.1:8188',
    installPath: '',
  },
  openai: {
    baseUrl: 'https://api.openai.com/v1',
    model: 'gpt-image-1',
    editModel: '',
    editProvider: 'shared',
    editBaseUrl: '',
    editApiKey: '',
    editClearKey: false,
    textModel: 'gpt-4o-mini',
    size: '1024x1024',
    textProvider: 'shared',
    textBaseUrl: '',
    apiKey: '',
    clearKey: false,
    textApiKey: '',
    textClearKey: false,
  },
})
const testing = ref<AIProviderId | null>(null)
const testMessage = ref<AITestResult | null>(null)
const savedNotice = ref<string | null>(null)
let savedTimer: ReturnType<typeof setTimeout> | null = null

/* ------------------------------------------------ 本地 ComfyUI 依赖 */
const setup = ref<ComfySetupStatus | null>(null)
const setupProgress = ref<ComfySetupProgress | null>(null)
const setupBusy = ref(false)
const setupError = ref<string | null>(null)
let offSetup: (() => void) | null = null

const BACKEND_LABELS: Record<ComfySetupStatus['backend'], string> = {
  cuda: 'NVIDIA CUDA',
  rocm: 'AMD ROCm',
  directml: 'DirectML',
  cpu: 'CPU 推理',
  unknown: '未确认',
}

function formatSize(bytes?: number): string {
  if (!bytes || bytes <= 0) return ''
  if (bytes >= 1 << 30) return `${(bytes / (1 << 30)).toFixed(1)} GB`
  return `${Math.round(bytes / (1 << 20))} MB`
}

async function refreshSetup() {
  try {
    setup.value = await platform.getComfySetupStatus(aiForm.comfy.installPath ?? '')
  } catch (raw) {
    setupError.value = raw instanceof Error ? raw.message : '无法读取 ComfyUI 状态'
  }
}

async function chooseComfyDir() {
  try {
    const dir = await platform.pickDirectory('选择 ComfyUI 文件夹（包含 main.py）')
    if (!dir) return
    aiForm.comfy.installPath = dir
    setupError.value = null
    await refreshSetup()
  } catch (raw) {
    setupError.value = raw instanceof Error ? raw.message : '无法选择文件夹'
  }
}

async function installSetup() {
  if (setupBusy.value) return
  setupBusy.value = true
  setupError.value = null
  setupProgress.value = null
  offSetup?.()
  offSetup = platform.onComfySetup((progress) => {
    setupProgress.value = progress
    if (progress.done) {
      setupBusy.value = false
      if (progress.error) setupError.value = progress.error
      void refreshSetup()
    }
  })
  try {
    // 先保存路径，后端按已保存设置解析安装目录。
    const saved = await store.saveAISettings(snapshot())
    if (saved) syncAIForm(saved)
    await platform.installComfyDependencies(aiForm.comfy.installPath ?? '')
  } catch (raw) {
    setupBusy.value = false
    setupError.value = raw instanceof Error ? raw.message : '安装失败'
  }
}

async function cancelSetup() {
  try {
    await platform.cancelComfyDependencies()
  } finally {
    setupBusy.value = false
    setupProgress.value = { stage: '已取消', done: true }
  }
}

const setupMissing = computed(() => {
  const status = setup.value
  if (!status) return []
  const items: string[] = []
  for (const node of status.nodes) if (!node.installed) items.push(node.label)
  for (const file of status.files) if (!file.installed) items.push(file.label)
  return items
})

const ownsEdit = computed(() => aiForm.openai.editProvider === 'own')
const ownsText = computed(() => aiForm.openai.textProvider === 'own')

function syncAIForm(next: AISettings | null) {
  if (!next) return
  aiForm.defaultProvider = next.defaultProvider
  aiForm.comfy = {
    ...next.comfy,
  }
  aiForm.openai = {
    baseUrl: next.openai.baseUrl,
    model: next.openai.model,
    editModel: next.openai.editModel,
    editProvider: next.openai.editProvider,
    editBaseUrl: next.openai.editBaseUrl,
    editApiKey: '',
    editClearKey: false,
    textModel: next.openai.textModel,
    size: next.openai.size,
    textProvider: next.openai.textProvider,
    textBaseUrl: next.openai.textBaseUrl,
    apiKey: '',
    clearKey: false,
    textApiKey: '',
    textClearKey: false,
  }
}

watch(() => store.aiSettings, syncAIForm, { immediate: true })

onMounted(() => {
  if (!store.aiSettings) void store.loadAISettings()
  void refreshSetup()
})

onBeforeUnmount(() => {
  offSetup?.()
})

function snapshot(): AISettingsInput {
  return {
    defaultProvider: aiForm.defaultProvider,
    comfy: { ...aiForm.comfy },
    openai: { ...aiForm.openai },
  }
}

function setEditProvider(mode: AIEditProviderMode) {
  aiForm.openai.editProvider = mode
  if (mode === 'shared') {
    aiForm.openai.editApiKey = ''
    aiForm.openai.editClearKey = false
  }
}

function setTextProvider(mode: AITextProviderMode) {
  aiForm.openai.textProvider = mode
  if (mode === 'shared') {
    aiForm.openai.textApiKey = ''
    aiForm.openai.textClearKey = false
  }
}

function showSaved(text: string) {
  savedNotice.value = text
  if (savedTimer) clearTimeout(savedTimer)
  savedTimer = setTimeout(() => {
    if (savedNotice.value === text) savedNotice.value = null
  }, 4000)
}

const detecting = ref(false)

/**
 * 自动探测本机 ComfyUI：先试表单里的地址，再试 8188 / 8000 等常用端口。
 * 找到后写入表单并立即保存，模型清单随之可用；找不到时说明试过哪些地址。
 */
async function detectComfy() {
  detecting.value = true
  testMessage.value = null
  try {
    const found = await platform.detectComfyUI(aiForm.comfy.baseUrl)
    if (!found.baseUrl) {
      testMessage.value = {
        ok: false,
        message: '没有发现运行中的 ComfyUI',
        detail: `已尝试 ${found.tried.join('、')}。先启动 ComfyUI，再点一次；也可以直接手填地址。`,
      }
      return
    }
    aiForm.comfy.baseUrl = found.baseUrl
    const saved = await store.saveAISettings(snapshot())
    if (saved) syncAIForm(saved)
    testMessage.value = {
      ok: true,
      message: `已连接 ComfyUI：${found.baseUrl}`,
      detail: '服务可用。模型由软件内置并固定，不读取服务器模型列表。',
    }
  } catch (raw) {
    testMessage.value = { ok: false, message: '自动检测失败', detail: String(raw) }
  } finally {
    detecting.value = false
  }
}

async function saveAI() {
  const saved = await store.saveAISettings(snapshot())
  if (!saved) return
  syncAIForm(saved)
  testMessage.value = null
  showSaved('已保存 AI 设置')
}

/**
 * 后端校验的是*已保存*的设置，所以要先保存表单——否则
 * 校验就会在无声中验证过期的数值。
 */
async function testAI(id: AIProviderId) {
  testing.value = id
  testMessage.value = null
  try {
    const saved = await store.saveAISettings(snapshot())
    if (!saved) {
      testMessage.value = { ok: false, message: store.error?.message ?? '保存设置失败' }
      return
    }
    syncAIForm(saved)
    const result = await store.testAIProvider(id)
    testMessage.value = result ?? {
      ok: false,
      message: store.error?.message ?? '连接失败',
      detail: store.error?.detail,
    }
  } finally {
    testing.value = null
  }
}
</script>

<template>
  <section class="pb-card p-4">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <SectionHeader
        title="AI 生成"
        hint="密钥只保存在本机"
      />
      <div class="flex shrink-0 flex-wrap items-center gap-2">
        <span
          class="pb-chip font-mono text-[10px]"
          :class="store.aiSettings?.openai.hasKey ? 'text-green' : 'text-faint'"
        >
          图像 Key {{ store.aiSettings?.openai.hasKey ? '已保存' : '未保存' }}
        </span>
        <span
          v-if="ownsText"
          class="pb-chip font-mono text-[10px]"
          :class="store.aiSettings?.openai.textHasKey ? 'text-green' : 'text-faint'"
        >
          文本 Key {{ store.aiSettings?.openai.textHasKey ? '已保存' : '未保存' }}
        </span>
        <span v-else class="pb-chip font-mono text-[10px] text-faint">文本沿用图像接口</span>
      </div>
    </div>

    <div class="mt-4 rounded-lg border border-line bg-panel-2/40 px-3 py-2.5">
      <div class="flex flex-wrap items-center gap-3">
        <span class="text-[11px] text-muted">默认供应商</span>
        <select v-model="aiForm.defaultProvider" class="pb-input h-7 px-2 text-[11px]">
          <option v-for="provider in AI_PROVIDERS" :key="provider" :value="provider">
            {{ provider === 'comfyui' ? 'ComfyUI（本地）' : 'OpenAI 兼容（云）' }}
          </option>
        </select>
      </div>
      <p class="mt-1 text-[11px] text-faint">新建 AI 草稿时默认选中的通道</p>
    </div>

    <div class="mt-4 grid gap-4 xl:grid-cols-2">
      <div class="rounded-lg border border-line bg-panel-2/30 p-3">
        <div class="flex items-center gap-2">
          <ImageIcon :size="13" class="text-accent" />
          <h3 class="text-xs font-medium text-ink">图像模型（OpenAI 兼容）</h3>
        </div>
        <div class="mt-3 grid gap-3">
          <FieldBox label="接口地址">
            <input
              v-model="aiForm.openai.baseUrl"
              class="pb-input font-mono text-xs"
              placeholder="https://api.openai.com/v1"
            />
          </FieldBox>
          <div class="grid gap-3 sm:grid-cols-2">
            <FieldBox label="图像模型">
              <input
                v-model="aiForm.openai.model"
                class="pb-input font-mono text-xs"
                placeholder="gpt-image-1"
              />
            </FieldBox>
            <FieldBox label="默认尺寸" hint="生成台会按宽高比自动换算">
              <select v-model="aiForm.openai.size" class="pb-input font-mono text-xs">
                <option value="1024x1024">1024 × 1024（方）</option>
                <option value="1536x1024">1536 × 1024（横）</option>
                <option value="1024x1536">1024 × 1536（竖）</option>
              </select>
            </FieldBox>
          </div>
          <div class="rounded-lg border border-line-soft bg-panel/40 p-3">
            <h4 class="text-[11px] font-medium text-ink">编辑模型（局部重绘与参考图）</h4>
            <div class="mt-3 grid gap-3">
              <div>
                <span class="pb-label">接口来源</span>
                <div class="mt-1.5 inline-flex overflow-hidden rounded-md border border-line" role="group" aria-label="编辑接口来源">
                  <button
                    type="button"
                    class="px-2.5 py-1 text-[11px] transition-colors"
                    :class="!ownsEdit ? 'bg-accent text-canvas' : 'bg-panel-2 text-muted hover:text-ink'"
                    :aria-pressed="!ownsEdit"
                    @click="setEditProvider('shared')"
                  >
                    沿用图像接口
                  </button>
                  <button
                    type="button"
                    class="px-2.5 py-1 text-[11px] transition-colors"
                    :class="ownsEdit ? 'bg-accent text-canvas' : 'bg-panel-2 text-muted hover:text-ink'"
                    :aria-pressed="ownsEdit"
                    @click="setEditProvider('own')"
                  >
                    独立接口
                  </button>
                </div>
                <p class="mt-1 text-[11px] leading-relaxed text-faint">
                  {{ ownsEdit
                    ? '编辑请求走下面单独的地址与密钥，不会回退到图像接口。'
                    : '编辑请求复用图像接口地址与 API Key，模型可单独指定。' }}
                </p>
              </div>
              <FieldBox label="编辑模型" hint="不支持蒙版编辑时，改填支持 /images/edits 的模型">
                <input
                  v-model="aiForm.openai.editModel"
                  class="pb-input font-mono text-xs"
                  placeholder="留空沿用图像模型"
                />
              </FieldBox>
              <template v-if="ownsEdit">
                <FieldBox label="编辑接口地址">
                  <input
                    v-model="aiForm.openai.editBaseUrl"
                    class="pb-input font-mono text-xs"
                    placeholder="https://api.example.com/v1"
                  />
                </FieldBox>
                <FieldBox
                  label="编辑 API Key"
                  :hint="store.aiSettings?.openai.editHasKey ? '已保存；留空表示不改' : '仅用于独立编辑接口'"
                >
                  <input
                    v-model="aiForm.openai.editApiKey"
                    type="password"
                    class="pb-input font-mono text-xs"
                    autocomplete="new-password"
                    :placeholder="store.aiSettings?.openai.editHasKey ? '••••••••（已保存，留空不改）' : 'sk-...'"
                  />
                </FieldBox>
                <label class="flex items-center gap-2 text-[11px] text-muted">
                  <input
                    v-model="aiForm.openai.editClearKey"
                    type="checkbox"
                    class="size-3.5 accent-[var(--color-accent)]"
                  />
                  清除已保存的编辑 API Key
                </label>
              </template>
            </div>
          </div>
          <FieldBox
            label="图像 API Key"
            :hint="store.aiSettings?.openai.hasKey ? '已保存；留空表示不改' : undefined"
          >
            <input
              v-model="aiForm.openai.apiKey"
              type="password"
              class="pb-input font-mono text-xs"
              autocomplete="new-password"
              :placeholder="store.aiSettings?.openai.hasKey ? '••••••••（已保存，留空不改）' : 'sk-...'"
            />
          </FieldBox>
          <label class="flex items-center gap-2 text-[11px] text-muted">
            <input v-model="aiForm.openai.clearKey" type="checkbox" class="size-3.5 accent-[var(--color-accent)]" />
            清除已保存的图像 API Key
          </label>
        </div>
      </div>

      <div class="rounded-lg border border-line bg-panel-2/30 p-3">
        <div class="flex items-center gap-2">
          <MessageSquareText :size="13" class="text-accent" />
          <h3 class="text-xs font-medium text-ink">文本模型（AI 文案与提示词）</h3>
        </div>
        <div class="mt-3 grid gap-3">
          <div>
            <span class="pb-label">接口来源</span>
            <div class="mt-1.5 inline-flex overflow-hidden rounded-md border border-line" role="group" aria-label="文本接口来源">
              <button
                type="button"
                class="px-2.5 py-1 text-[11px] transition-colors"
                :class="!ownsText ? 'bg-accent text-canvas' : 'bg-panel-2 text-muted hover:text-ink'"
                :aria-pressed="!ownsText"
                @click="setTextProvider('shared')"
              >
                沿用图像接口
              </button>
              <button
                type="button"
                class="px-2.5 py-1 text-[11px] transition-colors"
                :class="ownsText ? 'bg-accent text-canvas' : 'bg-panel-2 text-muted hover:text-ink'"
                :aria-pressed="ownsText"
                @click="setTextProvider('own')"
              >
                独立接口
              </button>
            </div>
            <p class="mt-1 text-[11px] leading-relaxed text-faint">
              {{ ownsText
                ? '文本请求走下面单独的地址与密钥，适合文本和图像来自不同供应商。'
                : '文本请求复用上面的图像接口地址与 API Key。' }}
            </p>
          </div>
          <FieldBox label="文本模型" hint="填接口支持的对话模型名">
            <input
              v-model="aiForm.openai.textModel"
              class="pb-input font-mono text-xs"
              placeholder="gpt-4o-mini"
            />
          </FieldBox>
          <template v-if="ownsText">
            <FieldBox label="文本接口地址">
              <input
                v-model="aiForm.openai.textBaseUrl"
                class="pb-input font-mono text-xs"
                placeholder="https://api.example.com/v1"
              />
            </FieldBox>
            <FieldBox
              label="文本 API Key"
              :hint="store.aiSettings?.openai.textHasKey ? '已保存；留空表示不改' : undefined"
            >
              <input
                v-model="aiForm.openai.textApiKey"
                type="password"
                class="pb-input font-mono text-xs"
                autocomplete="new-password"
                :placeholder="store.aiSettings?.openai.textHasKey ? '••••••••（已保存，留空不改）' : 'sk-...'"
              />
            </FieldBox>
            <label class="flex items-center gap-2 text-[11px] text-muted">
              <input v-model="aiForm.openai.textClearKey" type="checkbox" class="size-3.5 accent-[var(--color-accent)]" />
              清除已保存的文本 API Key
            </label>
          </template>
        </div>
      </div>

      <div class="rounded-lg border border-line bg-panel-2/30 p-3 xl:col-span-2">
        <div class="flex items-center gap-2">
          <Bot :size="13" class="text-accent" />
          <h3 class="text-xs font-medium text-ink">本地 ComfyUI</h3>
        </div>
        <div class="mt-3 grid gap-3">
          <FieldBox label="ComfyUI 地址" hint="手填，也可以自动检测本机正在运行的实例">
            <div class="flex items-center gap-2">
              <input
                v-model="aiForm.comfy.baseUrl"
                class="pb-input min-w-0 flex-1 font-mono text-xs"
                placeholder="http://127.0.0.1:8188"
              />
              <button
                type="button"
                class="pb-btn h-9 shrink-0 px-2.5 py-1 text-xs whitespace-nowrap"
                :disabled="detecting"
                title="依次探测本机正在运行的 ComfyUI"
                @click="detectComfy()"
              >
                <Radar :size="12" :class="detecting ? 'animate-spin' : ''" />
                {{ detecting ? '检测中' : '自动检测' }}
              </button>
            </div>
          </FieldBox>

          <FieldBox label="ComfyUI 文件夹" hint="包含 main.py 的那一层；只用于安装节点与模型，不修改 ComfyUI 本体">
            <div class="flex items-center gap-2">
              <input
                v-model="aiForm.comfy.installPath"
                class="pb-input min-w-0 flex-1 font-mono text-xs"
                placeholder="例如 D:\ComfyUI_AMD\ComfyUI"
                @change="refreshSetup()"
              />
              <button type="button" class="pb-btn h-9 shrink-0 px-2.5 py-1 text-xs whitespace-nowrap" @click="chooseComfyDir()">
                <FolderOpen :size="12" />
                选择
              </button>
            </div>
          </FieldBox>
        </div>

        <div class="mt-3 rounded-lg border border-line bg-panel-2/40 p-3">
          <div class="flex flex-wrap items-center gap-2 text-[11px]">
            <Cpu :size="13" class="text-accent" />
            <span class="font-medium text-ink">运行时与 GPU</span>
            <span
              class="pb-chip px-1.5 py-0 font-mono text-[9px]"
              :class="setup?.accelerated ? 'text-green' : 'text-amber'"
            >
              {{ setup ? BACKEND_LABELS[setup.backend] : '读取中' }}
            </span>
            <span v-if="setup?.version" class="font-mono text-[10px] text-faint">ComfyUI {{ setup.version }}</span>
            <span v-if="setup?.device" class="min-w-0 max-w-full truncate font-mono text-[10px] text-faint" :title="setup.device">
              {{ setup.device }}
            </span>
            <span v-if="setup?.vramBytes" class="font-mono text-[10px] text-faint">{{ formatSize(setup.vramBytes) }}</span>
          </div>
          <p v-if="setup?.warning" class="mt-1.5 text-[10px] leading-relaxed text-amber">{{ setup.warning }}</p>
          <div v-if="setup" class="mt-2 grid gap-1.5 sm:grid-cols-2">
            <div v-for="node in setup.nodes" :key="node.id" class="flex items-center gap-1.5 text-[10px]">
              <Check v-if="node.installed" :size="11" class="shrink-0 text-green" />
              <X v-else :size="11" class="shrink-0 text-amber" />
              <span class="min-w-0 truncate" :class="node.installed ? 'text-faint' : 'text-ink'">{{ node.label }}</span>
            </div>
            <div v-for="file in setup.files" :key="file.id" class="flex items-center gap-1.5 text-[10px]">
              <Check v-if="file.installed" :size="11" class="shrink-0 text-green" />
              <X v-else :size="11" class="shrink-0 text-amber" />
              <span class="min-w-0 truncate" :class="file.installed ? 'text-faint' : 'text-ink'">{{ file.label }}</span>
              <span v-if="formatSize(file.size)" class="shrink-0 font-mono text-[9px] text-faint">{{ formatSize(file.size) }}</span>
            </div>
          </div>
          <div v-if="setupProgress" class="mt-2 space-y-1">
            <div class="flex items-center justify-between gap-2 text-[10px] text-faint">
              <span class="min-w-0 truncate">{{ setupProgress.stage }}</span>
              <span v-if="setupProgress.received" class="shrink-0 font-mono">
                {{ formatSize(setupProgress.received) }} / {{ formatSize(setupProgress.total) }}
              </span>
            </div>
            <progress v-if="setupBusy" class="h-1.5 w-full" :value="setupProgress.percent ?? 0" max="100" />
          </div>
          <p v-if="setupError" role="alert" class="mt-1.5 whitespace-pre-line text-[10px] leading-relaxed text-danger">{{ setupError }}</p>
          <div class="mt-2 flex flex-wrap items-center gap-2">
            <button
              type="button"
              class="pb-btn pb-btn-primary h-7 px-2.5 text-[11px]"
              :disabled="setupBusy"
              :title="setupMissing.length ? `将安装：${setupMissing.join('、')}` : '依赖已齐全，可用于检查更新'"
              @click="installSetup()"
            >
              <Download :size="12" />
              {{ setupBusy ? '安装中' : setupMissing.length ? '一键安装依赖' : '检查更新' }}
            </button>
            <button v-if="setupBusy" type="button" class="pb-btn h-7 px-2.5 text-[11px]" @click="cancelSetup()">取消</button>
            <button type="button" class="pb-btn h-7 px-2.5 text-[11px]" :disabled="setupBusy" @click="refreshSetup()">刷新状态</button>
            <span class="text-[10px] text-faint">只下载节点与 SDXL 模型，不安装 ComfyUI 本体</span>
          </div>
        </div>

      </div>
    </div>

    <div
      v-if="testMessage"
      class="pb-fade-in mt-3 rounded-lg border px-3 py-2 text-[11px]"
      :class="testMessage.ok
        ? 'border-line bg-panel-2 text-ink'
        : 'border-[#c94f4f]/40 bg-[#c94f4f]/10 text-ink'"
    >
      <div class="flex items-center gap-2">
        <Wifi :size="12" :class="testMessage.ok ? 'text-green' : 'text-danger'" />
        <span class="flex-1">{{ testMessage.message }}</span>
      </div>
      <p v-if="testMessage.detail" class="mt-1 break-all font-mono text-[10px] leading-relaxed text-faint">
        {{ testMessage.detail }}
      </p>
      <div v-if="testMessage.text" class="mt-2 flex items-start gap-2 border-t border-line-soft pt-2">
        <MessageSquareText
          :size="12"
          class="mt-0.5 shrink-0"
          :class="testMessage.text.ok ? 'text-green' : 'text-danger'"
        />
        <div class="min-w-0 flex-1">
          <div>{{ testMessage.text.message }}</div>
          <p v-if="testMessage.text.detail" class="mt-0.5 break-all font-mono text-[10px] text-faint">
            {{ testMessage.text.detail }}
          </p>
        </div>
      </div>
    </div>

    <div class="mt-4 flex flex-wrap items-center gap-2">
      <button
        type="button"
        class="pb-btn pb-btn-primary px-3 py-1.5 text-xs"
        :disabled="store.busy"
        @click="saveAI()"
      >
        <Save :size="13" />
        保存 AI 设置
      </button>
      <button
        type="button"
        class="pb-btn px-3 py-1.5 text-xs"
        :disabled="testing !== null"
        @click="testAI('openai')"
      >
        <Loader2 v-if="testing === 'openai'" :size="13" class="animate-spin" />
        <Wifi v-else :size="13" />
        测试接口
      </button>
      <button
        type="button"
        class="pb-btn px-3 py-1.5 text-xs"
        :disabled="testing !== null"
        @click="testAI('comfyui')"
      >
        <Loader2 v-if="testing === 'comfyui'" :size="13" class="animate-spin" />
        <Bot v-else :size="13" />
        测试 ComfyUI
      </button>
      <span
        v-if="savedNotice"
        class="pb-fade-in flex items-center gap-1.5 rounded-md border border-green/30 bg-green/10 px-2.5 py-1.5 text-[11px] text-green"
      >
        <Check :size="12" />
        {{ savedNotice }}
      </span>
    </div>
  </section>
</template>
