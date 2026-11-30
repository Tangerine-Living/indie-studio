<script setup lang="ts">
/** 背景去除：颜色、容差、整图模式与执行。 */
import { X } from 'lucide-vue-next'
import ColorField from './ColorField.vue'

defineProps<{
  matteColor: string
  matteTolerance: number
  matteGlobal: boolean
  pickingMatte: boolean
}>()

const emit = defineEmits<{
  'update:matteColor': [value: string]
  'update:matteTolerance': [value: number]
  'update:matteGlobal': [value: boolean]
  autoPick: []
  startPick: []
  applyMatte: []
}>()
</script>

<template>
  <section class="relative">
    <div class="pb-label flex items-center gap-1.5">
      <span class="shrink-0">抠图</span>
      <span class="ml-auto min-w-0" @click.stop>
        <ColorField
          v-if="matteColor"
          :model-value="matteColor"
          title="背景色"
          compact
          pickable
          @update:model-value="emit('update:matteColor', $event)"
          @pick="emit('startPick')"
        />
        <span v-else class="text-[10px] font-normal text-faint">未取色</span>
      </span>
      <button
        v-if="matteColor"
        type="button"
        class="absolute -top-2 -right-2 z-10 flex size-[18px] items-center justify-center rounded-full border border-line bg-panel-3 text-muted shadow-sm transition-colors hover:border-accent/50 hover:bg-panel-2 hover:text-ink"
        title="清除背景色"
        aria-label="清除背景色"
        @click.prevent.stop="emit('update:matteColor', '')"
      >
        <X :size="10" />
      </button>
    </div>
    <div class="mt-1.5 flex items-center gap-1.5">
      <button
        type="button"
        class="pb-btn h-6 px-2 py-0 text-[10px]"
        title="取画布边缘的颜色作为背景色"
        @click="emit('autoPick')"
      >
        自动识别边缘
      </button>
      <button
        type="button"
        class="pb-btn h-6 px-2 py-0 text-[10px]"
        :class="pickingMatte ? 'border-accent text-accent' : ''"
        title="开启后点画布上的颜色即可加入背景色"
        @click="emit('startPick')"
      >
        {{ pickingMatte ? '点画布取色…' : '吸管取色' }}
      </button>
    </div>
    <div class="mt-1.5 flex items-center gap-2">
      <span class="text-[10px] text-faint">容差</span>
      <input
        :value="matteTolerance"
        type="range"
        min="0"
        max="96"
        class="h-1 flex-1 cursor-pointer accent-[#6ec6e8]"
        title="颜色差多少还算同一个颜色"
        @input="emit('update:matteTolerance', Number(($event.target as HTMLInputElement).value))"
      />
      <span class="w-6 text-right font-mono text-[10px] text-ink">{{ matteTolerance }}</span>
    </div>
    <div class="mt-1 grid grid-cols-2 gap-1">
      <button
        type="button"
        class="flex h-6 items-center justify-between gap-1 rounded border px-1.5 text-[10px]"
        :class="
          matteGlobal
            ? 'border-accent/50 bg-accent/10 text-accent'
            : 'border-line bg-panel-2/40 text-muted hover:text-ink'
        "
        title="开启后整张图里该颜色全部去掉（适合格线、白边）；关闭只去掉与画布边缘连通的背景"
        @click="emit('update:matteGlobal', !matteGlobal)"
      >
        <span class="truncate">全图同色</span>
        <span class="shrink-0 font-mono">{{ matteGlobal ? '开' : '关' }}</span>
      </button>
      <button
        type="button"
        class="pb-btn h-6 justify-center px-1.5 py-0 text-[10px]"
        @click="emit('applyMatte')"
      >
        去掉这些颜色
      </button>
    </div>
  </section>
</template>
