<script setup lang="ts">
/**
 * 风格模板卡片网格。设置页与生成台共用，保证同一套模板在两处的
 * 名称、摘要与色数标记完全一致。
 */
import { ASSET_STYLES, type AssetStyleTemplate } from '../lib/assetStyles'

const props = withDefaults(defineProps<{ activeId?: string | null; columns?: 2 | 3 }>(), {
  activeId: null,
  columns: 3,
})

const emit = defineEmits<{
  (e: 'pick', template: AssetStyleTemplate): void
  /** 再次点击已在使用的模板：取消这条风格。 */
  (e: 'clear'): void
}>()

function choose(template: AssetStyleTemplate) {
  if (props.activeId === template.id) emit('clear')
  else emit('pick', template)
}

/** 卡片上的描边短标签。 */
function outlineShort(key: string): string {
  if (key === 'none') return '无描边'
  if (key === '1px-colored') return '同色描边'
  return '1px 描边'
}
</script>

<template>
  <div class="grid gap-2" :class="columns === 2 ? 'sm:grid-cols-2' : 'sm:grid-cols-2 xl:grid-cols-3'">
    <button
      v-for="template in ASSET_STYLES"
      :key="template.id"
      type="button"
      class="rounded-lg border p-2.5 text-left transition"
      :class="
        activeId === template.id
          ? 'border-accent/60 bg-accent/10'
          : 'border-line bg-panel/60 hover:border-accent/50 hover:bg-panel-2'
      "
      :title="
        activeId === template.id
          ? '再次点击取消这条风格，不再自动追加风格约束'
          : `${template.traits.join('；')}。${template.tips}`
      "
      @click="choose(template)"
    >
      <div class="flex items-baseline justify-between gap-2">
        <span class="text-xs font-medium text-ink">{{ template.name }}</span>
        <span
          v-if="activeId === template.id"
          class="shrink-0 rounded bg-accent/20 px-1 text-[9px] text-accent"
        >
          当前
        </span>
        <span v-else class="shrink-0 font-mono text-[9px] tracking-wide text-faint">
          {{ template.en }}
        </span>
      </div>
      <p class="mt-1 text-[10px] leading-4 text-muted">{{ template.summary }}</p>
      <div class="mt-1.5 flex flex-wrap items-center gap-1 font-mono text-[9px] text-faint">
        <span class="rounded border border-line px-1 py-px">{{ template.guide.maxColors }} 色</span>
        <span class="rounded border border-line px-1 py-px">{{ outlineShort(template.guide.outline) }}</span>
      </div>
    </button>
  </div>
</template>