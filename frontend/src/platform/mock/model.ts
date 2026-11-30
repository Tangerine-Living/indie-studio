/**
 * mock 状态层：持久化的浏览器数据库、项目记录、路径
 * 辅助函数，以及平台在写入时应用的规范化规则。
 */
import type {
  AIJob,
  AISettingsInput,
  Asset,
  NativeAssetSource,
  DataTable,
  Entity,
  GameMap,
  MapTile,
  MapSummary,
  Palette,
  Quest,
  RecentProject,
  Session,
  TableColumn,
} from '../../domain/types'
import { COLUMN_TYPES } from '../../domain/types'
import type { MapStitchWorkspace, StitchRect } from '../../maps/stitchTypes'
import { normalizeTableKey } from '../../domain/tables'
import { AppError } from '../../lib/errors'
import { newID, nowISO } from '../../lib/utils'

/** Browser-only immutable PNG references; not native filesystem paths. */
export interface MockStitchDraft {
  workspace: MapStitchWorkspace
  centerPNG: string
  cores: Record<string, StitchRect>
  images: Record<string, { accepted?: string; candidate?: string }>
}

export const DEFAULT_STORAGE_KEY = 'pixelbench.mock.v1'

export interface MockProjectRecord {
  session: Session
  quests: Quest[]
  entities?: Entity[]
  tables?: DataTable[]
  assets: Asset[]
  maps?: GameMap[]
  /** Project/map-isolated stitching drafts and archives, including immutable PNG data URLs. */
  stitchWorkspaces?: Record<string, MockStitchDraft>
  stitchArchives?: MockStitchDraft[]
  palettes: Palette[]
  /** 每个素材的编辑器输出，用于取代生成的占位图。 */
  thumbs?: Record<string, string>
  /** 仅显式 fixture 有模拟原图；不得从旧素材/缩略图推断。 */
  nativeSources?: Record<string, NativeAssetSource>
}

export interface MockAIState {
  settings: AISettingsInput
  jobs: AIJob[]
}

export interface MockDB {
  projects: Record<string, MockProjectRecord>
  recent: RecentProject[]
  current: string | null
  ai?: MockAIState
}

export interface MockOptions {
  storageKey?: string
  persist?: boolean
  seedDemo?: boolean
}

export const MAX_RECENT = 12

export const MOCK_ID = /^[A-Za-z0-9_-]{1,64}$/

export const ENTITY_KIND_SET = new Set(['character', 'place', 'faction', 'item', 'event', 'term'])

export const ENTITY_STATUS_SET = new Set(['idea', 'draft', 'stable'])

export const COLUMN_TYPE_SET = new Set<string>(COLUMN_TYPES)

export function cleanMockList(values: string[] | undefined, max = 32): string[] {
  const out: string[] = []
  const seen = new Set<string>()
  for (const raw of values ?? []) {
    const value = raw.trim()
    if (!value) continue
    const key = value.toLocaleLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    out.push(value)
    if (out.length >= max) break
  }
  return out
}

export function cleanMockIDs(values: string[] | undefined, max = 200): string[] {
  const out: string[] = []
  const seen = new Set<string>()
  for (const raw of values ?? []) {
    const value = raw.trim()
    if (!MOCK_ID.test(value) || seen.has(value)) continue
    seen.add(value)
    out.push(value)
    if (out.length >= max) break
  }
  return out
}

/** 足够贴近 project.ValidateEntity，用于浏览器预览。 */
export function normalizeMockEntity(input: Entity): Entity {
  const name = input.name.trim()
  if (!name) throw new AppError('INVALID_ENTITY', '设定名称不能为空')
  if (name.length > 120) throw new AppError('INVALID_ENTITY', '设定名称不能超过 120 个字符')
  const id = input.id || newID()
  if (!MOCK_ID.test(id)) throw new AppError('INVALID_ENTITY', '设定 ID 不合法')
  const now = nowISO()
  const fields: Entity['fields'] = []
  const seenKeys = new Set<string>()
  for (const field of input.fields ?? []) {
    const key = field.key.trim()
    if (!key) continue
    const lower = key.toLocaleLowerCase()
    if (seenKeys.has(lower)) continue
    seenKeys.add(lower)
    fields.push({ key: key.slice(0, 40), value: field.value.trim().slice(0, 2000) })
    if (fields.length >= 100) break
  }
  const relations: Entity['relations'] = []
  const seenRelations = new Set<string>()
  for (const relation of input.relations ?? []) {
    const target = relation.entityId.trim()
    if (!MOCK_ID.test(target) || target === id) continue
    const label = relation.label.trim().slice(0, 60) || '相关'
    const key = `${target}\u0000${label}`
    if (seenRelations.has(key)) continue
    seenRelations.add(key)
    relations.push({ entityId: target, label })
    if (relations.length >= 200) break
  }
  return {
    schemaVersion: 1,
    id,
    kind: ENTITY_KIND_SET.has(input.kind) ? input.kind : 'character',
    name,
    status: ENTITY_STATUS_SET.has(input.status) ? input.status : 'draft',
    aliases: cleanMockList(input.aliases),
    summary: input.summary.trim().slice(0, 300),
    body: input.body.trim().slice(0, 100000),
    tags: cleanMockList(input.tags),
    fields,
    relations,
    assetIds: cleanMockIDs(input.assetIds),
    mapIds: cleanMockIDs(input.mapIds),
    artPrompt: (input.artPrompt ?? '').trim().slice(0, 4000),
    createdAt: input.createdAt || now,
    updatedAt: now,
  }
}

/** 足够贴近 project.ValidateTable，用于浏览器预览。 */
export function normalizeMockTable(input: DataTable): DataTable {
  const name = input.name.trim()
  if (!name) throw new AppError('INVALID_TABLE', '数值表名称不能为空')
  if (name.length > 80) throw new AppError('INVALID_TABLE', '数值表名称不能超过 80 个字符')
  const id = input.id || newID()
  if (!MOCK_ID.test(id)) throw new AppError('INVALID_TABLE', '数值表 ID 不合法')
  const now = nowISO()

  const columns: TableColumn[] = []
  const usedIDs = new Set<string>()
  const usedKeys = new Set<string>()
  for (const [index, raw] of (input.columns ?? []).slice(0, 64).entries()) {
    let columnId = raw.id
    if (!columnId || !MOCK_ID.test(columnId) || usedIDs.has(columnId)) columnId = newID()
    usedIDs.add(columnId)

    const type = COLUMN_TYPE_SET.has(raw.type) ? raw.type : 'text'
    const base = normalizeTableKey(raw.key)
    let key = base
    for (let suffix = 2; usedKeys.has(key); suffix += 1) key = `${base}_${suffix}`
    usedKeys.add(key)

    const column: TableColumn = {
      id: columnId,
      name: raw.name.trim().slice(0, 40) || `第 ${index + 1} 列`,
      key,
      type,
      required: Boolean(raw.required),
      options: [],
    }
    if (type === 'enum') {
      column.options = cleanMockList(raw.options, 64).map((option) => option.slice(0, 40))
    }
    if (type === 'ref') {
      const ref = raw.refTableId?.trim() ?? ''
      if (ref && MOCK_ID.test(ref)) column.refTableId = ref
    }
    if (type === 'int' || type === 'number') {
      if (typeof raw.min === 'number' && Number.isFinite(raw.min)) column.min = raw.min
      if (typeof raw.max === 'number' && Number.isFinite(raw.max)) column.max = raw.max
      if (column.min !== undefined && column.max !== undefined && column.min > column.max) {
        ;[column.min, column.max] = [column.max, column.min]
      }
    }
    if (raw.note?.trim()) column.note = raw.note.trim().slice(0, 200)
    columns.push(column)
  }

  const rows: DataTable['rows'] = []
  const usedRows = new Set<string>()
  for (const raw of (input.rows ?? []).slice(0, 5000)) {
    let rowId = raw.id
    if (!rowId || !MOCK_ID.test(rowId) || usedRows.has(rowId)) rowId = newID()
    usedRows.add(rowId)
    const values: Record<string, string | number | boolean> = {}
    for (const col of columns) {
      const value = raw.values?.[col.id]
      if (value === undefined || value === null) continue
      switch (col.type) {
        case 'text':
          if (typeof value === 'string') values[col.id] = value.slice(0, 2000)
          break
        case 'enum':
          if (typeof value === 'string') values[col.id] = value.trim().slice(0, 40)
          break
        case 'ref':
          if (typeof value === 'string' && value.trim()) values[col.id] = value.trim()
          break
        case 'int':
          if (typeof value === 'number' && Number.isFinite(value)) values[col.id] = Math.trunc(value)
          break
        case 'number':
          if (typeof value === 'number' && Number.isFinite(value)) values[col.id] = value
          break
        case 'bool':
          if (typeof value === 'boolean') values[col.id] = value
          break
      }
    }
    rows.push({ id: rowId, values })
  }

  return {
    schemaVersion: 1,
    id,
    name,
    key: normalizeTableKey(input.key),
    note: (input.note ?? '').trim().slice(0, 2000),
    columns,
    rows,
    createdAt: input.createdAt || now,
    updatedAt: now,
  }
}

export function clone<T>(value: T): T {
  // JSON 往返也能处理 Vue 的响应式代理，而 structuredClone
  // 拒绝克隆它们。
  return JSON.parse(JSON.stringify(value)) as T
}

export function storage(): Storage | null {
  try {
    return typeof window !== 'undefined' ? window.localStorage : null
  } catch {
    return null
  }
}

export function normalizeRoot(path: string): string {
  let root = path.trim().replace(/^["']|["']$/g, '').replace(/\//g, '\\')
  root = root.replace(/\\+$/g, '')
  if (/\\project\.json$/i.test(root)) root = root.slice(0, -'\\project.json'.length)
  return root
}

export function recordKey(path: string): string {
  return normalizeRoot(path).toLowerCase()
}

export function joinPath(parent: string, name: string): string {
  const base = normalizeRoot(parent)
  return base ? `${base}\\${name}` : name
}

export function validateName(name: string): string {
  const trimmed = name.trim()
  if (!trimmed) throw new AppError('INVALID_NAME', '项目名称不能为空')
  if (trimmed.length > 80) throw new AppError('INVALID_NAME', '项目名称不能超过 80 个字符')
  if (/[<>:"/\\|?*]/.test(trimmed)) {
    throw new AppError('INVALID_NAME', '项目名称不能包含 < > : " / \\ | ? *')
  }
  if (/[. ]$/.test(trimmed)) throw new AppError('INVALID_NAME', '项目名称不能以点或空格结尾')
  if (/^(con|prn|aux|nul|com[1-9]|lpt[1-9])$/i.test(trimmed)) {
    throw new AppError('INVALID_NAME', `${trimmed} 是 Windows 保留名称，请换一个`)
  }
  return trimmed
}

export function hashString(value: string): number {
  let hash = 2166136261
  for (let i = 0; i < value.length; i += 1) {
    hash ^= value.charCodeAt(i)
    hash = Math.imul(hash, 16777619)
  }
  return hash >>> 0
}

/** 足够贴近 Go 端的导出目录净化器，用于预览。 */
export function safeExportName(name: string): string {
  const cleaned = name
    .trim()
    .replace(/[<>:"/\\|?*\u0000-\u001f]/g, '_')
    .replace(/^[ .]+|[ .]+$/g, '')
  const capped = Array.from(cleaned).slice(0, 64).join('')
  if (!capped || capped === '.' || capped === '..') return 'asset'
  if (/^(CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])$/i.test(capped)) return `_${capped}`
  return capped
}

export function mockExportFolder(record: MockProjectRecord, asset: Asset): string {
  const base = safeExportName(asset.name)
  const shared = record.assets.some(
    (other) => other.id !== asset.id && safeExportName(other.name) === base,
  )
  if (!shared) return base
  const suffix = asset.id.replace(/[^A-Za-z0-9]/g, '').slice(0, 8) || 'asset'
  return `${base}-${suffix}`
}

export function mockMapFolder(record: MockProjectRecord, map: GameMap): string {
  const base = safeExportName(map.name)
  const shared = recordMaps(record).some(
    (other) => other.id !== map.id && safeExportName(other.name) === base,
  )
  if (!shared) return base
  const suffix = map.id.replace(/[^A-Za-z0-9]/g, '').slice(0, 8) || 'map'
  return `${base}-${suffix}`
}

export function emptyDB(): MockDB {
  return { projects: {}, recent: [], current: null }
}

export function loadDB(key: string, persist: boolean): MockDB {
  if (!persist) return emptyDB()
  const store = storage()
  if (!store) return emptyDB()
  try {
    const raw = store.getItem(key)
    if (!raw) return emptyDB()
    const parsed = JSON.parse(raw) as Partial<MockDB>
    if (!parsed || typeof parsed !== 'object' || !parsed.projects) return emptyDB()
    return {
      projects: parsed.projects as Record<string, MockProjectRecord>,
      recent: Array.isArray(parsed.recent) ? parsed.recent : [],
      current: typeof parsed.current === 'string' ? parsed.current : null,
      // Keep persisted queue/results with the drafts that reference their job IDs.
      ai: parsed.ai && typeof parsed.ai === 'object' && parsed.ai.settings && Array.isArray(parsed.ai.jobs)
        ? parsed.ai
        : undefined,
    }
  } catch {
    return emptyDB()
  }
}

export function saveDB(key: string, db: MockDB, persist: boolean) {
  if (!persist) return
  const store = storage()
  if (!store) return
  try {
    store.setItem(key, JSON.stringify(db))
  } catch {
    /* 配额已超：内存中的会话仍可继续工作 */
  }
}

export function resetMockStorage(storageKey = DEFAULT_STORAGE_KEY) {
  try {
    storage()?.removeItem(storageKey)
  } catch {
    /* 忽略 */
  }
}

/* ------------------------------------------------------------------ 种子 */

export function touchRecent(db: MockDB, record: MockProjectRecord) {
  const entry: RecentProject = {
    path: record.session.path,
    name: record.session.project.name,
    lastOpenedAt: nowISO(),
  }
  db.recent = [entry, ...db.recent.filter((item) => recordKey(item.path) !== recordKey(entry.path))]
    .slice(0, MAX_RECENT)
}

export function sortedRecent(db: MockDB): RecentProject[] {
  return [...db.recent].sort(
    (a, b) => new Date(b.lastOpenedAt).getTime() - new Date(a.lastOpenedAt).getTime(),
  )
}

export function currentRecord(db: MockDB): MockProjectRecord | null {
  if (!db.current) return null
  return db.projects[db.current] ?? null
}

export function requireRecord(db: MockDB): MockProjectRecord {
  const record = currentRecord(db)
  if (!record) throw new AppError('NO_PROJECT', '当前没有打开的项目')
  return record
}

export function recordMaps(record: MockProjectRecord): GameMap[] {
  if (!record.maps) record.maps = []
  return record.maps
}

export function mapSummary(map: GameMap): MapSummary {
  return {
    id: map.id,
    name: map.name,
    tileSize: map.tileSize,
    width: map.width,
    height: map.height,
    updatedAt: map.updatedAt,
  }
}

export const TILE_SIZES = new Set([16, 24, 32, 48])

/** 足够贴近 project.ValidateMap，用于浏览器预览。 */
export function normalizeMockMap(input: GameMap): GameMap {
  const map = clone(input)
  const name = map.name.trim()
  if (!name) throw new AppError('INVALID_MAP', '地图名称不能为空')
  if (!TILE_SIZES.has(map.tileSize)) {
    throw new AppError('INVALID_TILE_SIZE', '瓦片尺寸必须是 16、24、32 或 48')
  }
  if (!Number.isInteger(map.width) || !Number.isInteger(map.height) || map.width < 1 || map.height < 1 || map.width > 1024 || map.height > 1024) {
    throw new AppError('INVALID_MAP', '地图尺寸必须在 1 到 1024 格之间')
  }
  if (!Array.isArray(map.layers) || map.layers.length === 0) {
    throw new AppError('INVALID_MAP', '地图至少需要一个图层')
  }
  const now = nowISO()
  map.schemaVersion = 1
  map.id = map.id || newID()
  map.name = name
  map.createdAt = map.createdAt || now
  map.updatedAt = now
  map.tilesets = Array.isArray(map.tilesets) ? map.tilesets : []
  map.objects = Array.isArray(map.objects) ? map.objects : []
  if (map.orientation !== 'isometric' && map.orientation !== 'orthogonal') {
    map.orientation = undefined
  }
  const isometric = map.orientation === 'isometric'
  for (const set of map.tilesets) {
    if (isometric) {
      set.tileWidth = set.tileWidth && set.tileWidth > 0 ? set.tileWidth : map.tileSize * 2
      set.tileHeight = set.tileHeight && set.tileHeight > 0 ? set.tileHeight : map.tileSize
    } else {
      delete set.tileWidth
      delete set.tileHeight
    }
    if (set.sideTile !== undefined && (set.sideTile < 0 || set.sideTile >= set.tileCount)) {
      delete set.sideTile
    }
  }
  {
    const heights = new Map<string, number>()
    for (const item of map.heights ?? []) {
      if (item.x < 0 || item.y < 0 || item.x >= map.width || item.y >= map.height) continue
      if (!Number.isFinite(item.level) || item.level <= 0) continue
      heights.set(`${item.x},${item.y}`, Math.min(16, Math.round(item.level)))
    }
    map.heights = [...heights.entries()]
      .map(([key, level]) => {
        const [x, y] = key.split(',').map(Number)
        return { x, y, level }
      })
      .sort((a, b) => a.y - b.y || a.x - b.x)
    if (map.heights.length === 0) delete map.heights
  }
  map.settings = {
    ySort: map.settings?.ySort ?? true,
    roofFade: map.settings?.roofFade ?? true,
    heightStep: map.settings?.heightStep || 16,
    ambient: map.settings?.ambient || '#8090a0',
  }
  for (const layer of map.layers) {
    const cells = new Map<string, MapTile>()
    for (const tile of layer.tiles ?? []) {
      if (tile.x < 0 || tile.y < 0 || tile.x >= map.width || tile.y >= map.height) continue
      if (layer.type !== 'collision') {
        const set = map.tilesets[tile.set]
        if (!set || tile.tile < 0 || tile.tile >= set.tileCount) continue
      }
      cells.set(`${tile.x},${tile.y}`, { ...tile })
    }
    layer.tiles = [...cells.values()].sort((a, b) => a.y - b.y || a.x - b.x)
    layer.opacity = layer.opacity > 0 && layer.opacity <= 1 ? layer.opacity : 1
  }
  for (const obj of map.objects) {
    obj.x = Math.min(map.width, Math.max(0, obj.x))
    obj.y = Math.min(map.height, Math.max(0, obj.y))
    obj.w = Math.min(map.width, Math.max(0.25, obj.w))
    obj.h = Math.min(map.height, Math.max(0.25, obj.h))
    obj.properties = obj.properties ?? {}
  }
  return map
}
