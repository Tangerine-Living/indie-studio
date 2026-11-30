<script setup lang="ts">
/** 左侧边缘的竖向工具面板：默认按工具槽显示，可切换成平铺列表。 */
import { computed } from 'vue'
import { LayoutGrid, List } from 'lucide-vue-next'
import { TOOLS, TOOL_SLOTS } from '../editor/tools'
import type { ToolId } from '../editor/tools'

const props = defineProps<{ tool: ToolId; flat: boolean }>()

const emit = defineEmits<{
  setTool: [id: ToolId]
  toggleFlat: []
}>()

function meta(id: ToolId) {
  return TOOLS.find((item) => item.id === id) ?? TOOLS[0]
}

/** 右键在同一个槽内循环；当前工具不在槽里时从第一个开始。 */
function cycle(slotId: string): void {
  const slot = TOOL_SLOTS.find((item) => item.id === slotId)
  if (!slot || slot.tools.length < 2) return
  const tools = slot.tools as readonly ToolId[]
  const index = tools.indexOf(props.tool)
  emit('setTool', tools[(index + 1) % tools.length])
}

const slots = computed(() =>
  TOOL_SLOTS.map((slot) => {
    const current = slot.tools.find((id) => id === props.tool) ?? slot.tools[0]
    return { id: slot.id, tool: meta(current), count: slot.tools.length }
  }),
)
</script>

<template>
  <aside class="flex w-12 shrink-0 flex-col items-center gap-1 overflow-y-auto border-r border-line bg-panel/50 py-2">
    <template v-if="flat">
      <button
        v-for="item in TOOLS"
        :key="item.id"
        type="button"
        class="pb-icon-btn size-8"
        :class="tool === item.id ? 'pb-tool-active' : ''"
        :title="`${item.label} (${item.key})`"
        @click="emit('setTool', item.id)"
      >
        <component :is="item.icon" :size="15" />
      </button>
    </template>
    <template v-else>
      <button
        v-for="slot in slots"
        :key="slot.id"
        type="button"
        class="pb-icon-btn relative size-8"
        :class="tool === slot.tool.id ? 'pb-tool-active' : ''"
        :title="
          slot.count > 1
            ? `${slot.tool.label} (${slot.tool.key}) · 右键切换（${slot.count} 个工具）`
            : `${slot.tool.label} (${slot.tool.key})`
        "
        @click="emit('setTool', slot.tool.id)"
        @contextmenu.prevent="cycle(slot.id)"
      >
        <component :is="slot.tool.icon" :size="15" />
        <span
          v-if="slot.count > 1"
          class="absolute right-1 bottom-1 size-1 rounded-full bg-current opacity-55"
        />
      </button>
    </template>

    <button
      type="button"
      class="pb-icon-btn mt-auto size-8"
      :title="flat ? '切换为工具槽' : '切换为平铺工具列表'"
      @click="emit('toggleFlat')"
    >
      <component :is="flat ? LayoutGrid : List" :size="14" />
    </button>
  </aside>
</template>