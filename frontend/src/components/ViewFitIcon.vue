<script setup lang="ts">
/**
 * “适应窗口”的统一图标：外框是窗口，内框是刚好装下的内容。
 * 地图悬浮条、像素编辑器顶栏和图库放大视图共用它，避免各处
 * 用不同的隐喻（文字、扫描角标、放大箭头）表达同一动作。
 */
withDefaults(defineProps<{ size?: number }>(), { size: 14 })
</script>

<template>
  <svg
    :width="size"
    :height="size"
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    stroke-width="2"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
  >
    <rect x="2.5" y="4.5" width="19" height="15" rx="2.5" />
    <rect x="7.5" y="8" width="9" height="8" rx="1" />
  </svg>
</template>