import { defineStore } from 'pinia'
import { ref, watch } from 'vue'
import { addObject, createObject, tilesetFromAsset } from '../maps/model'
import { platform } from '../platform'
import type {
  AIJob,
  AIJobRequest,
  AISettings,
  AISettingsInput,
  AISheetAdoptRequest,
  AITestResult,
  AITextRequest,
  AITextResult,
  AIProviderId,
  AppInfo,
  Asset,
  AssetExportResult,
  AssetStatus,
  AssetType,
  CreateBlankAssetInput,
  CreateOptions,
  DataTable,
  EditorSettings,
  Entity,
  GameMap,
  GenerateIntent,
  ImportSummary,
  MapExpandOptions,
  MapExportFormat,
  MapGenerateIntent,
  MapSummary,
  Palette,
  AssetQuality,
  PostProcessOptions,
  PostProcessPreview,
  Project,
  ProjectSettings,
  Quest,
  QuestStatus,
  RecentProject,
  Route,
  Session,
  TableExportResult,
  UpdateSettings,
  UpdateStatus,
} from '../domain/types'
import type { SheetInfo } from '../editor/sheet'
import { AppError, normalizeError } from '../lib/errors'
import { nowISO } from '../lib/utils'
import { projectStyleFragment } from '../lib/promptGlossary'

export type BootStatus = 'loading' | 'ready' | 'error'
export type SaveState = 'idle' | 'saving' | 'saved' | 'error'

const DEFAULT_INFO: AppInfo = {
  name: 'Indie Studio',
  version: '0.1.0-dev',
  platform: 'unknown',
  logPath: '',
  mode: 'browser',
}

function byRecentlyUpdated<T extends { updatedAt: string }>(items: T[]): T[] {
  return [...items].sort(
    (a, b) => new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime(),
  )
}

export const useAppStore = defineStore('app', () => {
  const status = ref<BootStatus>('loading')
  const bootError = ref<string | null>(null)
  const info = ref<AppInfo>(DEFAULT_INFO)
  const recent = ref<RecentProject[]>([])
  const session = ref<Session | null>(null)
  const quests = ref<Quest[]>([])
  const entities = ref<Entity[]>([])
  const tables = ref<DataTable[]>([])
  const assets = ref<Asset[]>([])
  const maps = ref<MapSummary[]>([])
  const palettes = ref<Palette[]>([])
  const route = ref<Route>('dashboard')
  const editorAssetId = ref<string | null>(null)
  /** 命令面板在切换路由后要打开的一次性目标。 */
  const pendingFocus = ref<{
    kind: 'quest' | 'entity' | 'table' | 'asset' | 'map'
    id: string
  } | null>(null)
  /** 顶栏请求的一次性设置页签/分区。 */
  const settingsSection = ref<{ tab: 'project' | 'general'; section: string } | null>(null)
  /** 每次焦点请求都会递增，让已挂载的页面也能响应。 */
  const focusRequest = ref(0)
  const busy = ref(false)
  const mapStitchBusy = ref(false)
  const saveState = ref<SaveState>('idle')
  const error = ref<AppError | null>(null)
  const lockedPath = ref<string | null>(null)
  const aiSettings = ref<AISettings | null>(null)
  const aiJobs = ref<AIJob[]>([])
  /** 当任务把简报交给生成工作台时设置。 */
  const generateIntent = ref<GenerateIntent | null>(null)
  /** 当地图编辑器把上下文交给生成工作台时设置。 */
  const mapGenerateIntent = ref<MapGenerateIntent | null>(null)
  /** 由设定地点条目创建地图时使用的一次性名称。 */
  const newMapName = ref<string | null>(null)
  const editorSettings = ref<EditorSettings | null>(null)
  const updateSettings = ref<UpdateSettings | null>(null)
  const updateStatus = ref<UpdateStatus | null>(null)
  const updateBusy = ref(false)
  const updateDownloadPath = ref<string | null>(null)

  let saveTimer: ReturnType<typeof setTimeout> | null = null
  let editSeq = 0
  let bootInFlight = false
  let aiUnsub: (() => void) | null = null
  // 即使离开后又打开同一路径，旧项目的异步后处理也不能写回。
  let postProcessProjectRevision = 0
  watch(() => [session.value?.path, session.value?.project.id], () => {
    postProcessProjectRevision += 1
  }, { flush: 'sync' })

  function cancelScheduledSave() {
    if (saveTimer) {
      clearTimeout(saveTimer)
      saveTimer = null
    }
  }

  async function saveProjectNow(): Promise<void> {
    const snapshot = session.value
    if (!snapshot) return
    const seq = editSeq
    try {
      const saved = await platform.saveProject(snapshot.project)
      const current = session.value
      if (!current || current.path !== snapshot.path) return
      if (editSeq === seq) {
        session.value = saved
        saveState.value = 'saved'
      }
    } catch (raw) {
      error.value = normalizeError(raw)
      saveState.value = 'error'
    }
  }

  async function loadLists() {
    const [
      nextQuests,
      nextEntities,
      nextTables,
      nextAssets,
      nextMaps,
      nextPalettes,
      nextRecent,
    ] = await Promise.all([
      platform.listQuests(),
      platform.listEntities(),
      platform.listTables(),
      platform.listAssets(),
      platform.listMaps(),
      platform.listPalettes(),
      platform.listRecent(),
    ])
    return { nextQuests, nextEntities, nextTables, nextAssets, nextMaps, nextPalettes, nextRecent }
  }

  async function boot(): Promise<void> {
    if (bootInFlight) return
    bootInFlight = true
    status.value = 'loading'
    bootError.value = null
    try {
      const payload = await platform.bootstrap()
      info.value = payload.info
      recent.value = payload.recent
      session.value = payload.session
      status.value = 'ready'
      route.value = 'dashboard'
      editorAssetId.value = null
      generateIntent.value = null
      mapGenerateIntent.value = null
      bindAIEvents()
      void loadAISettings()
      void checkUpdatesAtBoot()
      if (payload.session) {
        const lists = await loadLists()
        quests.value = lists.nextQuests
        entities.value = lists.nextEntities
        tables.value = lists.nextTables
        assets.value = lists.nextAssets
        maps.value = lists.nextMaps
        palettes.value = lists.nextPalettes
        recent.value = lists.nextRecent
        await refreshAIJobs()
      }
    } catch (raw) {
      const parsed = normalizeError(raw)
      status.value = 'error'
      bootError.value = parsed.message
    } finally {
      bootInFlight = false
    }
  }

  /** 页面在持有未保存编辑时可以否决离开。 */
  const leaveGuard = ref<(() => Promise<boolean>) | null>(null)

  function setLeaveGuard(guard: (() => Promise<boolean>) | null) {
    leaveGuard.value = guard
  }

  async function runLeaveGuard(): Promise<boolean> {
    const guard = leaveGuard.value
    if (!guard) return true
    return guard()
  }

  async function setRoute(next: Route) {
    if (next === route.value) return
    if (!(await runLeaveGuard())) return
    route.value = next
  }

  async function requestSettingsSection(tab: 'project' | 'general', section: string) {
    settingsSection.value = { tab, section }
    await setRoute('settings')
  }

  function clearSettingsSection() {
    settingsSection.value = null
  }

  async function openTrashFolder(): Promise<void> {
    try {
      await platform.openTrashFolder()
      error.value = null
    } catch (raw) {
      error.value = normalizeError(raw)
    }
  }

  function requestFocus(kind: 'quest' | 'entity' | 'table' | 'asset' | 'map', id: string) {
    pendingFocus.value = { kind, id }
    focusRequest.value += 1
  }

  /** 只返回一次待处理的 ID，以便目标页面打开它。 */
  function consumeFocus(kind: 'quest' | 'entity' | 'table' | 'asset' | 'map'): string | null {
    const pending = pendingFocus.value
    if (!pending || pending.kind !== kind) return null
    pendingFocus.value = null
    return pending.id
  }

  async function loadProjectData(): Promise<void> {
    if (!session.value) return
    try {
      const lists = await loadLists()
      if (!session.value) return
      quests.value = lists.nextQuests
      entities.value = lists.nextEntities
      tables.value = lists.nextTables
      assets.value = lists.nextAssets
      maps.value = lists.nextMaps
      palettes.value = lists.nextPalettes
      recent.value = lists.nextRecent
      await refreshAIJobs()
    } catch (raw) {
      error.value = normalizeError(raw)
    }
  }

  async function createProject(options: CreateOptions): Promise<boolean> {
    if (outpaintSubmitting.value || outpaintAdopting.value || mapStitchBusy.value) {
      error.value = new AppError('MAP_OUTPAINT_BUSY', '正在提交或采用扩边，请稍后切换项目')
      return false
    }
    cancelScheduledSave()
    editSeq += 1
    busy.value = true
    try {
      const next = await platform.createProject(options)
      const lists = await loadLists()
      session.value = next
      quests.value = lists.nextQuests
      entities.value = lists.nextEntities
      tables.value = lists.nextTables
      assets.value = lists.nextAssets
      maps.value = lists.nextMaps
      palettes.value = lists.nextPalettes
      recent.value = lists.nextRecent
      route.value = 'dashboard'
      editorAssetId.value = null
      generateIntent.value = null
      mapGenerateIntent.value = null
      bindAIEvents()
      await refreshAIJobs()
      error.value = null
      lockedPath.value = null
      saveState.value = 'idle'
      return true
    } catch (raw) {
      error.value = normalizeError(raw)
      return false
    } finally {
      busy.value = false
    }
  }

  async function openProject(path: string, force = false): Promise<boolean> {
    if (outpaintSubmitting.value || outpaintAdopting.value || mapStitchBusy.value) {
      error.value = new AppError('MAP_OUTPAINT_BUSY', '正在提交或采用扩边，请稍后切换项目')
      return false
    }
    const trimmed = path.trim()
    if (!trimmed) return false
    cancelScheduledSave()
    editSeq += 1
    busy.value = true
    try {
      const next = await platform.openProject(trimmed, force)
      const lists = await loadLists()
      session.value = next
      quests.value = lists.nextQuests
      entities.value = lists.nextEntities
      tables.value = lists.nextTables
      assets.value = lists.nextAssets
      maps.value = lists.nextMaps
      palettes.value = lists.nextPalettes
      recent.value = lists.nextRecent
      route.value = 'dashboard'
      editorAssetId.value = null
      generateIntent.value = null
      mapGenerateIntent.value = null
      bindAIEvents()
      await refreshAIJobs()
      error.value = null
      lockedPath.value = null
      saveState.value = 'idle'
      return true
    } catch (raw) {
      const parsed = normalizeError(raw)
      error.value = parsed
      lockedPath.value = parsed.code === 'PROJECT_LOCKED' ? trimmed : null
      return false
    } finally {
      busy.value = false
    }
  }

  async function forceOpen(): Promise<void> {
    const path = lockedPath.value
    if (!path) return
    await openProject(path, true)
  }

  async function closeProject(): Promise<void> {
    if (outpaintSubmitting.value || outpaintAdopting.value || mapStitchBusy.value) return
    if (!(await runLeaveGuard())) return
    if (saveState.value === 'saving') {
      cancelScheduledSave()
      await saveProjectNow()
    }
    cancelScheduledSave()
    try {
      await platform.closeProject()
      recent.value = await platform.listRecent()
      session.value = null
      quests.value = []
      entities.value = []
      tables.value = []
      assets.value = []
      maps.value = []
      palettes.value = []
      aiJobs.value = []
      route.value = 'dashboard'
      editorAssetId.value = null
      generateIntent.value = null
      mapGenerateIntent.value = null
      saveState.value = 'idle'
      lockedPath.value = null
      error.value = null
    } catch (raw) {
      error.value = normalizeError(raw)
    }
  }

  function patchProject(updater: (project: Project) => Project) {
    const current = session.value
    if (!current) return
    const project = updater(current.project)
    editSeq += 1
    session.value = { ...current, project }
    saveState.value = 'saving'
    if (saveTimer) clearTimeout(saveTimer)
    saveTimer = setTimeout(() => {
      saveTimer = null
      void saveProjectNow()
    }, 600)
  }

  function patchSettings(patch: Partial<ProjectSettings>) {
    patchProject((project) => ({
      ...project,
      settings: { ...project.settings, ...patch },
    }))
  }

  async function saveNow(): Promise<void> {
    if (saveTimer) {
      clearTimeout(saveTimer)
      saveTimer = null
    }
    await saveProjectNow()
  }

  async function saveQuest(quest: Quest): Promise<Quest | null> {
    busy.value = true
    try {
      const saved = await platform.saveQuest(quest)
      const lists = await loadLists()
      quests.value = lists.nextQuests
      entities.value = lists.nextEntities
      tables.value = lists.nextTables
      assets.value = lists.nextAssets
      maps.value = lists.nextMaps
      palettes.value = lists.nextPalettes
      recent.value = lists.nextRecent
      error.value = null
      return saved
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    } finally {
      busy.value = false
    }
  }

  /* ------------------------------------------------------------ 地图 */

  /** 加载供编辑器使用的完整地图文档。 */
  async function openMap(id: string): Promise<GameMap | null> {
    try {
      const map = await platform.loadMap(id)
      error.value = null
      return map
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    }
  }

  /** 保存地图，并刷新地图选择器中显示的摘要列表。 */
  async function saveMap(map: GameMap): Promise<GameMap | null> {
    // 页面卸载时的冲刷可能发生在项目已关闭之后。
    if (!session.value) return null
    try {
      const saved = await platform.saveMap(map)
      maps.value = await platform.listMaps()
      error.value = null
      return saved
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    }
  }

  /** 在任意一侧扩展画布；已有的图块与物件随之移动。 */
  async function expandMap(
    id: string,
    options: MapExpandOptions,
  ): Promise<GameMap | null> {
    busy.value = true
    try {
      const map = await platform.expandMap(id, options)
      maps.value = await platform.listMaps()
      error.value = null
      return map
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    } finally {
      busy.value = false
    }
  }

  async function deleteMap(id: string): Promise<boolean> {
    try {
      await platform.deleteMap(id)
      maps.value = await platform.listMaps()
      error.value = null
      return true
    } catch (raw) {
      error.value = normalizeError(raw)
      return false
    }
  }

  async function exportMap(id: string, format: MapExportFormat = 'tiled'): Promise<AssetExportResult | null> {
    busy.value = true
    try {
      const result = await platform.exportMap(id, format)
      error.value = null
      return result
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    } finally {
      busy.value = false
    }
  }

  async function saveEntity(entity: Entity): Promise<Entity | null> {
    if (!session.value) return null
    try {
      const saved = await platform.saveEntity(entity)
      entities.value = byRecentlyUpdated([
        ...entities.value.filter((item) => item.id !== saved.id),
        saved,
      ])
      error.value = null
      return saved
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    }
  }

  /** 删除一条设定条目；保存时会清理指向它的关联。 */
  async function deleteEntity(id: string): Promise<boolean> {
    try {
      await platform.deleteEntity(id)
      entities.value = await platform.listEntities()
      error.value = null
      return true
    } catch (raw) {
      error.value = normalizeError(raw)
      return false
    }
  }

  async function saveTable(table: DataTable): Promise<DataTable | null> {
    if (!session.value) return null
    try {
      const saved = await platform.saveTable(table)
      tables.value = byRecentlyUpdated([
        ...tables.value.filter((item) => item.id !== saved.id),
        saved,
      ])
      error.value = null
      return saved
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    }
  }

  async function deleteTable(id: string): Promise<boolean> {
    try {
      await platform.deleteTable(id)
      tables.value = await platform.listTables()
      error.value = null
      return true
    } catch (raw) {
      error.value = normalizeError(raw)
      return false
    }
  }

  async function exportTable(id: string): Promise<TableExportResult | null> {
    busy.value = true
    try {
      const result = await platform.exportTable(id)
      error.value = null
      return result
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    } finally {
      busy.value = false
    }
  }

  async function deleteQuest(id: string): Promise<boolean> {
    busy.value = true
    try {
      await platform.deleteQuest(id)
      const lists = await loadLists()
      quests.value = lists.nextQuests
      entities.value = lists.nextEntities
      tables.value = lists.nextTables
      assets.value = lists.nextAssets
      maps.value = lists.nextMaps
      palettes.value = lists.nextPalettes
      recent.value = lists.nextRecent
      error.value = null
      return true
    } catch (raw) {
      error.value = normalizeError(raw)
      return false
    } finally {
      busy.value = false
    }
  }

  /**
 * 为某个素材保存新的评审状态。批准素材还会完成
 * 所有处于评审等待中的关联任务，让任务看板跟随
 * 素材评审，而无需再走一遍手工流程。
 */
async function setAssetStatus(
  id: string,
  status: AssetStatus,
): Promise<{ asset: Asset; promoted: Quest[] } | null> {
  const current = assets.value.find((item) => item.id === id)
  if (!current) return null
  busy.value = true
  try {
    const saved = await platform.saveAsset({ ...current, status })
    assets.value = byRecentlyUpdated(
      assets.value.map((asset) => (asset.id === saved.id ? saved : asset)),
    )
    const promoted: Quest[] = []
    if (status === 'approved') {
      const linked = quests.value.filter(
        (quest) =>
          quest.status === 'review' &&
          (saved.questIds.includes(quest.id) || quest.links.assetIds.includes(saved.id)),
      )
      for (const quest of linked) {
        try {
          promoted.push(
            await platform.saveQuest({ ...quest, status: 'done', updatedAt: nowISO() }),
          )
        } catch {
          /* 一条无法读取的任务不应回滚素材的批准 */
        }
      }
      if (promoted.length > 0) {
        quests.value = byRecentlyUpdated(
          quests.value.map((quest) => promoted.find((item) => item.id === quest.id) ?? quest),
        )
      }
    }
    error.value = null
    return { asset: saved, promoted }
  } catch (raw) {
    error.value = normalizeError(raw)
    return null
  } finally {
    busy.value = false
  }
}

  /** 把素材文件夹移入项目回收站，并刷新所有列表。 */
  async function deleteAsset(id: string): Promise<boolean> {
    busy.value = true
    try {
      await platform.deleteAsset(id)
      const lists = await loadLists()
      assets.value = lists.nextAssets
      quests.value = lists.nextQuests
      entities.value = lists.nextEntities
      tables.value = lists.nextTables
      maps.value = lists.nextMaps
      palettes.value = lists.nextPalettes
      recent.value = lists.nextRecent
      if (session.value?.project.coverAssetId === id) {
        // 封面图已消失；移除指针，让仪表盘回退到默认显示。
        patchProject((current) => ({ ...current, coverAssetId: undefined }))
      }
      error.value = null
      return true
    } catch (raw) {
      error.value = normalizeError(raw)
      return false
    } finally {
      busy.value = false
    }
  }

  /**
   * 在多个素材上添加或移除一个标签。匹配不区分大小写，
   * 因此 “Town” 与 “town” 不会同时落到同一个素材上。
   */
  async function applyAssetTags(
    ids: string[],
    tag: string,
    mode: 'add' | 'remove',
  ): Promise<{ changed: number; failed: number }> {
    const clean = tag.trim()
    const result = { changed: 0, failed: 0 }
    if (!clean || ids.length === 0) return result
    const wanted = clean.toLocaleLowerCase()
    busy.value = true
    try {
      const updates: Asset[] = []
      for (const id of ids) {
        const asset = assets.value.find((item) => item.id === id)
        if (!asset) {
          result.failed += 1
          continue
        }
        const has = asset.tags.some((item) => item.toLocaleLowerCase() === wanted)
        if (mode === 'add' ? has : !has) continue
        const tags =
          mode === 'add'
            ? [...asset.tags, clean]
            : asset.tags.filter((item) => item.toLocaleLowerCase() !== wanted)
        try {
          updates.push(await platform.saveAsset({ ...asset, tags }))
          result.changed += 1
        } catch {
          result.failed += 1
        }
      }
      if (updates.length > 0) {
        const saved = new Map(updates.map((asset) => [asset.id, asset]))
        assets.value = byRecentlyUpdated(assets.value.map((asset) => saved.get(asset.id) ?? asset))
      }
      return result
    } finally {
      busy.value = false
    }
  }

  /** 保存一份色板，并让选择器按名称排序。 */
  async function savePalette(palette: Palette): Promise<Palette | null> {
    try {
      const saved = await platform.savePalette(palette)
      palettes.value = [...palettes.value.filter((item) => item.id !== saved.id), saved].sort(
        (a, b) => a.name.localeCompare(b.name, 'zh-CN'),
      )
      error.value = null
      return saved
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    }
  }

/** 删除一份色板；后端会保护默认色板与被引用的色板。 */
  async function deletePalette(id: string): Promise<boolean> {
    try {
      await platform.deletePalette(id)
      palettes.value = palettes.value.filter((item) => item.id !== id)
      error.value = null
      return true
    } catch (raw) {
      error.value = normalizeError(raw)
      return false
    }
  }

  async function importAssets(paths: string[], type: AssetType): Promise<ImportSummary | null> {
    busy.value = true
    try {
      const summary = await platform.importAssets(paths, type)
      if (summary.imported.length > 0) {
        const lists = await loadLists()
        assets.value = lists.nextAssets
        recent.value = lists.nextRecent
      }
      error.value = null
      return summary
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    } finally {
      busy.value = false
    }
  }

  /** 为手绘创建一个空素材；编辑器会在空白画布上打开。 */
  async function createBlankAsset(input: CreateBlankAssetInput): Promise<Asset | null> {
    busy.value = true
    try {
      const asset = await platform.createBlankAsset(input)
      const lists = await loadLists()
      assets.value = lists.nextAssets
      recent.value = lists.nextRecent
      error.value = null
      return asset
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    } finally {
      busy.value = false
    }
  }

  /** 在某个素材上打开像素编辑器。 */
  function openEditor(id: string) {
    editorAssetId.value = id
    route.value = 'editor'
  }

  function closeEditor() {
    editorAssetId.value = null
    route.value = 'assets'
  }

  /** 把任务的简报交给生成工作台并跳转过去。 */
  function openGenerateFromQuest(quest: Quest) {
    generateIntent.value = {
      questId: quest.id,
      questTitle: quest.title,
      assetType: quest.brief.assetType,
      tileSize: quest.brief.tileSize,
      paletteId: quest.brief.paletteId,
      style: quest.brief.style.trim(),
      prompt: quest.brief.prompt.trim(),
    }
    route.value = 'generate'
  }

  /** 按生成提示词口吻改写的风格指南。 */
  /** 与后端共用风格口径；保留参数兼容调用方，不隐式启用默认风格。 */
  function styleGuideText(_assetType?: AssetType): string {
    return projectStyleFragment(session.value?.project.settings.styleGuide)
  }

  /**
   * 把设定条目或数据表行交给生成工作台。调用方
   * 用自身标签组合提示词，因此引用读起来自然。
   */
  function openGenerateFromRecord(input: {
    name: string
    prompt: string
    assetType: AssetType
    sourceKind: 'entity' | 'table'
    sourceLabel: string
    sourceId: string
    style?: string
    /** 提示词已包含风格；不要再追加指南。 */
    promptStyled?: boolean
    aiFallback?: boolean
    aiFallbackDetail?: string
  }) {
    generateIntent.value = {
      questId: '',
      questTitle: '',
      assetType: input.assetType,
      tileSize: session.value?.project.settings.tileSize ?? 32,
      paletteId: session.value?.project.settings.defaultPaletteId ?? 'default',
      style: input.promptStyled ? '' : (input.style ?? '').trim() || styleGuideText(),
      prompt: input.prompt,
      sourceKind: input.sourceKind,
      sourceLabel: input.sourceLabel,
      sourceId: input.sourceId,
      aiFallback: input.aiFallback,
      aiFallbackDetail: input.aiFallbackDetail,
    }
    route.value = 'generate'
  }

  /** 读取并清空待处理的意图；在生成页挂载时调用。 */
  function consumeGenerateIntent(): GenerateIntent | null {
    const intent = generateIntent.value
    generateIntent.value = null
    return intent
  }

  function clearGenerateIntent() {
    generateIntent.value = null
  }

  /**
   * 把地图的上下文交给生成工作台，以便生成贴合既有场景的新图块、物件或
   * 特效，随后跳转过去。
   */
  function openGenerateFromMap(map: GameMap, prompt: string, assetType: AssetType = 'tile') {
    openMapGenerate({
      mapId: map.id,
      mapName: map.name,
      width: map.width,
      height: map.height,
      tileSize: map.tileSize,
      tilesets: map.tilesets.map((set) => set.id),
      assetType,
      prompt,
    })
  }

  /** 尚未创建的地图也走同样的交接（新建地图对话框）。 */
  function requestNewMap(name: string) {
    newMapName.value = name.trim() || '新地图'
    void setRoute('maps')
  }

  function consumeNewMapName(): string | null {
    const name = newMapName.value
    newMapName.value = null
    return name
  }

  function openMapGenerate(intent: MapGenerateIntent) {
    mapGenerateIntent.value = { ...intent, prompt: intent.prompt.trim() }
    route.value = 'generate'
  }

  /** 读取并清空待处理的地图意图；在生成页挂载时调用。 */
  function consumeMapGenerateIntent(): MapGenerateIntent | null {
    const intent = mapGenerateIntent.value
    mapGenerateIntent.value = null
    return intent
  }

  /** 把编辑器的合成图存为素材的下一个不可变版本。 */
  /** 把某个旧素材版本移入项目回收站。 */
  async function deleteAssetVersion(assetId: string, versionId: string): Promise<Asset | null> {
    busy.value = true
    try {
      const saved = await platform.deleteAssetVersion(assetId, versionId)
      assets.value = byRecentlyUpdated([
        ...assets.value.filter((asset) => asset.id !== saved.id),
        saved,
      ])
      error.value = null
      return saved
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    } finally {
      busy.value = false
    }
  }

  async function saveAssetVersion(assetId: string, pngDataURL: string): Promise<Asset | null> {
    busy.value = true
    try {
      const saved = await platform.saveAssetVersion(assetId, pngDataURL)
      assets.value = byRecentlyUpdated(
        assets.value.map((asset) => (asset.id === saved.id ? saved : asset)),
      )
      error.value = null
      return saved
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    } finally {
      busy.value = false
    }
  }

  /** 把整段动画存为图集版本。 */
  async function saveAssetSheet(
    assetId: string,
    pngDataURL: string,
    sheet: SheetInfo,
  ): Promise<Asset | null> {
    busy.value = true
    try {
      const saved = await platform.saveAssetSheet(assetId, pngDataURL, sheet)
      assets.value = byRecentlyUpdated(
        assets.value.map((asset) => (asset.id === saved.id ? saved : asset)),
      )
      error.value = null
      return saved
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    } finally {
      busy.value = false
    }
  }

  /**
   * 运行像素完美处理链用于 A/B 预览。它刻意不
   * 切换全局忙碌标记：预览开销小且由用户驱动。
   */
  async function previewPostProcess(
    assetId: string,
    options: PostProcessOptions,
  ): Promise<PostProcessPreview | null> {
    const revision = postProcessProjectRevision
    try {
      const preview = await platform.previewPostProcess(assetId, options)
      if (revision !== postProcessProjectRevision) return null
      error.value = null
      return preview
    } catch (raw) {
      if (revision === postProcessProjectRevision) error.value = normalizeError(raw)
      return null
    }
  }

  /** 通过追加到历史，让旧版本重新成为当前版本。 */
  async function restoreAssetVersion(assetId: string, versionId: string): Promise<Asset | null> {
    busy.value = true
    try {
      const saved = await platform.restoreAssetVersion(assetId, versionId)
      assets.value = byRecentlyUpdated(
        assets.value.map((asset) => (asset.id === saved.id ? saved : asset)),
      )
      error.value = null
      return saved
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    } finally {
      busy.value = false
    }
  }

  /** 评审素材的当前图像。从不写入，因此卡片可以随意调用。 */
  async function inspectAssetQuality(assetId: string): Promise<AssetQuality | null> {
    try {
      return await platform.inspectAssetQuality(assetId)
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    }
  }

  /** 把处理结果存为素材的下一个不可变版本。 */
  async function savePostProcessedVersion(
    assetId: string,
    options: PostProcessOptions,
  ): Promise<Asset | null> {
    const revision = postProcessProjectRevision
    busy.value = true
    try {
      const saved = await platform.savePostProcessedVersion(assetId, options)
      if (revision !== postProcessProjectRevision) return null
      assets.value = byRecentlyUpdated(
        assets.value.map((asset) => (asset.id === saved.id ? saved : asset)),
      )
      error.value = null
      return saved
    } catch (raw) {
      if (revision === postProcessProjectRevision) error.value = normalizeError(raw)
      return null
    } finally {
      if (revision === postProcessProjectRevision) busy.value = false
    }
  }

  /* ------------------------------------------------------------ AI 草稿 */

  /* --------------------------------------------------- 内联扩绘 */

  /** 全局单任务，切换地图/路由也不会重置提交门闩。 */
  const outpaintPending = ref<string[]>([])
  const outpaintSubmitting = ref(false)
  const outpaintAdopting = ref(false)
  interface OutpaintResult {
    jobId: string
    sourceMap: GameMap | null
    sourceVersion: string
    mapId: string
    imageUrl: string
    prompt: string
    width: number
    height: number
    top: number
    right: number
    bottom: number
    left: number
    error: string
  }
  const outpaintResult = ref<OutpaintResult | null>(null)
  const outpaintSourceMaps = new Map<string, { map: GameMap; version: string }>()
  const outpaintReplacements = new Map<string, OutpaintResult>()
  const outpaintAssets = new Map<string, Asset>()

  function trackOutpaint(jobId: string, sourceMap: GameMap, sourceVersion: string) {
    outpaintSourceMaps.set(jobId, { map: JSON.parse(JSON.stringify(sourceMap)) as GameMap, version: sourceVersion })
    if (!outpaintPending.value.includes(jobId)) outpaintPending.value = [...outpaintPending.value, jobId]
    settleOutpaint()
  }

  /** 旧预览直到新任务成功才被替换；取消云确认、提交/生成失败都可回到旧结果。 */
  async function submitOutpaintJob(request: AIJobRequest, source: GameMap, version: string, replaces = ''): Promise<AIJob | null> {
    const active = aiJobs.value.some((job) => job.mapPurpose === 'outpaint' && ['queued', 'running'].includes(job.state))
    if (outpaintSubmitting.value || outpaintAdopting.value || outpaintPending.value.length || active ||
        (outpaintResult.value && outpaintResult.value.jobId !== replaces)) {
      error.value = new AppError('MAP_OUTPAINT_BUSY', '请先完成或放弃当前地图的扩边任务与预览')
      return null
    }
    if (!version || source.id !== request.mapId || (replaces && outpaintResult.value?.jobId !== replaces)) return null
    outpaintSubmitting.value = true
    const projectPath = session.value?.path
    const snapshot = JSON.parse(JSON.stringify(source)) as GameMap
    const previous = outpaintResult.value
    try {
      const current = await platform.loadMap(source.id)
      if (await platform.getMapOutpaintVersion(current) !== version) {
        throw new AppError('MAP_OUTPAINT_STALE', '地图或图集已变化，扩边尚未提交，请重新生成')
      }
      if (session.value?.path !== projectPath) return null
      const job = await submitAIJob(request)
      if (!job || session.value?.path !== projectPath) return null
      if (previous && replaces) outpaintReplacements.set(job.id, previous)
      trackOutpaint(job.id, snapshot, version)
      return job
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    } finally {
      outpaintSubmitting.value = false
    }
  }

  /** 仅发布待确认的结果，不在任务完成时自动写地图。 */
  function settleOutpaint() {
    for (const jobId of [...outpaintPending.value]) {
      const job = aiJobs.value.find((item) => item.id === jobId)
      if (!job || !['done', 'failed', 'canceled'].includes(job.state)) continue
      const previous = outpaintReplacements.get(jobId)
      if (outpaintResult.value && outpaintResult.value.jobId !== jobId && !previous) continue
      outpaintPending.value = outpaintPending.value.filter((id) => id !== jobId)
      outpaintReplacements.delete(jobId)
      const image = job.images[0]
      const failure = job.state !== 'done' ? (job.error || 'AI 扩边失败或已取消') : (!image ? '生成服务没有返回图片' : '')
      if (failure && previous) {
        outpaintResult.value = previous
        error.value = new AppError('MAP_OUTPAINT_FAILED', `${failure}；已保留上次预览`)
        outpaintSourceMaps.delete(jobId)
        continue
      }
      const source = outpaintSourceMaps.get(jobId)
      outpaintResult.value = {
        jobId, sourceMap: source?.map ?? null, sourceVersion: source?.version ?? '',
        mapId: job.mapId ?? '', imageUrl: image?.url ?? '', prompt: job.prompt,
        width: job.width, height: job.height, top: job.mapTop ?? 0, right: job.mapRight ?? 0,
        bottom: job.mapBottom ?? 0, left: job.mapLeft ?? 0, error: failure,
      }
      // 替换已经成功，删除旧临时结果不影响新预览；删除失败仍保留队列记录。
      if (previous) {
        outpaintSourceMaps.delete(previous.jobId)
        void deleteAIJob(previous.jobId)
      }
      break
    }
  }

  /** 在创建素材前先查陈旧版本，并防止双击造成重复扩边。后端再次原子校验。 */
  async function adoptOutpaint(jobId: string): Promise<string | null> {
    const job = aiJobs.value.find((item) => item.id === jobId)
    const result = outpaintResult.value
    if (!job || !result || result.jobId !== jobId || result.error || outpaintAdopting.value || outpaintSubmitting.value || outpaintPending.value.length) return null
    if (!result.sourceMap || !result.sourceVersion) {
      error.value = new AppError('MAP_OUTPAINT_STALE', '扩边结果缺少来源地图快照，请重新生成')
      return null
    }
    outpaintAdopting.value = true
    try {
      const current = await platform.loadMap(result.mapId)
      if (await platform.getMapOutpaintVersion(current) !== result.sourceVersion) {
        throw new AppError('MAP_OUTPAINT_STALE', '地图或图集已变化，请重新生成扩边结果')
      }
      let asset = outpaintAssets.get(jobId)
      if (!asset) {
        asset = await adoptAIJobImage(jobId, 0, job.name) ?? undefined
        if (asset) outpaintAssets.set(jobId, asset)
      }
      if (!asset) return null
      const name = await attachAIAssetToMap(job, asset, result.sourceMap, result.sourceVersion)
      if (!name) return null
      outpaintSourceMaps.delete(jobId)
      outpaintAssets.delete(jobId)
      outpaintResult.value = null
      await deleteAIJob(jobId)
      return name
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    } finally {
      outpaintAdopting.value = false
    }
  }

  async function discardOutpaint(jobId: string): Promise<boolean> {
    if (outpaintAdopting.value || outpaintSubmitting.value || outpaintPending.value.length) return false
    const deleted = await deleteAIJob(jobId)
    if (!deleted) return false
    outpaintSourceMaps.delete(jobId)
    outpaintAssets.delete(jobId)
    if (outpaintResult.value?.jobId === jobId) outpaintResult.value = null
    settleOutpaint()
    return true
  }

  watch(aiJobs, settleOutpaint)
  watch(() => session.value?.path, () => {
    outpaintPending.value = []
    outpaintResult.value = null
    outpaintSourceMaps.clear()
    outpaintReplacements.clear()
    outpaintAssets.clear()
  })

  /** 只绑定一次队列推送通道；后续调用会重启订阅。 */
  function bindAIEvents() {
    aiUnsub?.()
    aiUnsub = platform.onAIJobs((jobs) => {
      aiJobs.value = jobs
    })
  }

  async function loadAISettings(): Promise<AISettings | null> {
    try {
      const settings = await platform.getAISettings()
      aiSettings.value = settings
      error.value = null
      return settings
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    }
  }

  async function saveAISettings(input: AISettingsInput): Promise<AISettings | null> {
    busy.value = true
    try {
      const settings = await platform.saveAISettings(input)
      aiSettings.value = settings
      error.value = null
      return settings
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    } finally {
      busy.value = false
    }
  }

  async function testAIProvider(id: AIProviderId): Promise<AITestResult | null> {
    try {
      const result = await platform.testAIProvider(id)
      error.value = null
      return result
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    }
  }

  async function refreshAIJobs(): Promise<void> {
    try {
      aiJobs.value = await platform.listAIJobs()
    } catch (raw) {
      error.value = normalizeError(raw)
    }
  }

  async function submitAIJob(request: AIJobRequest): Promise<AIJob | null> {
    busy.value = true
    try {
      const job = await platform.submitAIJob(request)
      aiJobs.value = [job, ...aiJobs.value.filter((item) => item.id !== job.id)]
      error.value = null
      return job
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    } finally {
      busy.value = false
    }
  }

  /**
   * 供设定/表格文案撰写与 AI 提示词草拟使用的聊天补全。
   * 同时返回错误，便于调用方在行内显示真实原因。
   * `silent` 会跳过全局提示：这些调用方已在行内说明。
   */
  async function generateText(
    request: AITextRequest,
    options: { silent?: boolean } = {},
  ): Promise<{ result: AITextResult | null; error: AppError | null }> {
    try {
      const result = await platform.generateText(request)
      error.value = null
      return { result, error: null }
    } catch (raw) {
      const failure = normalizeError(raw)
      if (!options.silent) error.value = failure
      return { result: null, error: failure }
    }
  }

  async function cancelAIJob(id: string): Promise<AIJob | null> {
    error.value = null
    try {
      const job = await platform.cancelAIJob(id)
      aiJobs.value = aiJobs.value.map((item) => (item.id === job.id ? job : item))
      return job
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    }
  }

  /**
 * 移除一个已完成、失败或已取消的任务及其生成的图像。
 * 已采纳的素材保留各自副本，因此不受影响。
 */
async function deleteAIJob(id: string): Promise<boolean> {
  try {
    await platform.deleteAIJob(id)
    aiJobs.value = aiJobs.value.filter((job) => job.id !== id)
    error.value = null
    return true
  } catch (raw) {
    error.value = normalizeError(raw)
    await refreshAIJobs()
    return false
  }
}

/** 把一个完成的结果采纳为素材库中的草稿素材。 */
  async function adoptAIJobImage(
    jobId: string,
    index: number,
    name: string,
    assetType?: string,
  ): Promise<Asset | null> {
    busy.value = true
    try {
      const saved = await platform.adoptAIJobImage(jobId, index, name, assetType)
      assets.value = byRecentlyUpdated([
        ...assets.value.filter((asset) => asset.id !== saved.id),
        saved,
      ])
      error.value = null
      return saved
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    } finally {
      busy.value = false
    }
  }

  /**
   * 把采纳的 AI 结果回连到发起请求的地图：图块变成
   * 新图集，道具/特效变成置于地图中心的物件。
   */
  async function attachAIAssetToMap(job: AIJob, asset: Asset, sourceMap?: GameMap, sourceVersion?: string): Promise<string | null> {
    const mapId = job.mapId?.trim()
    if (!mapId || !job.mapPurpose) return null
    try {
      const current = await platform.loadMap(mapId)
      if (!current) return null
      let next = current
      if (job.mapPurpose === 'outpaint') {
        if (!sourceMap || !sourceVersion || sourceMap.id !== mapId) {
          throw new Error('扩边结果缺少来源地图快照，请重新生成')
        }
        const expanded = await platform.applyMapOutpaintAtVersion(
          mapId,
          asset.id,
          {
            top: job.mapTop ?? 0,
            right: job.mapRight ?? 0,
            bottom: job.mapBottom ?? 0,
            left: job.mapLeft ?? 0,
          },
          sourceVersion,
        )
        maps.value = await platform.listMaps()
        error.value = null
        return expanded.name
      }
      if (job.mapPurpose === 'map') {
        // 设计即地图：Go 把它切成单元格、打包成图集，
        // 再绘制地面图层，最后保存地图本身。
        const built = await platform.applyMapFromImage(mapId, asset.id)
        maps.value = await platform.listMaps()
        error.value = null
        return built.name
      }
      if (job.mapPurpose === 'tile') {
        const set = tilesetFromAsset(asset, current.tileSize)
        if (!set) return null
        if (!current.tilesets.some((item) => item.assetId === asset.id)) {
          next = { ...current, tilesets: [...current.tilesets, set] }
        }
      } else {
        const count = current.objects.filter((item) => item.kind === 'prop').length
        const base = createObject('prop', 0, 0, count)
        const w = Math.max(1, Math.min(current.width, Math.round(asset.dimensions.w / current.tileSize)))
        const h = Math.max(1, Math.min(current.height, Math.round(asset.dimensions.h / current.tileSize)))
        next = addObject(current, {
          ...base,
          name: asset.name,
          assetId: asset.id,
          w,
          h,
          x: Math.max(0, Math.floor((current.width - w) / 2)),
          y: Math.max(0, Math.floor((current.height - h) / 2)),
          properties: { ...(base.properties ?? {}), aiPurpose: job.mapPurpose },
        })
      }
      if (next !== current) {
        await platform.saveMap(next)
        maps.value = await platform.listMaps()
      }
      error.value = null
      return current.name
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    }
  }

  /** 把一张完成的 AI 图像切成清理后的方向/特效图集素材。 */
  async function adoptAIJobSheet(request: AISheetAdoptRequest): Promise<Asset | null> {
    busy.value = true
    try {
      const saved = await platform.adoptAIJobSheet(request)
      assets.value = byRecentlyUpdated([
        ...assets.value.filter((asset) => asset.id !== saved.id),
        saved,
      ])
      error.value = null
      return saved
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    } finally {
      busy.value = false
    }
  }

  const DEFAULT_UPDATE_SETTINGS: UpdateSettings = {
    channel: 'stable',
    autoCheck: true,
  }

  async function loadEditorSettings(): Promise<EditorSettings | null> {
    try {
      editorSettings.value = await platform.getEditorSettings()
    } catch {
      // 缺少配置是正常情况；保留默认值。
      if (!editorSettings.value) editorSettings.value = { showGrid: true, openMode: 'fit' }
    }
    return editorSettings.value
  }

  async function saveEditorSettings(next: EditorSettings): Promise<EditorSettings | null> {
    try {
      editorSettings.value = await platform.saveEditorSettings(next)
      error.value = null
      return editorSettings.value
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    }
  }

  async function loadUpdateSettings(): Promise<UpdateSettings | null> {
    try {
      updateSettings.value = await platform.getUpdateSettings()
    } catch {
      // 配置缺失或不可读都是正常情况；默认值保持不变。
      if (!updateSettings.value) updateSettings.value = { ...DEFAULT_UPDATE_SETTINGS }
    }
    return updateSettings.value
  }

  async function saveUpdateSettings(patch: Partial<UpdateSettings>): Promise<void> {
    const next = { ...(updateSettings.value ?? DEFAULT_UPDATE_SETTINGS), ...patch }
    updateSettings.value = next
    try {
      updateSettings.value = await platform.saveUpdateSettings(next)
    } catch (raw) {
      error.value = normalizeError(raw)
    }
  }

  /** 校验签名清单。静默的启动检查绝不会弹出错误栏。 */
  async function checkUpdates(silent = false): Promise<UpdateStatus | null> {
    if (updateBusy.value) return updateStatus.value
    updateBusy.value = true
    updateDownloadPath.value = null
    try {
      updateStatus.value = await platform.checkForUpdates()
      return updateStatus.value
    } catch (raw) {
      if (!silent) {
        updateStatus.value = null
        error.value = normalizeError(raw)
      }
      return null
    } finally {
      updateBusy.value = false
    }
  }

  async function checkUpdatesAtBoot(): Promise<void> {
    const settings = await loadUpdateSettings()
    if (!settings?.autoCheck) return
    await checkUpdates(true)
  }

  async function downloadUpdate(): Promise<string | null> {
    if (!updateStatus.value) return null
    updateBusy.value = true
    try {
      updateDownloadPath.value = await platform.downloadUpdate(updateStatus.value)
      return updateDownloadPath.value
    } catch (raw) {
      error.value = normalizeError(raw)
      return null
    } finally {
      updateBusy.value = false
    }
  }

  async function moveQuest(id: string, target: QuestStatus): Promise<void> {
    const quest = quests.value.find((item) => item.id === id)
    if (!quest || quest.status === target) return
    const next: Quest = { ...quest, status: target, updatedAt: nowISO() }
    quests.value = byRecentlyUpdated(
      quests.value.map((item) => (item.id === id ? next : item)),
    )
    await saveQuest(next)
  }

  function setError(raw: unknown) {
    error.value = normalizeError(raw)
  }

  function clearError() {
    error.value = null
  }

  return {
    status,
    bootError,
    info,
    recent,
    session,
    quests,
    entities,
    tables,
    assets,
    maps,
    palettes,
    route,
    settingsSection,
    editorAssetId,
    busy,
    mapStitchBusy,
    saveState,
    error,
    lockedPath,
    aiSettings,
    aiJobs,
    outpaintPending,
    outpaintSubmitting,
    outpaintAdopting,
    submitOutpaintJob,
    outpaintResult,
    trackOutpaint,
    adoptOutpaint,
    discardOutpaint,
    generateIntent,
    mapGenerateIntent,
    editorSettings,
    updateSettings,
    updateStatus,
    updateBusy,
    updateDownloadPath,
    boot,
    setRoute,
    setLeaveGuard,
    focusRequest,
    requestFocus,
    consumeFocus,
    createBlankAsset,
    generateText,
    styleGuideText,
    openEditor,
    closeEditor,
    setAssetStatus,
    applyAssetTags,
    deleteAsset,
    savePalette,
    deletePalette,
    openGenerateFromQuest,
    openGenerateFromRecord,
    consumeGenerateIntent,
    clearGenerateIntent,
    openGenerateFromMap,
    openMapGenerate,
    consumeMapGenerateIntent,
    requestNewMap,
    consumeNewMapName,
    saveAssetVersion,
    deleteAssetVersion,
    saveAssetSheet,
    previewPostProcess,
    inspectAssetQuality,
    restoreAssetVersion,
    savePostProcessedVersion,
    loadAISettings,
    saveAISettings,
    testAIProvider,
    loadEditorSettings,
    saveEditorSettings,
    loadUpdateSettings,
    saveUpdateSettings,
    checkUpdates,
    checkUpdatesAtBoot,
    downloadUpdate,
    refreshAIJobs,
    submitAIJob,
    cancelAIJob,
    deleteAIJob,
    adoptAIJobImage,
    adoptAIJobSheet,
    attachAIAssetToMap,
    loadProjectData,
    createProject,
    openProject,
    forceOpen,
    closeProject,
    patchProject,
    patchSettings,
    saveNow,
    saveQuest,
    deleteQuest,
    saveEntity,
    deleteEntity,
    saveTable,
    deleteTable,
    exportTable,
    openMap,
    saveMap,
    expandMap,
    deleteMap,
    exportMap,
    moveQuest,
    importAssets,
    setError,
    clearError,
    requestSettingsSection,
    clearSettingsSection,
    openTrashFolder,
  }
})
