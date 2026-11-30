<script setup lang="ts">
/** 前景/背景双色，以及项目的色板。 */
import { ArrowLeftRight } from 'lucide-vue-next'
import ColorField from './ColorField.vue'

defineProps<{
  color: string
  secondaryColor: string
  paletteColors: string[]
}>()

const emit = defineEmits<{
  'update:color': [value: string]
  'update:secondary': [value: string]
  swap: []
  pick: []
}>()
</script>

<template>
  <section>
    <div class="flex items-center justify-between">
      <div class="pb-label">颜色</div>
      <span class="text-[9px] text-faint">左键前景 · 右键背景</span>
    </div>
    <div class="mt-1.5 grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-end gap-1.5">
      <div class="min-w-0">
        <div class="mb-0.5 text-[9px] text-faint">前景</div>
        <ColorField
          :model-value="color"
          title="前景色（左键绘制）"
          compact
          pickable
          @update:model-value="emit('update:color', $event)"
          @pick="emit('pick')"
        />
      </div>
      <button
        type="button"
        class="pb-icon-btn mb-0.5 size-6"
        title="交换前景/背景色 (X)"
        @click="emit('swap')"
      >
        <ArrowLeftRight :size="12" />
      </button>
      <div class="min-w-0">
        <div class="mb-0.5 text-[9px] text-faint">背景</div>
        <ColorField
          :model-value="secondaryColor"
          title="背景色（右键绘制；吸管右键取色）"
          compact
          @update:model-value="emit('update:secondary', $event)"
        />
      </div>
    </div>
    <div v-if="paletteColors.length > 0" class="mt-2 flex flex-wrap gap-1">
      <button
        v-for="swatch in paletteColors"
        :key="swatch"
        type="button"
        class="size-5 rounded border border-black/40 transition-transform hover:scale-110"
        :class="
          color.toLowerCase() === swatch.toLowerCase()
            ? 'ring-1 ring-accent ring-offset-1 ring-offset-panel'
            : secondaryColor.toLowerCase() === swatch.toLowerCase()
              ? 'ring-1 ring-white/70 ring-offset-1 ring-offset-panel'
              : ''
        "
        :style="{ background: swatch }"
        :title="`${swatch} · 左键设为前景，右键设为背景`"
        @click="emit('update:color', swatch)"
        @contextmenu.prevent="emit('update:secondary', swatch)"
      />
    </div>
  </section>
</template>