<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { Asset } from '../domain/types'
import { platform } from '../platform'
import { useAppStore } from '../stores/app'
import { cutCell, detectCells, evenCells, packAtlas } from '../editor/slice'
import type { SliceGrid, SliceResult } from '../editor/slice'
import type { PixelImage } from '../editor/pixels'
import AppModal from './AppModal.vue'
import FieldBox from './FieldBox.vue'

type SheetPreset = '4dir' | '8dir' | 'fx'

const PRESETS: Record<SheetPreset, { label: string; columns: number; rows: number; fps: number }> = {
  '4dir': { label: '4 方向', columns: 4, rows: 1, fps: 8 },
  '8dir': { label: '8 方向', columns: 4, rows: 2, fps: 8 },
  fx: { label: '特效序列', columns: 4, rows: 1, fps: 12 },
}

const props = defineProps<{ open: boolean; asset: Asset | null; source: PixelImage | null }>()
const emit = defineEmits<{
  'update:open': [boolean]
  applied: [result: SliceResult]
}>()

const store = useAppStore()

type SliceMode = 'sheet' | 'tileset'

const mode = ref<SliceMode>('sheet')
const preset = ref<SheetPreset>('4dir')
const targetTileSize = ref(32)
const columns = ref(4)
const rows = ref(1)
const margin = ref(0)
const gutter = ref(0)
const inset = ref(0)
const frameSize = ref(32)
const fps = ref(8)
const error = ref('')

const previewUrl = ref('')
const previewBox = ref<HTMLElement | null>(null)
const previewSize = ref({ w: 0, h: 0 })
const naturalSize = ref({ w: 0, h: 0 })

/** 按检测到的单元格切割，而不是用均分公式。 */
const auto = ref(false)
const detected = ref<SliceGrid | null>(null)
const detecting = ref(false)
const detectError = ref('')

const sourceLabel = computed(() => props.asset?.name ?? '')

function applyPreset(next: SheetPreset) {
  const spec = PRESETS[next]
  preset.value = next
  columns.value = spec.columns
  rows.value = spec.rows
  fps.value = spec.fps
  // 选择布局后，切割不再由检测到的单元格决定。
  auto.value = false
}

function syncPreview(event: Event) {
  const img = event.target as HTMLImageElement
  const box = previewBox.value
  if (!img.naturalWidth || !img.naturalHeight || !box) return
  naturalSize.value = { w: img.naturalWidth, h: img.naturalHeight }
  const maxW = Math.max(1, box.clientWidth - 24)
  const maxH = Math.max(1, box.clientHeight - 24)
  const scale = Math.min(maxW / img.naturalWidth, maxH / img.naturalHeight, 1)
  previewSize.value = {
    w: Math.max(1, Math.round(img.naturalWidth * scale)),
    h: Math.max(1, Math.round(img.naturalHeight * scale)),
  }
}

const gridStyle = computed(() => {
  const width = naturalSize.value.w || previewSize.value.w || 1
  const height = naturalSize.value.h || previewSize.value.h || 1
  const marginPx = Math.max(0, Math.min(512, Math.trunc(Number(margin.value) || 0)))
  const gutterPx = Math.max(0, Math.min(256, Math.trunc(Number(gutter.value) || 0)))
  const availableW = Math.max(1, width - 2 * marginPx - (columns.value - 1) * gutterPx)
  const availableH = Math.max(1, height - 2 * marginPx - (rows.value - 1) * gutterPx)
  return {
    backgroundImage:
      'linear-gradient(to right, rgba(242,184,75,0.9) 2px, transparent 2px), linear-gradient(to bottom, rgba(242,184,75,0.9) 2px, transparent 2px)',
    backgroundSize: `${((availableW / columns.value + gutterPx) / width) * 100}% ${((availableH / rows.value + gutterPx) / height) * 100}%`,
    backgroundPosition: `${(marginPx / width) * 100}% ${(marginPx / height) * 100}%`,
    boxShadow: 'inset 0 0 0 2px rgba(242,184,75,0.75)',
  }
})

const detectedCells = computed(() => (auto.value && detected.value ? detected.value.cells : []))

/** 把检测到的单元格转换为预览叠加层使用的内联百分比。 */
function cellStyle(cell: { x: number; y: number; w: number; h: number }) {
  const width = naturalSize.value.w || 1
  const height = naturalSize.value.h || 1
  const pct = (value: number, total: number) => `${(value / total) * 100}%`
  return { left: pct(cell.x, width), top: pct(cell.y, height), width: pct(cell.w, width), height: pct(cell.h, height) }
}

/**
 * 检测基于我们即将切割的画布，而不是已保存的图像：
 * 两者可能不同，而来自错误图像的单元格会把像素清空。
 */
function detectGrid() {
  const source = props.source
  if (!source || detecting.value) return
  detecting.value = true
  detectError.value = ''
  try {
    const grid = detectCells(source)
    if (!grid || grid.columns < 1 || grid.rows < 1 || grid.cells.length === 0) {
      if (mode.value === 'tileset') {
        fillTilesetGrid()
        detectError.value = '没有找到可切的留白网格，已按瓦片尺寸均分，可手动调整列行'
      } else {
        detectError.value = '没有找到格子，请手动填写列、行与间距'
      }
      return
    }
    // 一张密集且完全不透明的图像（比如已完成的地图）在每
    // 一行每列都有内容，因此背景检测会把整张图当作一个巨型单元格。这不是
    // 图集网格：保留对话框已填入的均分结果。
    if (grid.columns * grid.rows === 1 && source.width >= 64 && source.height >= 64) {
      detected.value = null
      auto.value = false
      detectError.value = '这张图是满幅画面，没有可切的留白；已按瓦片尺寸均分，可手动改列行'
      return
    }
    detected.value = grid
    auto.value = true
    columns.value = grid.columns
    rows.value = grid.rows
    margin.value = grid.margin
    gutter.value = grid.gutter
    inset.value = grid.inset
  } finally {
    detecting.value = false
  }
}

watch(
  () => [props.open, props.asset] as const,
  async ([open, asset]) => {
    if (!open || !asset) {
      previewUrl.value = ''
      previewSize.value = { w: 0, h: 0 }
      return
    }
    mode.value = asset.type === 'tile' ? 'tileset' : 'sheet'
    if (mode.value === 'tileset') {
      columns.value = 4
      rows.value = 4
    } else {
      applyPreset('4dir')
    }
    margin.value = 0
    gutter.value = 0
    inset.value = 0
    auto.value = false
    detected.value = null
    detectError.value = ''
    error.value = ''
    const tile = store.session?.project.settings.tileSize
    frameSize.value = tile && tile >= 8 && tile <= 128 ? tile : 32
    targetTileSize.value = tile && [16, 24, 32, 48].includes(tile) ? tile : 32
    if (mode.value === 'tileset' && props.source) {
      // 地图尺寸的图像不是 4×4：用真实网格填充对话框。
      const size = targetTileSize.value
      columns.value = Math.max(1, Math.floor(props.source.width / size))
      rows.value = Math.max(1, Math.floor(props.source.height / size))
    }
    previewSize.value = { w: 0, h: 0 }
    naturalSize.value = { w: 0, h: 0 }
    previewUrl.value = asset.currentVersion
      ? await platform.assetURL(asset.id, `versions/${asset.currentVersion}/output.png`)
      : ''
  },
  { immediate: true },
)

function fillTilesetGrid() {
  const source = props.source
  if (!source) {
    columns.value = 4
    rows.value = 4
    return
  }
  const size = Math.max(1, Math.trunc(targetTileSize.value))
  columns.value = Math.max(1, Math.floor(source.width / size))
  rows.value = Math.max(1, Math.floor(source.height / size))
}

// 除非用户正在切割检测到的单元格，否则更改图块尺寸会重新排布网格。
watch(targetTileSize, () => {
  if (mode.value !== 'tileset' || auto.value) return
  fillTilesetGrid()
})

function apply() {
  const source = props.source
  if (!source) {
    error.value = '先在像素编辑器里打开这张素材'
    return
  }
  const raw =
    auto.value && detected.value
      ? detected.value.cells
      : evenCells(
          source.width,
          source.height,
          Math.max(1, Math.trunc(columns.value)),
          Math.max(1, Math.trunc(rows.value)),
          Math.max(0, Math.trunc(Number(margin.value) || 0)),
          Math.max(0, Math.trunc(Number(gutter.value) || 0)),
        )
  // 绝不在画布之外切割：陈旧的网格否则会产出空
  // 帧，看起来像成功但实际上空白的切片。
  const cellList = raw.filter(
    (cell) => cell.x < source.width && cell.y < source.height && cell.w > 1 && cell.h > 1,
  )
  if (cellList.length === 0) {
    error.value = '边距或间距过大，切不出有效格子'
    return
  }
  const maxCells = mode.value === 'tileset' ? 4096 : 64
  if (cellList.length > maxCells) {
    error.value =
      mode.value === 'tileset' ? '一张图集最多 4096 格，请调大瓦片尺寸' : '一张精灵表最多 64 帧'
    return
  }
  const insetPx = Math.max(0, Math.trunc(Number(inset.value) || 0))
  const size =
    mode.value === 'tileset'
      ? [16, 24, 32, 48].includes(Math.trunc(targetTileSize.value))
        ? Math.trunc(targetTileSize.value)
        : 32
      : Math.max(8, Math.min(512, Math.trunc(frameSize.value) || 32))
  const frames = cellList.map((cell) => cutCell(source, cell, insetPx, size))
  const result: SliceResult =
    mode.value === 'tileset'
      ? {
          kind: 'tileset',
          frames: [packAtlas(frames, Math.max(1, Math.trunc(columns.value)), size)],
          columns: 1,
          rows: 1,
          fps: 1,
        }
      : {
          kind: 'sheet',
          frames,
          columns: Math.max(1, Math.trunc(columns.value)),
          rows: Math.max(1, Math.trunc(rows.value)),
          fps: Math.max(1, Math.min(60, Math.trunc(fps.value) || 8)),
        }
  emit('applied', result)
  emit('update:open', false)
}

function close(open: boolean) {
  emit('update:open', open)
}
</script>

<template>
  <AppModal
    :open="open"
    :title="mode === 'tileset' ? '切成瓦片图集' : '切成精灵表'"
    :description="sourceLabel
      ? `在像素编辑器里切分「${sourceLabel}」，保存版本后才写入素材。`
      : ''"
    @update:open="close"
  >
    <div class="space-y-3">
      <div class="grid grid-cols-2 gap-1 rounded-lg border border-line bg-panel-2/40 p-1">
        <button
          type="button"
          class="rounded-md px-2 py-1.5 text-[11px] transition-colors"
          :class="mode === 'sheet' ? 'bg-panel-3 text-ink' : 'text-muted hover:text-ink'"
          @click="mode = 'sheet'; applyPreset('4dir')"
        >
          动画精灵表
        </button>
        <button
          type="button"
          class="rounded-md px-2 py-1.5 text-[11px] transition-colors"
          :class="mode === 'tileset' ? 'bg-panel-3 text-ink' : 'text-muted hover:text-ink'"
          @click="mode = 'tileset'; fillTilesetGrid()"
        >
          瓦片图集
        </button>
      </div>
      <div v-if="previewUrl" class="relative flex max-h-64 items-center justify-center rounded-lg border border-line bg-canvas/60 p-3">
        <div
          ref="previewBox"
          class="relative"
          :style="previewSize.w > 0 ? { width: `${previewSize.w}px`, height: `${previewSize.h}px` } : {}"
        >
          <img
            :src="previewUrl"
            alt=""
            class="pixelated block max-h-60 max-w-full"
            :style="{ imageRendering: 'pixelated' }"
            @load="syncPreview"
          />
          <div
            v-if="previewSize.w > 0 && detectedCells.length === 0"
            class="pointer-events-none absolute inset-0"
            :style="gridStyle"
          />
          <div
            v-for="(cell, index) in detectedCells"
            :key="index"
            class="pointer-events-none absolute border border-accent/80"
            :style="cellStyle(cell)"
          />
        </div>
        <span v-if="previewSize.w > 0" class="pb-chip absolute top-2 right-2 font-mono text-[10px]">
          {{ columns }} × {{ rows }} 网格
        </span>
      </div>

      <div v-if="mode === 'sheet'" class="grid grid-cols-3 gap-1">
        <button
          v-for="(spec, key) in PRESETS"
          :key="key"
          type="button"
          class="flex items-center justify-center gap-1 rounded-md border px-2 py-1.5 text-[11px] transition-colors"
          :class="preset === key ? 'border-accent/60 bg-accent/15 text-ink' : 'border-line text-muted hover:text-ink'"
          @click="applyPreset(key as SheetPreset)"
        >
          {{ spec.label }}
        </button>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <button
          type="button"
          class="pb-btn h-7 px-2 py-0 text-[11px]"
          :disabled="detecting || !asset"
          @click="detectGrid()"
        >
          {{ detecting ? '检测中…' : '自动检测格子' }}
        </button>
        <span v-if="detected && auto" class="text-[10px] text-faint">
          {{ detected.columns }} × {{ detected.rows }} 格 · 每格
          {{ detected.cellWidth }}×{{ detected.cellHeight }} · 间距 {{ detected.gutter }}
        </span>
        <label v-if="detected" class="ml-auto flex items-center gap-1.5 text-[10px] text-muted">
          <input v-model="auto" type="checkbox" class="size-3.5 accent-[var(--color-accent)]" />
          按检测到的格子
        </label>
        <span v-if="detectError" class="text-[10px] text-amber">{{ detectError }}</span>
      </div>

      <div class="grid grid-cols-2 gap-2 sm:grid-cols-4">
        <template v-if="!auto">
          <FieldBox label="列"><input v-model.number="columns" type="number" min="1" max="16" class="pb-input h-8 font-mono text-xs" /></FieldBox>
          <FieldBox label="行"><input v-model.number="rows" type="number" min="1" max="16" class="pb-input h-8 font-mono text-xs" /></FieldBox>
          <FieldBox label="外边距"><input v-model.number="margin" type="number" min="0" max="512" class="pb-input h-8 font-mono text-xs" /></FieldBox>
          <FieldBox label="格间距"><input v-model.number="gutter" type="number" min="0" max="256" class="pb-input h-8 font-mono text-xs" /></FieldBox>
        </template>
        <FieldBox label="格内缩" hint="每格向内裁掉边框/格线">
          <input v-model.number="inset" type="number" min="0" max="64" class="pb-input h-8 font-mono text-xs" />
        </FieldBox>
        <FieldBox v-if="mode === 'sheet'" label="帧尺寸">
          <input v-model.number="frameSize" type="number" min="8" max="512" class="pb-input h-8 font-mono text-xs" />
        </FieldBox>
        <FieldBox v-if="mode === 'sheet'" label="FPS">
          <input v-model.number="fps" type="number" min="1" max="60" class="pb-input h-8 font-mono text-xs" />
        </FieldBox>
        <FieldBox v-if="mode === 'tileset'" label="目标瓦片尺寸">
          <select v-model.number="targetTileSize" class="pb-input h-8 text-xs">
            <option :value="16">16 px</option>
            <option :value="24">24 px</option>
            <option :value="32">32 px</option>
            <option :value="48">48 px</option>
          </select>
        </FieldBox>
      </div>

      <p v-if="error" class="text-[11px] text-amber">{{ error }}</p>
    </div>

    <template #footer>
      <button type="button" class="pb-btn" @click="close(false)">取消</button>
      <button type="button" class="pb-btn pb-btn-primary" :disabled="!source" @click="apply()">
        {{ mode === 'tileset' ? '切分为图集' : '切分为动画' }}
      </button>
    </template>
  </AppModal>
</template>
