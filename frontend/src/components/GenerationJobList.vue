<script setup lang="ts">
/**
 * 生成任务列表的唯一实现：生成台的「生成队列」与顶栏的进度弹窗
 * 都渲染它。页签、折叠、取消、删除、清空已失败/已结束都在这里，
 * 两个入口不再维护两份样式与逻辑。
 */
import { Ban, ChevronDown, Map as MapIcon, Sparkles, Trash2 } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import type { AIJob, AIJobState, MapGeneratePurpose } from '../domain/types'
import { useAppStore } from '../stores/app'
import { confirmDialog } from '../lib/dialogs'

const props = withDefaults(
  defineProps<{
    /** 该入口负责的任务集合；组件只做展示与操作，不决定范围。 */
    jobs: AIJob[]
    /** 顶栏弹窗场景：显示「返回地图 / 在生成台查看」导航并通知宿主关闭。 */
    standalone?: boolean
    title?: string
  }>(),
  { standalone: false, title: '生成队列' },
)
const emit = defineEmits<{ navigate: [] }>()

const store = useAppStore()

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
const PURPOSE_LABELS: Record<MapGeneratePurpose, string> = {
  tile: '图块',
  map: '地图',
  prop: '道具',
  fx: '特效',
  outpaint: '地图扩边',
  stitch: '地图拼接',
}

const ACTIVE_STATES: AIJobState[] = ['queued', 'running']
const TERMINAL_STATES: AIJobState[] = ['done', 'failed', 'canceled']

type JobTab = 'all' | 'active' | 'done' | 'failed'
const JOB_TABS: Array<{ id: JobTab; label: string }> = [
  { id: 'all', label: '全部' },
  { id: 'active', label: '进行中' },
  { id: 'done', label: '已完成' },
  { id: 'failed', label: '失败' },
]
const jobTab = ref<JobTab>('all')

const activeJobs = computed(() => props.jobs.filter((job) => ACTIVE_STATES.includes(job.state)))
const doneJobs = computed(() => props.jobs.filter((job) => job.state === 'done'))
const failedJobs = computed(() => props.jobs.filter((job) => job.state === 'failed' || job.state === 'canceled'))
const finishedJobs = computed(() => props.jobs.filter((job) => TERMINAL_STATES.includes(job.state)))
const visibleJobs = computed(() => {
  switch (jobTab.value) {
    case 'active': return activeJobs.value
    case 'done': return doneJobs.value
    case 'failed': return failedJobs.value
    default: return props.jobs
  }
})
function tabCount(tab: JobTab): number {
  switch (tab) {
    case 'active': return activeJobs.value.length
    case 'done': return doneJobs.value.length
    case 'failed': return failedJobs.value.length
    default: return props.jobs.length
  }
}

/** 已完成的任务默认展开最新的一条，之后新增完成时自动切过去；删掉后收起，不悄悄打开别的结果。 */
const expandedJobId = ref<string | null>(null)
let knownDoneIds = new Set<string>()
watch(
  doneJobs,
  (jobs) => {
    const ids = new Set(jobs.map((job) => job.id))
    const fresh = [...ids].filter((id) => !knownDoneIds.has(id))
    const newest = [...jobs].sort((a, b) => new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime())[0]
    const firstLook = knownDoneIds.size === 0
    knownDoneIds = ids
    if (firstLook) {
      expandedJobId.value = newest?.id ?? null
    } else if (fresh.length === 1) {
      expandedJobId.value = fresh[0]
    } else if (expandedJobId.value && !ids.has(expandedJobId.value)) {
      expandedJobId.value = null
    }
  },
  { immediate: true },
)
function toggleJob(job: AIJob) {
  if (job.state !== 'done') return
  expandedJobId.value = expandedJobId.value === job.id ? null : job.id
}

/** 删除前二次确认可以在「设置 → 生成与队列」里关闭。 */
async function confirmRemoval(message: string, confirmText: string): Promise<boolean> {
  if (store.editorSettings?.confirmDeleteJob === false) return true
  return confirmDialog({
    title: '删除生成任务',
    message: `${message} 已采用的素材不受影响。`,
    confirmText,
    tone: 'danger',
  })
}
async function cancelJob(job: AIJob) {
  await store.cancelAIJob(job.id)
}
async function deleteJob(job: AIJob) {
  if (!TERMINAL_STATES.includes(job.state)) return
  const label = titleText(job).slice(0, 24)
  if (!await confirmRemoval(`「${label}」及其生成结果会从磁盘删除。`, '删除')) return
  await store.deleteAIJob(job.id)
}
async function clearFailed() {
  const list = failedJobs.value
  if (!list.length) return
  if (!await confirmRemoval(`${list.length} 个失败/已取消任务的记录会从磁盘删除。`, '清空已失败')) return
  for (const job of list) await store.deleteAIJob(job.id)
}
async function clearFinished() {
  const list = finishedJobs.value
  if (!list.length) return
  if (!await confirmRemoval(`${list.length} 个已结束任务及其生成结果会从磁盘删除。`, '清空已结束')) return
  for (const job of list) await store.deleteAIJob(job.id)
}

function purposeLabel(job: AIJob): string {
  if (job.mapPurpose) return PURPOSE_LABELS[job.mapPurpose]
  return job.mode === 'inpaint' ? '局部重绘' : '素材'
}
/** 用于删除确认等场景的简短标题；界面标题只显示用户填写的名字。 */
function titleText(job: AIJob): string {
  const name = job.name.trim()
  if (name) return name
  return job.prompt.trim() || '未命名任务'
}
/** 提示词始终放在下方的灰色一行，顶部只显示用户填写的名字。 */
function promptLine(job: AIJob): string {
  const prompt = job.prompt.trim()
  if (!prompt) return ''
  return prompt === job.name.trim() ? '' : prompt
}
function openMap(job: AIJob) {
  if (!job.mapId) return
  store.requestFocus('map', job.mapId)
  void store.setRoute('maps')
  emit('navigate')
}
function openGenerate() {
  void store.setRoute('generate')
  emit('navigate')
}
</script>

<template>
  <div class="pb-card overflow-hidden">
    <div class="flex items-center justify-between gap-2 px-3 py-2">
      <div class="flex min-w-0 items-center gap-2">
        <h3 class="shrink-0 text-xs font-semibold text-ink">{{ props.title }}</h3>
        <span class="truncate font-mono text-[10px] text-faint" :title="`${activeJobs.length} 个进行中，${finishedJobs.length} 个已结束`">
          {{ activeJobs.length }} 个进行中 · {{ finishedJobs.length }} 个结果
        </span>
      </div>
      <div class="flex items-center gap-2">
        <button
          v-if="failedJobs.length"
          type="button"
          class="pb-btn px-2 py-0.5 text-[10px]"
          title="删除全部失败与已取消任务"
          @click="clearFailed()"
        >
          <Trash2 :size="11" />
          清空已失败
        </button>
        <button
          v-if="finishedJobs.length"
          type="button"
          class="pb-btn px-2 py-0.5 text-[10px]"
          title="删除全部已结束任务及其生成结果"
          @click="clearFinished()"
        >
          <Trash2 :size="11" />
          清空已结束
        </button>
      </div>
    </div>
    <div class="flex flex-wrap items-center gap-1 border-y border-line-soft bg-panel-2/30 px-2 py-1.5">
      <button
        v-for="tab in JOB_TABS"
        :key="tab.id"
        type="button"
        class="rounded-md px-2 py-1 text-[10px] transition-colors"
        :class="jobTab === tab.id ? 'bg-panel-3 text-ink' : 'text-faint hover:text-ink'"
        :aria-pressed="jobTab === tab.id"
        @click="jobTab = tab.id"
      >
        {{ tab.label }}
        <span class="ml-1 font-mono text-[9px] text-faint">{{ tabCount(tab.id) }}</span>
      </button>
    </div>
    <div class="space-y-2 p-2">
      <article
        v-for="job in visibleJobs"
        :key="job.id"
        :data-job-id="job.id"
        :data-job-state="job.state"
        :data-job-purpose="job.mapPurpose ?? ''"
        class="rounded-lg border border-line-soft bg-canvas/50 px-3 py-2"
      >
        <div class="flex flex-wrap items-center gap-2 text-[11px]">
          <button
            type="button"
            class="flex min-w-0 flex-1 items-center gap-2 text-left disabled:cursor-default"
            :disabled="job.state !== 'done'"
            :title="job.state === 'done' ? (expandedJobId === job.id ? '收起生成结果' : '展开生成结果') : ''"
            @click="toggleJob(job)"
          >
            <ChevronDown
              v-if="job.state === 'done'"
              :size="12"
              class="shrink-0 text-faint transition-transform"
              :class="expandedJobId === job.id ? '' : '-rotate-90'"
            />
            <span class="shrink-0 font-medium" :class="JOB_STATE_TONE[job.state]">
              {{ JOB_STATE_LABEL[job.state] }}
            </span>
            <span class="pb-chip shrink-0 font-mono text-[9px]">
              {{ job.provider === 'comfyui' ? 'ComfyUI' : '云 API' }}
            </span>
            <span class="shrink-0 font-mono text-[9px] text-faint">
              {{ job.width }}×{{ job.height }} · ×{{ job.count }} · 种子 {{ job.seed }}
            </span>
            <span
              v-if="job.model"
              class="max-w-40 shrink-0 truncate font-mono text-[9px] text-faint"
              :title="job.model"
            >
              {{ job.model }}
            </span>
            <span
              v-if="job.mapPurpose"
              class="pb-chip shrink-0 px-1.5 py-0 text-[9px]"
            >
              {{ purposeLabel(job) }}
            </span>
            <span
              v-if="job.name.trim()"
              class="min-w-0 truncate text-ink"
              :title="job.name.trim()"
            >
              {{ job.name.trim() }}
            </span>
            <span v-if="job.state === 'done'" class="shrink-0 font-mono text-[9px] text-faint">
              {{ job.images.length }} 张
            </span>
          </button>
          <div class="ml-auto flex shrink-0 items-center gap-1">
            <button
              v-if="job.state === 'queued' || job.state === 'running'"
              type="button"
              class="pb-icon-btn size-6"
              title="取消任务"
              @click="cancelJob(job)"
            >
              <Ban :size="11" />
            </button>
            <button
              v-if="TERMINAL_STATES.includes(job.state)"
              type="button"
              class="pb-icon-btn size-6 text-danger"
              title="删除任务及其生成结果（已采用的素材不受影响）"
              @click="deleteJob(job)"
            >
              <Trash2 :size="11" />
            </button>
          </div>
        </div>
        <p v-if="promptLine(job)" class="mt-1 truncate text-[10px] text-faint" :title="job.prompt">{{ promptLine(job) }}</p>

        <div v-if="job.state === 'running' && job.provider === 'comfyui'" class="mt-1.5 flex items-center gap-2">
          <progress
            class="h-1.5 min-w-0 flex-1"
            :value="Math.max(0, Math.min(100, Math.round(job.progress)))"
            max="100"
            aria-label="任务进度"
          />
          <span class="font-mono text-[9px] text-faint">{{ Math.round(job.progress) }}%</span>
          <span v-if="job.stage" class="max-w-32 truncate text-[9px] text-faint">{{ job.stage }}</span>
        </div>
        <div v-else-if="job.state === 'running' || job.state === 'queued'" class="mt-1.5 flex items-center gap-1.5 text-[10px] text-muted">
          <Sparkles :size="11" class="shrink-0 text-accent" />
          <span class="truncate">{{ job.stage || (job.state === 'queued' ? '排队中' : '生成中，等待服务端进度') }}</span>
        </div>

        <p
          v-if="job.error"
          role="alert"
          class="mt-1 text-[10px] leading-relaxed whitespace-pre-line text-danger"
        >
          {{ job.error }}
        </p>

        <slot name="expanded" :job="job" :expanded="job.state === 'done' && expandedJobId === job.id" />

        <div
          v-if="props.standalone && job.state === 'done' && (job.mapId || !job.mapId)"
          class="mt-2 flex flex-wrap items-center gap-2"
        >
          <button
            v-if="job.mapId"
            type="button"
            class="pb-btn h-7 px-2 py-0 text-[11px]"
            title="回到发起任务的地图或拼接分块"
            @click="openMap(job)"
          >
            <MapIcon :size="11" />
            返回地图
          </button>
          <button
            v-else
            type="button"
            class="pb-btn h-7 px-2 py-0 text-[11px]"
            title="在生成台查看并采用这个结果"
            @click="openGenerate()"
          >
            <Sparkles :size="11" />
            在生成台查看
          </button>
        </div>
      </article>
      <p v-if="visibleJobs.length === 0" class="px-2 py-6 text-center text-[11px] text-faint">
        这个分类里还没有任务。
      </p>
    </div>
  </div>
</template>
