<script setup lang="ts">
/** 填充容差、连续模式，以及精确换色（替换）。 */
import ColorField from './ColorField.vue'

defineProps<{
  color: string
  recolorFrom: string
  fillTool: boolean
  fillTolerance: number
  fillContiguous: boolean
}>()

const emit = defineEmits<{
  'update:recolor': [value: string]
  tolerance: [event: Event]
  toggleContiguous: []
  applyRecolor: []
  pick: []
}>()
</script>

<template>
  <section>
    <div class="pb-label">填充与替换</div>
    <div v-if="fillTool" class="mt-1.5 flex items-center gap-2">
      <span class="text-[10px] text-faint">容差</span>
      <input
        type="range"
        min="0"
        max="255"
        :value="fillTolerance"
        class="h-1 flex-1 cursor-pointer accent-[#6ec6e8]"
        title="油漆桶与魔棒的颜色容差"
        @input="emit('tolerance', $event)"
      />
      <span class="w-7 text-right font-mono text-[10px] text-ink">{{ fillTolerance }}</span>
    </div>
    <button
      v-if="fillTool"
      type="button"
      class="mt-1 flex h-6 w-full items-center justify-between rounded border px-2 text-[10px]"
      :class="
        fillContiguous
          ? 'border-accent/50 bg-accent/10 text-accent'
          : 'border-line bg-panel-2/40 text-muted hover:text-ink'
      "
      title="关闭后填充整张图（或选区内）所有同色像素"
      @click="emit('toggleContiguous')"
    >
      <span>邻近填充</span>
      <span class="font-mono">{{ fillContiguous ? '开' : '关' }}</span>
    </button>
    <div class="mt-1.5 flex items-center gap-1.5">
      <ColorField
        :model-value="recolorFrom"
        title="要被替换的原色"
        compact
        pickable
        @update:model-value="emit('update:recolor', $event)"
        @pick="emit('pick')"
      />
      <span class="text-[10px] text-faint">→</span>
      <span
        class="size-5 rounded border border-black/40"
        :style="{ background: color }"
        :title="`替换为 ${color}`"
      />
      <button
        type="button"
        class="pb-btn ml-auto h-6 px-2 py-0 text-[10px]"
        title="把当前图层（或选区）里等于原色的像素换成当前颜色"
        @click="emit('applyRecolor')"
      >
        替换
      </button>
    </div>
    <p class="mt-1 text-[10px] leading-relaxed text-faint">精确匹配，有选区时只改选区内。</p>
  </section>
</template>
