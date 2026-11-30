import {
  parseAIJob,
  parseAIJobs,
  parseAISettings,
  parseAITestResult,
  parseAITextResult,
  parsePreparedLocalPrompt,
  parseAsset,
  parseAssetExport,
  parseAssetSourceInfo,
  parseAssets,
  parseBootstrap,
  parseComfyDetection,
  parseEntities,
  parseEntity,
  parseEditorSettings,
  parseImportSummary,
  parseMap,
  parseMapOutpaintPreview,
  parseMaps,
  parsePackCheck,
  parsePalettes,
  parseAssetQuality,
  parsePostProcessPreview,
  parseQuest,
  parseQuests,
  parseRecent,
  parseSession,
  parseTable,
  parseTableExport,
  parseTables,
  parseUpdateSettings,
  parseUpdateStatus,
} from '../domain/schema'
import type {
  AIJob,
  AIJobRequest,
  AISheetAdoptRequest,
  AISettings,
  AISettingsInput,
  AITestResult,
  AITextRequest,
  AITextResult,
  AIProviderId,
  AssetQuality,
  GenerationProfile,
  MapOutpaintOptions,
  PackCheckResult,
  ComfyDetection,
  ComfySetupProgress,
  ComfySetupStatus,
  PromptTranslation,
  LocalPromptInput,
  PreparedLocalPrompt,
  CreateBlankAssetInput,
  PostProcessOptions,
  PostProcessPreview,
} from '../domain/types'
import type { Platform } from './types'
import { parseMapStitch, parseMapStitchPreview, parseMapStitchFrames } from '../maps/stitchTypes'
import type { SheetInfo } from '../editor/sheet'
import { AppError, normalizeError } from '../lib/errors'

interface WailsBindings {
  GetBootstrap(): Promise<unknown>
  CreateProject(options: unknown): Promise<unknown>
  OpenProject(path: string, force: boolean): Promise<unknown>
  CloseProject(): Promise<void>
  GetSession(): Promise<unknown>
  SaveProject(project: unknown): Promise<unknown>
  ListQuests(): Promise<unknown>
  SaveQuest(quest: unknown): Promise<unknown>
  DeleteQuest(id: string): Promise<void>
  ListEntities(): Promise<unknown>
  SaveEntity(entity: unknown): Promise<unknown>
  DeleteEntity(id: string): Promise<void>
  ListTables(): Promise<unknown>
  SaveTable(table: unknown): Promise<unknown>
  DeleteTable(id: string): Promise<void>
  ExportTable(id: string): Promise<unknown>
  ListAssets(): Promise<unknown>
  SaveAsset(asset: unknown): Promise<unknown>
  DeleteAsset(id: string): Promise<void>
  ListMaps(): Promise<unknown>
  LoadMap(id: string): Promise<unknown>
  SaveMap(map: unknown): Promise<unknown>
  ExpandMap(id: string, options: unknown): Promise<unknown>
  ApplyMapOutpaint(id: string, assetId: string, options: unknown): Promise<unknown>
  ApplyMapOutpaintAtVersion(id: string, assetId: string, options: unknown, expectedSourceVersion: string): Promise<unknown>
  PreviewMapOutpaint(source: unknown, imageDataURL: string, options: unknown): Promise<unknown>
  GetMapOutpaintVersion(source: unknown): Promise<string>
  GetMapStitch(mapId: string): Promise<unknown>
  CreateMapStitch(source: unknown, centerPNG: string, split: number, overlapX: number, overlapY: number): Promise<unknown>
  UpdateMapStitch(mapId: string, workspaceId: string, expectedRevision: number, update: unknown): Promise<unknown>
  PreviewMapStitch(mapId: string, workspaceId: string, expectedRevision: number, candidateBlockId: string): Promise<unknown>
  GetMapStitchTemplate(mapId: string, workspaceId: string, expectedRevision: number, blockId: string): Promise<unknown>
  ApplyMapStitch(mapId: string, workspaceId: string, expectedRevision: number): Promise<unknown>
  ResetMapStitch(mapId: string, workspaceId: string, expectedRevision: number): Promise<void>
  ApplyMapFromImage(id: string, assetId: string): Promise<unknown>
  DeleteMap(id: string): Promise<void>
  ExportMap(id: string, format: string): Promise<unknown>
  ListPalettes(): Promise<unknown>
  SavePalette(palette: unknown): Promise<unknown>
  DeletePalette(id: string): Promise<void>
  ImportAssets(options: { paths: string[]; type: string }): Promise<unknown>
  CreateBlankAsset(input: CreateBlankAssetInput): Promise<unknown>
  PickDirectory(title: string): Promise<string>
  PickProjectFile(): Promise<string>
  PickImageFiles(): Promise<string[] | null>
  OpenProjectFolder(): Promise<void>
  OpenTrashFolder(): Promise<void>
  OpenLogsFolder(): Promise<void>
  AdoptAIJobSheet(request: AISheetAdoptRequest): Promise<unknown>
  GetAssetURL(assetId: string, file: string): Promise<string>
  GetAssetSource(assetId: string): Promise<unknown>
  SaveAssetVersion(assetId: string, dataURL: string): Promise<unknown>
  DeleteAssetVersion(assetId: string, versionId: string): Promise<unknown>
  RestoreAssetVersion(assetId: string, versionId: string): Promise<unknown>
  SaveAssetSheet(assetId: string, dataURL: string, sheet: SheetInfo): Promise<unknown>
  ExportAsset(assetId: string): Promise<unknown>
  OpenExportsFolder(): Promise<void>
  PreviewPostProcess(assetId: string, options: PostProcessOptions): Promise<unknown>
  SavePostProcessedVersion(assetId: string, options: PostProcessOptions): Promise<unknown>
  InspectAssetQuality(assetId: string): Promise<unknown>
  GetAISettings(): Promise<unknown>
  CheckGenerationProfile(profile: unknown): Promise<unknown>
  DetectComfyUI(preferred: string): Promise<unknown>
  GetComfySetupStatus(installPath: string): Promise<unknown>
  InstallComfyDependencies(installPath: string): Promise<void>
  CancelComfyDependencies(): Promise<void>
  TranslatePrompt(prompt: string, negative: string): Promise<unknown>
  PrepareLocalPrompt(input: LocalPromptInput): Promise<unknown>
  TranslatePreparedPrompt(preparedId: string): Promise<unknown>
  CancelPreparedPrompt(preparedId: string): Promise<void>
  SaveAISettings(input: AISettingsInput): Promise<unknown>
  TestAIProvider(id: AIProviderId): Promise<unknown>
  GenerateText(req: AITextRequest): Promise<unknown>
  SubmitAIJob(request: AIJobRequest): Promise<unknown>
  PreviewAIJobModel(request: AIJobRequest): Promise<string>
  CancelAIJob(id: string): Promise<unknown>
  DeleteAIJob(id: string): Promise<void>
  ListAIJobs(): Promise<unknown>
  AdoptAIJobImage(jobId: string, index: number, name: string, assetType: string): Promise<unknown>
  GetEditorSettings(): Promise<unknown>
  SaveEditorSettings(settings: unknown): Promise<unknown>
  GetUpdateSettings(): Promise<unknown>
  SaveUpdateSettings(settings: unknown): Promise<unknown>
  CheckForUpdates(): Promise<unknown>
  DownloadUpdate(status: unknown): Promise<string>
}

interface WailsRuntime {
  EventsOn(event: string, callback: (...args: unknown[]) => void): () => void
}

declare global {
  interface Window {
    go?: { main?: { App?: WailsBindings } }
    runtime?: WailsRuntime
  }
}

export function hasWailsBridge(): boolean {
  return typeof window !== 'undefined' && Boolean(window.go?.main?.App)
}

function bindings(): WailsBindings {
  const app = window.go?.main?.App
  if (!app) {
    throw new AppError('NO_BINDING', '未检测到桌面端桥接，请通过 Wails 启动应用')
  }
  return app
}

async function call<T>(fn: (app: WailsBindings) => Promise<T>): Promise<T> {
  try {
    return await fn(bindings())
  } catch (raw) {
    throw normalizeError(raw)
  }
}

export function createWailsPlatform(): Platform {
  return {
    kind: 'wails',

    async bootstrap() {
      return parseBootstrap(await call((app) => app.GetBootstrap()))
    },

    async listRecent() {
      const boot = await call((app) => app.GetBootstrap())
      return parseRecent((boot as { recent?: unknown }).recent ?? [])
    },

    async createProject(options) {
      return parseSession(await call((app) => app.CreateProject(options)))
    },

    async openProject(path, force = false) {
      return parseSession(await call((app) => app.OpenProject(path, force)))
    },

    async closeProject() {
      await call((app) => app.CloseProject())
    },

    async getSession() {
      const raw = await call((app) => app.GetSession())
      return raw ? parseSession(raw) : null
    },

    async saveProject(project) {
      return parseSession(await call((app) => app.SaveProject(project)))
    },

    async listQuests() {
      return parseQuests((await call((app) => app.ListQuests())) ?? [])
    },

    async saveQuest(quest) {
      return parseQuest(await call((app) => app.SaveQuest(quest)))
    },

    async deleteQuest(id) {
      await call((app) => app.DeleteQuest(id))
    },

    async listEntities() {
      return parseEntities((await call((app) => app.ListEntities())) ?? [])
    },

    async saveEntity(entity) {
      return parseEntity(await call((app) => app.SaveEntity(entity)))
    },

    async deleteEntity(id) {
      await call((app) => app.DeleteEntity(id))
    },

    async listTables() {
      return parseTables((await call((app) => app.ListTables())) ?? [])
    },

    async saveTable(table) {
      return parseTable(await call((app) => app.SaveTable(table)))
    },

    async deleteTable(id) {
      await call((app) => app.DeleteTable(id))
    },

    async exportTable(id) {
      return parseTableExport(await call((app) => app.ExportTable(id)))
    },

    async listAssets() {
      return parseAssets((await call((app) => app.ListAssets())) ?? [])
    },

    async saveAsset(asset) {
      return parseAsset(await call((app) => app.SaveAsset(asset)))
    },

    async deleteAsset(id) {
      await call((app) => app.DeleteAsset(id))
    },

    async listMaps() {
      return parseMaps((await call((app) => app.ListMaps())) ?? [])
    },

    async loadMap(id) {
      return parseMap(await call((app) => app.LoadMap(id)))
    },

    async saveMap(map) {
      return parseMap(await call((app) => app.SaveMap(map)))
    },

    async expandMap(id, options) {
      return parseMap(await call((app) => app.ExpandMap(id, options)))
    },

    async applyMapOutpaint(id: string, assetId: string, options: MapOutpaintOptions) {
      return parseMap(await call((app) => app.ApplyMapOutpaint(id, assetId, options)))
    },

    async getMapOutpaintVersion(source) {
      return call((app) => app.GetMapOutpaintVersion(source))
    },

    async previewMapOutpaint(source, imageDataURL, options) {
      return parseMapOutpaintPreview(
        await call((app) => app.PreviewMapOutpaint(source, imageDataURL, options)),
      )
    },

    async applyMapOutpaintAtVersion(id, assetId, options, expectedSourceVersion) {
      return parseMap(
        await call((app) => app.ApplyMapOutpaintAtVersion(id, assetId, options, expectedSourceVersion)),
      )
    },

    async getMapStitch(mapId) {
      const value = await call((app) => app.GetMapStitch(mapId))
      return value ? parseMapStitch(value) : null
    },
    async createMapStitch(source, centerPNG, split, overlapX, overlapY) {
      return parseMapStitch(await call((app) => app.CreateMapStitch(source, centerPNG, split, overlapX, overlapY)))
    },
    async updateMapStitch(mapId, workspaceId, revision, update) {
      return parseMapStitch(await call((app) => app.UpdateMapStitch(mapId, workspaceId, revision, update)))
    },
    async previewMapStitch(mapId, workspaceId, revision, candidateBlockId) {
      return parseMapStitchPreview(await call((app) => app.PreviewMapStitch(mapId, workspaceId, revision, candidateBlockId)))
    },
    async getMapStitchTemplate(mapId, workspaceId, revision, blockId) {
      return parseMapStitchFrames(await call((app) => app.GetMapStitchTemplate(mapId, workspaceId, revision, blockId)))
    },
    async applyMapStitch(mapId, workspaceId, revision) {
      return parseMap(await call((app) => app.ApplyMapStitch(mapId, workspaceId, revision)))
    },
    async resetMapStitch(mapId, workspaceId, revision) {
      await call((app) => app.ResetMapStitch(mapId, workspaceId, revision))
    },

    async applyMapFromImage(id: string, assetId: string) {
      return parseMap(await call((app) => app.ApplyMapFromImage(id, assetId)))
    },

    async deleteMap(id) {
      await call((app) => app.DeleteMap(id))
    },

    async exportMap(id, format = 'tiled') {
      return parseAssetExport(await call((app) => app.ExportMap(id, format)))
    },

    async listPalettes() {
      return parsePalettes((await call((app) => app.ListPalettes())) ?? [])
    },

    async savePalette(palette) {
      const [saved] = parsePalettes([await call((app) => app.SavePalette(palette))])
      return saved!
    },

    async deletePalette(id) {
      await call((app) => app.DeletePalette(id))
    },

    async importAssets(paths, type) {
      return parseImportSummary(await call((app) => app.ImportAssets({ paths, type })))
    },

    async createBlankAsset(input) {
      return parseAsset(await call((app) => app.CreateBlankAsset(input)))
    },

    async pickDirectory(title = '选择文件夹') {
      return (await call((app) => app.PickDirectory(title))) ?? ''
    },

    async pickProjectFile() {
      return (await call((app) => app.PickProjectFile())) ?? ''
    },

    async pickImageFiles() {
      return (await call((app) => app.PickImageFiles())) ?? []
    },

    async openProjectFolder() {
      await call((app) => app.OpenProjectFolder())
    },

    async openTrashFolder() {
      await call((app) => app.OpenTrashFolder())
    },

    async openLogsFolder() {
      await call((app) => app.OpenLogsFolder())
    },

    async assetURL(assetId, file) {
      return call((app) => app.GetAssetURL(assetId, file))
    },

    async assetSource(assetId) {
      return parseAssetSourceInfo(await call((app) => app.GetAssetSource(assetId)))
    },

    async saveAssetVersion(assetId, pngDataURL) {
      return parseAsset(await call((app) => app.SaveAssetVersion(assetId, pngDataURL)))
    },

    async deleteAssetVersion(assetId, versionId) {
      return parseAsset(await call((app) => app.DeleteAssetVersion(assetId, versionId)))
    },

    async restoreAssetVersion(assetId, versionId) {
      return parseAsset(await call((app) => app.RestoreAssetVersion(assetId, versionId)))
    },

    async saveAssetSheet(assetId, pngDataURL, sheet) {
      return parseAsset(await call((app) => app.SaveAssetSheet(assetId, pngDataURL, sheet)))
    },

    async exportAsset(assetId) {
      return parseAssetExport(await call((app) => app.ExportAsset(assetId)))
    },

    async openExportsFolder() {
      await call((app) => app.OpenExportsFolder())
    },

    async previewPostProcess(assetId, options): Promise<PostProcessPreview> {
      return parsePostProcessPreview(
        await call((app) => app.PreviewPostProcess(assetId, options)),
      )
    },

    async savePostProcessedVersion(assetId, options) {
      return parseAsset(await call((app) => app.SavePostProcessedVersion(assetId, options)))
    },

    async inspectAssetQuality(assetId): Promise<AssetQuality> {
      return parseAssetQuality(await call((app) => app.InspectAssetQuality(assetId)))
    },

    async getAISettings(): Promise<AISettings> {
      return parseAISettings(await call((app) => app.GetAISettings()))
    },

    async saveAISettings(input) {
      return parseAISettings(await call((app) => app.SaveAISettings(input)))
    },

    async testAIProvider(id): Promise<AITestResult> {
      return parseAITestResult(await call((app) => app.TestAIProvider(id)))
    },

    async generateText(request): Promise<AITextResult> {
      return parseAITextResult(await call((app) => app.GenerateText(request)))
    },

    async checkGenerationProfile(profile: GenerationProfile): Promise<PackCheckResult> {
      return parsePackCheck(await call((app) => app.CheckGenerationProfile(profile)))
    },

    async detectComfyUI(preferred: string): Promise<ComfyDetection> {
      return parseComfyDetection(await call((app) => app.DetectComfyUI(preferred)))
    },

    async getComfySetupStatus(installPath: string): Promise<ComfySetupStatus> {
      const raw = (await call((app) => app.GetComfySetupStatus(installPath))) as Partial<ComfySetupStatus> | null
      return {
        installPath: raw?.installPath ?? '',
        baseUrl: raw?.baseUrl ?? '',
        running: Boolean(raw?.running),
        version: raw?.version,
        device: raw?.device,
        torch: raw?.torch,
        backend: raw?.backend ?? 'unknown',
        accelerated: Boolean(raw?.accelerated),
        vramBytes: raw?.vramBytes,
        warning: raw?.warning,
        nodes: raw?.nodes ?? [],
        files: raw?.files ?? [],
        ready: Boolean(raw?.ready),
        missingCount: raw?.missingCount ?? 0,
      }
    },

    async installComfyDependencies(installPath: string): Promise<void> {
      await call((app) => app.InstallComfyDependencies(installPath))
    },

    async cancelComfyDependencies(): Promise<void> {
      await call((app) => app.CancelComfyDependencies())
    },

    onComfySetup(listener: (progress: ComfySetupProgress) => void): () => void {
      const runtime = window.runtime
      if (!runtime?.EventsOn) return () => {}
      const off = runtime.EventsOn('comfy:setup', (payload) => {
        if (payload && typeof payload === 'object') listener(payload as ComfySetupProgress)
      })
      return typeof off === 'function' ? off : () => {}
    },

    async translatePrompt(prompt: string, negative: string): Promise<PromptTranslation> {
      const raw = (await call((app) => app.TranslatePrompt(prompt, negative))) as
        | { prompt?: string; negative?: string; source?: string }
        | null
      if ((raw?.source !== 'api' && raw?.source !== 'dictionary') || !raw.prompt?.trim() || /\p{Script=Han}/u.test((raw.prompt ?? '') + (raw.negative ?? '')) || (negative.trim() && !raw.negative?.trim())) {
        throw new AppError('PROMPT_TRANSLATION_INVALID', '翻译结果不完整，原稿已保留')
      }
      return { prompt: raw.prompt, negative: raw.negative ?? '', source: raw.source }
    },

    async prepareLocalPrompt(input): Promise<PreparedLocalPrompt> {
      return parsePreparedLocalPrompt(await call((app) => app.PrepareLocalPrompt(input)))
    },

    async translatePreparedPrompt(preparedId): Promise<PreparedLocalPrompt> {
      return parsePreparedLocalPrompt(await call((app) => app.TranslatePreparedPrompt(preparedId)))
    },

    async cancelPreparedPrompt(preparedId): Promise<void> {
      await call((app) => app.CancelPreparedPrompt(preparedId))
    },

    async submitAIJob(request): Promise<AIJob> {
      return parseAIJob(await call((app) => app.SubmitAIJob(request)))
    },

    async previewAIJobModel(request): Promise<string> {
      return await call((app) => app.PreviewAIJobModel(request))
    },

    async cancelAIJob(id) {
      return parseAIJob(await call((app) => app.CancelAIJob(id)))
    },

    async deleteAIJob(id) {
      await call((app) => app.DeleteAIJob(id))
    },

    async listAIJobs() {
      return parseAIJobs((await call((app) => app.ListAIJobs())) ?? [])
    },

    async adoptAIJobImage(jobId, index, name, assetType = '') {
      return parseAsset(
        await call((app) => app.AdoptAIJobImage(jobId, index, name, assetType)),
      )
    },

    async adoptAIJobSheet(request) {
      return parseAsset(await call((app) => app.AdoptAIJobSheet(request)))
    },

    onAIJobs(listener) {
      const runtime = window.runtime
      if (!runtime?.EventsOn) return () => {}
      const off = runtime.EventsOn('ai:jobs', (payload) => {
        try {
          listener(parseAIJobs(payload))
        } catch {
          /* 忽略格式错误的事件；以下一个为准 */
        }
      })
      return typeof off === 'function' ? off : () => {}
    },

    async getEditorSettings() {
      return parseEditorSettings(await call((app) => app.GetEditorSettings()))
    },

    async saveEditorSettings(settings) {
      return parseEditorSettings(await call((app) => app.SaveEditorSettings(settings)))
    },

    async getUpdateSettings() {
      return parseUpdateSettings(await call((app) => app.GetUpdateSettings()))
    },

    async saveUpdateSettings(settings) {
      return parseUpdateSettings(await call((app) => app.SaveUpdateSettings(settings)))
    },

    async checkForUpdates() {
      return parseUpdateStatus(await call((app) => app.CheckForUpdates()))
    },

    async downloadUpdate(status) {
      return call((app) => app.DownloadUpdate(status))
    },
  }
}
