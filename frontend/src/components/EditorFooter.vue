<script setup lang="ts">
/** 底部提示行：光标位置、当前工具与按键说明。 */
defineProps<{
  hover: { x: number; y: number } | null
  tool: string
  zoom: number
  width: number
  height: number
}>()
</script>

<template>
  <footer class="pb-editor-status">
    <span>{{ hover ? `x ${hover.x}  y ${hover.y}` : '—' }}</span>
    <span>{{ tool }}</span>
    <span class="ml-auto">{{ width }}×{{ height }} · {{ Math.round(zoom * 100) }}%</span>
    <span>
      Ctrl+S 保存 · Ctrl+Z/Shift+Z 撤销重做 · Ctrl+A/D 选区 · Ctrl+C/X/V · 空格拖动平移 ·
      F 适应窗口 · 右键用背景色 · 单键可在快捷键面板重绑
    </span>
  </footer>
</template>
