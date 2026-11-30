<script setup lang="ts">
/** 选区操作，传送到工作区顶栏旁边。 */
defineProps<{
  selectionSummary: string
  canDeselect: boolean
  canInvert: boolean
  canCutCopyDelete: boolean
  canPaste: boolean
}>()

const emit = defineEmits<{
  selectAll: []
  deselect: []
  invert: []
  cut: []
  copy: []
  paste: []
  delete: []
}>()
</script>

<template>
  <Teleport to="#context-actions">
    <span class="pb-label shrink-0">选区</span>
    <span class="shrink-0 font-mono text-[10px] text-faint">{{ selectionSummary }}</span>
    <div class="flex min-w-0 items-center gap-1 overflow-hidden">
      <button type="button" class="pb-btn h-6 px-1.5 py-0 text-[10px]" title="全选 (Ctrl+A)" @click="emit('selectAll')">
        全选
      </button>
      <button
        type="button"
        class="pb-btn h-6 px-1.5 py-0 text-[10px]"
        :disabled="!canDeselect"
        title="取消选区 (Ctrl+D)"
        @click="emit('deselect')"
      >
        取消
      </button>
      <button
        type="button"
        class="pb-btn h-6 px-1.5 py-0 text-[10px]"
        :disabled="!canInvert"
        title="反选"
        @click="emit('invert')"
      >
        反选
      </button>
      <button
        type="button"
        class="pb-btn h-6 px-1.5 py-0 text-[10px]"
        :disabled="!canCutCopyDelete"
        title="剪切 (Ctrl+X)"
        @click="emit('cut')"
      >
        剪切
      </button>
      <button
        type="button"
        class="pb-btn h-6 px-1.5 py-0 text-[10px]"
        :disabled="!canCutCopyDelete"
        title="复制 (Ctrl+C)"
        @click="emit('copy')"
      >
        复制
      </button>
      <button
        type="button"
        class="pb-btn h-6 px-1.5 py-0 text-[10px]"
        :disabled="!canPaste"
        title="粘贴 (Ctrl+V)；系统图片可直接 Ctrl+V 粘贴"
        @click="emit('paste')"
      >
        粘贴
      </button>
      <button
        type="button"
        class="pb-btn h-6 px-1.5 py-0 text-[10px]"
        :disabled="!canCutCopyDelete"
        title="清除选区内容 (Delete)"
        @click="emit('delete')"
      >
        清除
      </button>
    </div>
  </Teleport>
</template>
