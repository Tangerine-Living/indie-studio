<script setup lang="ts">
/**
 * 地图页的生成进度/结果浮层：不是全屏遮罩，而是贴着顶栏按钮的
 * 紧凑面板，不挡住地图画布，也不改变当前缩放与选择。
 * 列表复用 `GenerationJobList`，与生成台队列共用同一份逻辑。
 */
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import type { AIJob } from '../domain/types'
import { useAppStore } from '../stores/app'
import { modalStackSize } from '../lib/modalStack'
import GenerationJobList from './GenerationJobList.vue'

const props = withDefaults(defineProps<{ open: boolean; jobs?: AIJob[] }>(), { jobs: () => [] })
const emit = defineEmits<{ 'update:open': [boolean] }>()

const store = useAppStore()
const panel = ref<HTMLDivElement | null>(null)
let restoreFocus: HTMLElement | null = null

/** 地图页只关心地图任务；默认仍可传入完整列表。 */
const jobs = computed(() => props.jobs.length ? props.jobs : store.aiJobs)

function close() { emit('update:open', false) }

function onPointerDown(event: PointerEvent) {
  if (!props.open) return
  const target = event.target as Node | null
  if (panel.value?.contains(target)) return
  // 顶栏按钮自己负责切换；点到它时不要先关再开。
  if ((target as HTMLElement | null)?.closest?.('[data-progress-trigger]')) return
  close()
}
function onKeydown(event: KeyboardEvent) {
  if (!props.open || event.key !== 'Escape') return
  // 有更高层对话框时，Escape 归它。
  if (modalStackSize() > 0) return
  close()
}
watch(
  () => props.open,
  (open) => {
    if (typeof document === 'undefined') return
    if (open) {
      restoreFocus = document.activeElement as HTMLElement | null
      document.addEventListener('pointerdown', onPointerDown, true)
      document.addEventListener('keydown', onKeydown)
      // 浮层不是模态：仍把焦点移进面板，键盘用户能直接操作列表。
      void nextTick(() => panel.value?.focus())
    } else {
      document.removeEventListener('pointerdown', onPointerDown, true)
      document.removeEventListener('keydown', onKeydown)
      restoreFocus?.focus?.()
      restoreFocus = null
    }
  },
  { immediate: true },
)
onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', onPointerDown, true)
  document.removeEventListener('keydown', onKeydown)
})
</script>

<template>
  <div
    v-if="props.open"
    ref="panel"
    role="dialog"
    tabindex="-1"
    aria-label="地图生成进度与结果"
    class="fixed top-11 right-4 z-40 flex max-h-[min(70vh,560px)] w-[min(92vw,520px)] flex-col overflow-hidden rounded-xl border border-line bg-panel shadow-[0_18px_48px_rgba(0,0,0,0.5)]"
  >
    <div class="min-h-0 flex-1 overflow-y-auto p-1.5">
      <GenerationJobList :jobs="jobs" standalone title="任务" @navigate="close">
        <template #expanded="{ job, expanded }">
          <div
            v-if="expanded && job.state === 'done' && job.images.length"
            class="mt-2 flex flex-wrap gap-2 border-t border-line-soft pt-2"
          >
            <figure
              v-for="image in job.images"
              :key="image.index"
              class="w-24 overflow-hidden rounded-lg border border-line-soft"
            >
              <img
                :src="image.url"
                :alt="`${job.name || job.prompt} 结果 ${image.index + 1}`"
                class="pixelated aspect-square w-full object-contain"
                :style="{ imageRendering: 'pixelated' }"
              />
              <figcaption
                v-if="image.adoptedAssetId"
                class="border-t border-line-soft px-1 py-0.5 text-center text-[9px] text-faint"
              >
                已采用
              </figcaption>
            </figure>
          </div>
        </template>
      </GenerationJobList>
    </div>
  </div>
</template>
