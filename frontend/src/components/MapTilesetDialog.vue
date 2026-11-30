<script setup lang="ts">
/**
 * 从素材库为地图选择图集，或从磁盘导入一个；图集是网格与地图
 * 的图块素材，其网格需与地图的图块尺寸一致，
 * 因此对话框会先显示每个素材添加后会变成什么——一张原始的
 * 1024px 图集否则会变成上千个四分之一图块，
 * 看起来破碎，所以这类行会带着原因被拒绝。
 */
import { computed, ref } from 'vue'
import { ImagePlus, LayoutGrid, List, X } from 'lucide-vue-next'
import type { Asset } from '../domain/types'
import { tilesetFromAsset } from '../maps/model'
import AppModal from './AppModal.vue'
import AssetThumb from './AssetThumb.vue'

const props = defineProps<{
  open: boolean
  assets: Asset[]
  tilesets: Array<{ id: string; assetId: string; columns: number; tileCount: number; sideTile?: number }>
  tileSize: number
  orientation?: 'orthogonal' | 'isometric'
}>()

const emit = defineEmits<{
  'update:open': [boolean]
  pick: [assetId: string]
  remove: [index: number]
  'side-tile': [index: number, sideTile: number | null]
  import: []
}>()

const isometric = computed(() => props.orientation === 'isometric')

const linkedIds = computed(() => props.tilesets.map((set) => set.assetId))
const current = computed(() =>
  props.tilesets.map((set, index) => {
    const asset = props.assets.find((item) => item.id === set.assetId)
    return { set, index, asset, name: asset?.name ?? `图集 ${index + 1}` }
  }),
)

const view = ref<'grid' | 'list'>('grid')

/** 地图模型把单个图集限制在 4096 个单元格。 */
const MAX_TILES = 4096
/** 超过这么多单元格，源素材很可能是整张图集，因此会给出提示。 */
const DENSE_TILES = 512

const rows = computed(() =>
  props.assets
    .filter((asset) => asset.type === 'tile' && !linkedIds.value.includes(asset.id))
    .map((asset) => {
      const cellW = isometric.value ? props.tileSize * 2 : props.tileSize
      const columns = Math.floor(asset.dimensions.w / cellW)
      const rowsCount = Math.floor(asset.dimensions.h / props.tileSize)
      const count = columns * rowsCount
      const leftover =
        asset.dimensions.w % cellW !== 0 || asset.dimensions.h % props.tileSize !== 0
      const set = tilesetFromAsset(asset, props.tileSize, isometric.value ? 'isometric' : 'orthogonal')
      return {
        asset,
        set,
        columns,
        rows: rowsCount,
        count,
        leftover,
        tooBig: count > MAX_TILES,
        dense: count > DENSE_TILES && count <= MAX_TILES,
        blocked: !set || count > MAX_TILES,
      }
    })
    .sort((a, b) => a.asset.name.localeCompare(b.asset.name, 'zh-CN')),
)

const hasTileAssets = computed(() => props.assets.some((asset) => asset.type === 'tile'))

function close() {
  emit('update:open', false)
}

function pick(assetId: string) {
  emit('pick', assetId)
  emit('update:open', false)
}
</script>

<template>
  <AppModal
    :open="open"
    title="图集管理"
    :description="isometric
      ? `等距地图按 ${tileSize * 2}×${tileSize} 的 2:1 菱形切格；方形图集会被拉伸。`
      : `地图使用 ${tileSize}px 瓦片；加入后会按这个尺寸切格。`"
    @update:open="close"
  >
    <div v-if="current.length > 0" class="mb-3">
      <div class="pb-label">已有图集</div>
      <ul class="mt-1 space-y-1">
        <li
          v-for="item in current"
          :key="item.set.id"
          class="flex items-center gap-2 rounded-lg border border-line px-2 py-1.5"
        >
          <div class="size-7 shrink-0 overflow-hidden rounded border border-line bg-panel-2/40">
            <AssetThumb v-if="item.asset" :asset="item.asset" :size="28" class="size-full" />
          </div>
          <span class="min-w-0 flex-1 truncate text-[11px] text-ink">{{ item.name }}</span>
          <span class="shrink-0 font-mono text-[10px] text-faint">
            {{ item.set.columns }} 列 · {{ item.set.tileCount }} 格
          </span>
          <label
            v-if="isometric"
            class="flex shrink-0 items-center gap-1 text-[9px] text-faint"
            title="悬崖侧面使用的图块序号（0 基）；留空则用地面瓦片拉伸"
          >
            <span>侧壁</span>
            <input
              :value="item.set.sideTile ?? ''"
              type="number"
              min="0"
              :max="item.set.tileCount - 1"
              class="pb-input h-6 w-12 py-0 font-mono text-[10px]"
              placeholder="—"
              @change="emit('side-tile', item.index, ($event.target as HTMLInputElement).value === '' ? null : Number(($event.target as HTMLInputElement).value))"
            />
          </label>
          <button
            type="button"
            class="pb-icon-btn size-6 shrink-0 text-danger"
            title="移除这个图集（已画的瓦片一并删除，素材不受影响）"
            @click="emit('remove', item.index)"
          >
            <X :size="11" />
          </button>
        </li>
      </ul>
    </div>

    <div class="mb-2 flex items-center justify-between">
      <span class="pb-label">可添加</span>
      <div class="flex rounded-lg border border-line bg-panel p-0.5" role="group" aria-label="图集视图">
        <button
          type="button"
          class="grid size-6 place-items-center rounded"
          :class="view === 'grid' ? 'bg-panel-3 text-ink' : 'text-faint hover:text-ink'"
          :aria-pressed="view === 'grid'"
          title="网格视图"
          @click="view = 'grid'"
        >
          <LayoutGrid :size="12" />
        </button>
        <button
          type="button"
          class="grid size-6 place-items-center rounded"
          :class="view === 'list' ? 'bg-panel-3 text-ink' : 'text-faint hover:text-ink'"
          :aria-pressed="view === 'list'"
          title="列表视图"
          @click="view = 'list'"
        >
          <List :size="12" />
        </button>
      </div>
    </div>

    <div
      v-if="rows.length === 0"
      class="rounded-lg border border-dashed border-line px-3 py-6 text-center text-[11px] text-faint"
    >
      {{
        hasTileAssets
          ? '素材库里的瓦片素材都已加入这张地图。'
          : '素材库里还没有瓦片素材，先从本地导入，或在素材库把图集切好。'
      }}
    </div>

    <div v-else-if="view === 'grid'" class="grid grid-cols-3 gap-2">
      <div
        v-for="row in rows"
        :key="row.asset.id"
        class="overflow-hidden rounded-lg border border-line"
      >
        <div class="aspect-square bg-panel-2/40 p-1.5">
          <AssetThumb :asset="row.asset" size="fill" class="size-full" />
        </div>
        <div class="space-y-1 p-1.5">
          <div class="truncate text-[11px] text-ink" :title="row.asset.name">{{ row.asset.name }}</div>
          <div class="font-mono text-[9px] text-faint">
            {{ row.columns }} × {{ row.rows }} 格
          </div>
          <div v-if="row.tooBig" class="text-[9px] text-amber">格数超过上限</div>
          <div v-else-if="row.dense" class="text-[9px] text-amber">格数较多</div>
          <button
            type="button"
            class="pb-btn h-6 w-full justify-center px-1 py-0 text-[10px]"
            :disabled="row.blocked"
            :title="row.tooBig ? '超过 4096 格，先切成更小的图集' : ''"
            @click="pick(row.asset.id)"
          >
            加入
          </button>
        </div>
      </div>
    </div>

    <ul v-else class="max-h-80 space-y-1 overflow-y-auto">
      <li
        v-for="row in rows"
        :key="row.asset.id"
        class="flex items-center gap-2 rounded-lg border border-line px-2 py-1.5"
      >
        <div class="size-9 shrink-0 overflow-hidden rounded border border-line bg-panel-2/40">
          <AssetThumb :asset="row.asset" :size="36" class="size-full" />
        </div>
        <div class="min-w-0 flex-1">
          <div class="truncate text-[11px] text-ink">{{ row.asset.name }}</div>
          <div class="font-mono text-[10px] text-faint">
            {{ row.asset.dimensions.w }}×{{ row.asset.dimensions.h }} ·
            {{ row.columns }} × {{ row.rows }} 格
          </div>
        </div>
        <span v-if="row.tooBig" class="pb-chip shrink-0 text-[9px] text-amber" title="超过 4096 格，先切成更小的图集">
          {{ row.count }} 格
        </span>
        <span v-else-if="row.dense" class="pb-chip shrink-0 text-[9px] text-amber" title="格数较多，确认是按瓦片尺寸切好的图集">
          {{ row.count }} 格
        </span>
        <span v-else-if="row.leftover" class="pb-chip shrink-0 text-[9px] text-amber" title="尺寸不是瓦片尺寸的整数倍">
          有余量
        </span>
        <button
          type="button"
          class="pb-btn h-6 shrink-0 px-2 py-0 text-[10px]"
          :disabled="row.blocked"
          :title="row.tooBig ? '格数过多，先在素材库把它切成图集' : ''"
          @click="pick(row.asset.id)"
        >
          加入
        </button>
      </li>
    </ul>

    <template #footer>
      <button type="button" class="pb-btn" @click="emit('import')">
        <ImagePlus :size="14" />
        从本地导入…
      </button>
      <button type="button" class="pb-btn" @click="close">关闭</button>
    </template>
  </AppModal>
</template>
