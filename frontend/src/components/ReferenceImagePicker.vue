<script setup lang="ts">
import { ImagePlus, Loader2, Upload, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, ref } from 'vue'
import { platform } from '../platform'
import { useAppStore } from '../stores/app'
import { referenceFromFile, referenceFromURL, type ReferenceImage } from '../lib/referenceImage'

const props = defineProps<{ modelValue: ReferenceImage | null; disabled?: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: ReferenceImage | null]; busy: [value: boolean] }>()
const store = useAppStore()
const fileInput = ref<HTMLInputElement | null>(null)
const assetId = ref('')
const busy = ref(false)
const error = ref('')
const assets = computed(() => store.assets.filter((asset) => asset.currentVersion || asset.source.kind !== 'blank'))
/** 参考图不重绘，也不缩到输出尺寸，按原比例显示即可。 */
const previewStyle = computed(() => {
  const source = props.modelValue
  if (!source) return {}
  return { aspectRatio: `${source.width} / ${source.height}`, maxWidth: `${Math.min(192, 192 * source.width / source.height)}px` }
})
let revision = 0

async function choose(load: () => Promise<ReferenceImage>) {
  const current = ++revision
  busy.value = true
  error.value = ''
  emit('busy', true)
  try {
    const reference = await load()
    if (current === revision) emit('update:modelValue', reference)
  } catch (cause) {
    if (current === revision) error.value = cause instanceof Error ? cause.message : '无法读取参考图'
  } finally {
    if (current === revision) {
      busy.value = false
      emit('busy', false)
    }
  }
}

async function upload(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (file) await choose(() => referenceFromFile(file))
}

async function selectAsset() {
  const asset = assets.value.find((item) => item.id === assetId.value)
  assetId.value = ''
  if (!asset) return
  await choose(async () => {
    const url = asset.currentVersion
      ? await platform.assetURL(asset.id, `versions/${asset.currentVersion}/output.png`)
      : (await platform.assetSource(asset.id)).url
    return referenceFromURL(url, asset.name)
  })
}

function remove() {
  revision++
  busy.value = false
  emit('busy', false)
  emit('update:modelValue', null)
  error.value = ''
}

onBeforeUnmount(() => { revision++; emit('busy', false) })
</script>

<template>
  <div class="space-y-2" data-testid="reference-picker">
    <div class="flex items-center justify-between gap-2">
      <span class="pb-label">参考图</span>
      <button
        v-if="modelValue"
        type="button"
        class="pb-icon-btn size-6"
        aria-label="移除参考图"
        title="移除参考图，回到纯文字生成"
        :disabled="disabled || busy"
        @click="remove"
      >
        <X :size="12" />
      </button>
      <span v-else class="text-[10px] text-faint">可选</span>
    </div>
    <div v-if="modelValue" class="mx-auto overflow-hidden rounded-md border border-line-soft bg-panel-2" :style="{ maxWidth: previewStyle.maxWidth }">
      <div class="relative w-full" :style="{ aspectRatio: previewStyle.aspectRatio }" title="只作风格与主体参考，不会作为底图重绘">
        <img :src="modelValue.dataURL" :alt="modelValue.name" class="absolute inset-0 h-full w-full object-contain [image-rendering:pixelated]" />
      </div>
      <div class="flex items-center justify-between gap-2 border-t border-line-soft px-2 py-1.5 text-[10px] text-faint">
        <span class="min-w-0 truncate" :title="modelValue.name">{{ modelValue.name }}</span>
        <span class="shrink-0 font-mono">{{ modelValue.width }}×{{ modelValue.height }}</span>
      </div>
    </div>
    <div class="flex gap-2">
      <button type="button" class="pb-btn h-8 shrink-0 px-2 text-xs" :disabled="disabled || busy" title="上传 PNG / JPEG 作为风格参考" @click="fileInput?.click()">
        <Loader2 v-if="busy" :size="13" class="animate-spin" />
        <Upload v-else :size="13" />
        {{ modelValue ? '替换图片' : '上传图片' }}
      </button>
      <select v-model="assetId" aria-label="从素材库选择参考图" class="pb-input h-8 min-w-0 flex-1 py-1 text-xs" :disabled="disabled || busy || !assets.length" @change="selectAsset">
        <option value="">从素材库选择</option>
        <option v-for="asset in assets" :key="asset.id" :value="asset.id">{{ asset.name }}</option>
      </select>
    </div>
    <input ref="fileInput" type="file" class="hidden" accept="image/png,image/jpeg" aria-label="上传参考图" :disabled="disabled || busy" @change="upload" />
    <div v-if="!modelValue && !busy && !error" class="flex items-center justify-center rounded-md border border-dashed border-line-soft py-5 text-faint" title="上传 PNG / JPEG，或选择素材的当前版本；只在确认提交后发送给生成服务">
      <ImagePlus :size="23" :stroke-width="1.3" />
    </div>
    <p v-if="error" role="alert" class="text-[11px] leading-4 text-danger">{{ error }}</p>
  </div>
</template>
