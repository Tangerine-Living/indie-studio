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
  Asset,
  AssetExportResult,
  AssetQuality,
  AssetSourceInfo,
  AssetType,
  Bootstrap,
  ComfyDetection,
  ComfySetupProgress,
  ComfySetupStatus,
  PromptTranslation,
  LocalPromptInput,
  PreparedLocalPrompt,
  CreateBlankAssetInput,
  CreateOptions,
  DataTable,
  Entity,
  GameMap,
  GenerationProfile,
  ImportSummary,
  MapExpandOptions,
  MapExportFormat,
  MapOutpaintOptions,
  MapOutpaintPreview,
  MapSummary,
  PackCheckResult,
  Palette,
  PostProcessOptions,
  PostProcessPreview,
  Project,
  Quest,
  RecentProject,
  Session,
  TableExportResult,
  EditorSettings,
  UpdateSettings,
  UpdateStatus,
} from '../domain/types'
import type { SheetInfo } from '../editor/sheet'
import type { MapStitchPlatform } from '../maps/stitchTypes'

export type { AssetSourceInfo } from '../domain/types'

/**
 * 唯一的外壳边界。该接口之上的一切都是纯 Web
 * 代码；只有 `wails.ts` 了解桌面绑定。更换外壳
 * 意味着再写一个适配器。
 */
export interface Platform extends MapStitchPlatform {
  readonly kind: 'wails' | 'mock'
  bootstrap(): Promise<Bootstrap>
  listRecent(): Promise<RecentProject[]>

  createProject(options: CreateOptions): Promise<Session>
  openProject(path: string, force?: boolean): Promise<Session>
  closeProject(): Promise<void>
  getSession(): Promise<Session | null>
  saveProject(project: Project): Promise<Session>

  listQuests(): Promise<Quest[]>
  saveQuest(quest: Quest): Promise<Quest>
  deleteQuest(id: string): Promise<void>

  listEntities(): Promise<Entity[]>
  saveEntity(entity: Entity): Promise<Entity>
  /** 把设定条目移入 .workbench/trash/entities/。 */
  deleteEntity(id: string): Promise<void>

  listTables(): Promise<DataTable[]>
  saveTable(table: DataTable): Promise<DataTable>
  /** 把表格移入 .workbench/trash/tables/；被引用时拒绝。 */
  deleteTable(id: string): Promise<void>
  /** 在 exports/tables/<key>/ 下写入 JSON 与 CSV。 */
  exportTable(id: string): Promise<TableExportResult>

  listAssets(): Promise<Asset[]>
  /** 写入一份素材清单（用于状态/评审变更）。 */
  saveAsset(asset: Asset): Promise<Asset>
  /** 把整个素材文件夹移入 .workbench/trash/assets/。 */
  deleteAsset(id: string): Promise<void>

  listMaps(): Promise<MapSummary[]>
  loadMap(id: string): Promise<GameMap>
  saveMap(map: GameMap): Promise<GameMap>
  /** 扩展地图画布，并移动已有的图块与物件。 */
  expandMap(id: string, options: MapExpandOptions): Promise<GameMap>
  /** 扩展地图，并依据扩绘图像为新单元格自动拼贴。 */
  applyMapOutpaint(
    id: string,
    assetId: string,
    options: MapOutpaintOptions,
  ): Promise<GameMap>
  /** 捕获地图与图集的内容指纹，不写入任何项目数据。 */
  getMapOutpaintVersion(source: GameMap): Promise<string>
  /** 生成与最终写回一致的瓦片化预览，不修改地图。 */
  previewMapOutpaint(
    source: GameMap,
    imageDataURL: string,
    options: MapOutpaintOptions,
  ): Promise<MapOutpaintPreview>
  /** 仅当当前地图仍是生成任务所基于的版本时采用结果。 */
  applyMapOutpaintAtVersion(
    id: string,
    assetId: string,
    options: MapOutpaintOptions,
    expectedSourceVersion: string,
  ): Promise<GameMap>
  /** 依据整张地图的设计重建地图：其单元格变为图块。 */
  applyMapFromImage(id: string, assetId: string): Promise<GameMap>
  deleteMap(id: string): Promise<void>
  /** 在 exports/maps/<name>/[-godot]/ 下写入 Tiled、Godot 或两者格式。 */
  exportMap(id: string, format?: MapExportFormat): Promise<AssetExportResult>
  listPalettes(): Promise<Palette[]>
  /** 写入一份色板 JSON；供色板编辑器与 GPL/PAL/HEX 导入使用。 */
  savePalette(palette: Palette): Promise<Palette>
  deletePalette(id: string): Promise<void>
  /** 把文件复制进项目，按内容哈希去重。 */
  importAssets(paths: string[], type: AssetType): Promise<ImportSummary>
  createBlankAsset(input: CreateBlankAssetInput): Promise<Asset>
  /** 像素编辑器加载的源图像。 */
  assetSource(assetId: string): Promise<AssetSourceInfo>
  /** 把 PNG data URL 存为不可变的素材版本，并刷新缩略图。 */
  saveAssetVersion(assetId: string, pngDataURL: string): Promise<Asset>
  /** 把某个非当前版本移入项目回收站。 */
  deleteAssetVersion(assetId: string, versionId: string): Promise<Asset>
  /** 通过追加到历史，让旧版本重新成为当前版本。 */
  restoreAssetVersion(assetId: string, versionId: string): Promise<Asset>
  /** 把动画存为图集版本；帧与 JSON 由之派生。 */
  saveAssetSheet(assetId: string, pngDataURL: string, sheet: SheetInfo): Promise<Asset>
  /** 把当前版本复制到 exports/<name>/<version>/。 */
  exportAsset(assetId: string): Promise<AssetExportResult>
  openExportsFolder(): Promise<void>
  /** 运行像素完美处理链，但不写入任何内容。 */
  previewPostProcess(assetId: string, options: PostProcessOptions): Promise<PostProcessPreview>
  /** 把处理结果存为素材的下一个不可变版本。 */
  savePostProcessedVersion(assetId: string, options: PostProcessOptions): Promise<Asset>
  /** 评审当前图像：颜色、alpha、网格与背景可读性。 */
  inspectAssetQuality(assetId: string): Promise<AssetQuality>

  pickDirectory(title?: string): Promise<string>
  pickProjectFile(): Promise<string>
  /** 用于图像文件的原生多选器。 */
  pickImageFiles(): Promise<string[]>
  openProjectFolder(): Promise<void>
  openTrashFolder(): Promise<void>
  openLogsFolder(): Promise<void>

  /** 遮罩式 AI 提供方设置（密钥绝不越过边界）。 */
  getAISettings(): Promise<AISettings>
  saveAISettings(input: AISettingsInput): Promise<AISettings>
  /** 不消耗生成调用的连通性检查。 */
  testAIProvider(id: AIProviderId): Promise<AITestResult>
  /** 用于文案撰写与 AI 提示词草拟的聊天补全。 */
  generateText(request: AITextRequest): Promise<AITextResult>
  /** 对项目配置做预检：节点类别、checkpoint 与 LoRA 文件。 */
  checkGenerationProfile(profile: GenerationProfile): Promise<PackCheckResult>
  detectComfyUI(preferred: string): Promise<ComfyDetection>
  /** 本地 ComfyUI 的安装、运行时与 GPU 加速状态。 */
  getComfySetupStatus(installPath: string): Promise<ComfySetupStatus>
  /** 后台安装缺失的节点扩展与模型；进度通过 onComfySetup 推送。 */
  installComfyDependencies(installPath: string): Promise<void>
  cancelComfyDependencies(): Promise<void>
  onComfySetup(listener: (progress: ComfySetupProgress) => void): () => void
  translatePrompt(prompt: string, negative: string): Promise<PromptTranslation>
  prepareLocalPrompt(input: LocalPromptInput): Promise<PreparedLocalPrompt>
  translatePreparedPrompt(preparedId: string): Promise<PreparedLocalPrompt>
  cancelPreparedPrompt(preparedId: string): Promise<void>
  /** 由项目素材构建去重且对齐的 kohya 训练数据集。 */
  submitAIJob(request: AIJobRequest): Promise<AIJob>
  /** 解析本次会用到的模型名，不提交任务。 */
  previewAIJobModel(request: AIJobRequest): Promise<string>
  cancelAIJob(id: string): Promise<AIJob>
  /** 移除已完成、失败或已取消的任务及其生成的图像。 */
  deleteAIJob(id: string): Promise<void>
  listAIJobs(): Promise<AIJob[]>
  /** 把一个完成的结果存为草稿素材。 */
  adoptAIJobImage(jobId: string, index: number, name: string, assetType?: string): Promise<Asset>
  /** 把一个结果切成带动画元数据的清理后方向/特效图集。 */
  adoptAIJobSheet(request: AISheetAdoptRequest): Promise<Asset>
  /** 订阅队列更新；返回取消订阅的函数。 */
  onAIJobs(listener: (jobs: AIJob[]) => void): () => void

  /** WebView 可加载、无需 base64 IPC 的 URL。 */
  assetURL(assetId: string, file: string): Promise<string>
  getEditorSettings(): Promise<EditorSettings>
  saveEditorSettings(settings: EditorSettings): Promise<EditorSettings>
  getUpdateSettings(): Promise<UpdateSettings>
  saveUpdateSettings(settings: UpdateSettings): Promise<UpdateSettings>
  /** 拉取并校验所选通道的签名发布清单。 */
  checkForUpdates(): Promise<UpdateStatus>
  /** 下载安装程序，校验其哈希，并返回本地路径。 */
  downloadUpdate(status: UpdateStatus): Promise<string>
}
