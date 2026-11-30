/**
 * 对 Go 项目模型（`internal/project/model.go`）的前端镜像。
 * JSON 字段名保持 camelCase，并与 Go 结构体标签保持一致。
 */

export const QUEST_STATUSES = ['backlog', 'todo', 'doing', 'review', 'done'] as const
export type QuestStatus = (typeof QUEST_STATUSES)[number]

export const QUEST_TYPES = ['asset', 'code', 'design', 'audio', 'marketing'] as const
export type QuestType = (typeof QUEST_TYPES)[number]

export const PRIORITIES = ['low', 'medium', 'high'] as const
export type Priority = (typeof PRIORITIES)[number]

export const ASSET_STATUSES = ['draft', 'review', 'approved', 'deprecated'] as const
export type AssetStatus = (typeof ASSET_STATUSES)[number]

export const ASSET_TYPES = ['sprite', 'building', 'tile', 'prop', 'ui', 'fx', 'other'] as const
export type AssetType = (typeof ASSET_TYPES)[number]

export const ENGINES = ['godot', 'tiled', 'generic'] as const
export type Engine = (typeof ENGINES)[number]

export const PROJECT_STAGES = ['concept', 'prototype', 'production', 'polish', 'release'] as const
export type ProjectStage = (typeof PROJECT_STAGES)[number]

/** 设定库中设定条目的类型。 */
export const ENTITY_KINDS = [
  'world',
  'story',
  'character',
  'place',
  'faction',
  'item',
  'event',
  'term',
] as const
export type EntityKind = (typeof ENTITY_KINDS)[number]

/** 设定条目的确定程度。 */
export const ENTITY_STATUSES = ['idea', 'draft', 'stable'] as const
export type EntityStatus = (typeof ENTITY_STATUSES)[number]

/** 游戏数据表的列类型。 */
export const COLUMN_TYPES = ['text', 'int', 'number', 'bool', 'enum', 'ref'] as const
export type ColumnType = (typeof COLUMN_TYPES)[number]

/** 一个已存储的单元格；列类型决定哪种变体有效。 */
export type CellValue = string | number | boolean

export interface TableColumn {
  id: string
  name: string
  /** 面向引擎的字段名，在表内唯一。 */
  key: string
  type: ColumnType
  required: boolean
  options: string[]
  /** `ref` 列指向的目标表。 */
  refTableId?: string
  min?: number
  max?: number
  note?: string
}

export interface TableRow {
  id: string
  /** 按列 ID 作为键的取值，重命名键不会移动数据。 */
  values: Record<string, CellValue>
}

/** 一张有类型的游戏数据表，例如道具、技能或敌人。 */
export interface DataTable {
  schemaVersion: number
  id: string
  name: string
  /** 面向引擎的文件名/字段名，在整个项目内唯一。 */
  key: string
  note: string
  columns: TableColumn[]
  rows: TableRow[]
  createdAt: string
  updatedAt: string
}

/** 阻止一张表导出的单个问题。 */
export interface TableIssue {
  rowId?: string
  columnId?: string
  message: string
}

/** 写入 exports/tables/<key>/ 的结果。 */
export interface TableExportResult {
  dir: string
  files: string[]
}

export const TILE_SIZES = [16, 24, 32, 48] as const

/** 生成图像中绝不能出现的像素。 */
export const DEFAULT_NEGATIVE_PROMPT = 'blurry, anti-aliasing, photorealistic, 3d render, text, watermark, extra limbs'

export interface StyleGuide {
  /** Explicit identity of an applied style template; absent for legacy/custom guides. */
  styleId?: string
  perspective: string
  outline: string
  light: string
  maxColors: number
  /** 生成工作台的预填值；为空时回退到默认值。 */
  negativePrompt: string
  /** 追加到每份 AI 提示词草稿中的固定风格锚点。 */
  stylePrompt: string
}

export interface ProjectSettings {
  tileSize: number
  defaultPaletteId: string
  pixelScale: number
  uiLanguage: string
  template?: string
  styleGuide: StyleGuide
  /** 本项目美术方向对应的 ComfyUI 流程包绑定。 */
  generation?: GenerationProfile
  /** 单个素材的版本上限；0 = 不限，缺省为默认的 20。 */
  versionLimit?: number
}

/** 一个内置的流程包，由后端描述。 */

/** 按项目划分的 ComfyUI 绑定：服务端的模型与 LoRA 名称，不含路径。 */
export interface GenerationProfile {
  /** 追加到每次生成提示词末尾的触发词。 */
  trigger?: string
  /** 基准种子；0 表示每次随机。 */
  seed?: number
}

export interface PackCheckResult {
  ok: boolean
  message: string
  missingNodes?: string[]
  missingModels?: string[]
  detail?: string
}

/** 一次 ComfyUI 自动探测的结果；只确认服务是否可达，不读取模型。 */
export interface ComfyDetection {
  baseUrl: string
  tried: string[]
}

export interface Member {
  id: string
  name: string
  role: string
}

export interface Milestone {
  id: string
  title: string
  dueAt?: string
  done: boolean
}

export interface Project {
  schemaVersion: number
  id: string
  name: string
  createdAt: string
  updatedAt: string
  engine: Engine
  /** 项目在生产中的阶段；在仪表盘上以步骤条展示。 */
  stage: ProjectStage
  /** 其当前版本被渲染为项目封面图的素材。 */
  coverAssetId?: string
  settings: ProjectSettings
  members: Member[]
  milestones: Milestone[]
}

export interface Session {
  path: string
  project: Project
}

export interface RecentProject {
  path: string
  name: string
  lastOpenedAt: string
}

export interface AppInfo {
  name: string
  version: string
  platform: string
  logPath: string
  mode: 'desktop' | 'browser'
}

export interface Bootstrap {
  info: AppInfo
  recent: RecentProject[]
  session: Session | null
}

export interface Dimensions {
  w: number
  h: number
}

export interface Point {
  x: number
  y: number
}

export interface AssetSource {
  kind: string
  provider?: string
  workflow?: string
}

export interface AssetVersion {
  id: string
  createdAt: string
  hash: string
  metaFile: string
  size: number
}

export interface Animation {
  fps: number
  loop: boolean
  tags: string[]
  frameWidth?: number
  frameHeight?: number
  frameCount?: number
  columns?: number
  /** 每帧的停留时间（毫秒）；为空表示按 `fps` 统一计算。 */
  frameDurations?: number[]
}

/** 地图可导出的格式。 */
export type MapExportFormat = 'tiled' | 'godot' | 'all'

/** 将某个素材版本复制到项目 exports/ 目录的结果。 */
export interface AssetExportResult {
  /** 导出版本文件夹的绝对路径。 */
  dir: string
  /** `dir` 内的路径，使用正斜杠。 */
  files: string[]
  /** 仅地图导出：由哪种格式生成的文件。 */
  format?: MapExportFormat
}

export interface Asset {
  schemaVersion: number
  id: string
  name: string
  type: AssetType
  tags: string[]
  status: AssetStatus
  dimensions: Dimensions
  pivot: Point
  paletteId: string
  questIds: string[]
  license: string
  source: AssetSource
  /** 原始导入文件的 SHA-256，用于重复检测。 */
  sourceHash?: string
  currentVersion?: string
  versions: AssetVersion[]
  animation?: Animation
  createdAt: string
  updatedAt: string
}

export interface ImportDuplicate {
  path: string
  assetId: string
  name: string
}

export interface ImportFailure {
  path: string
  message: string
}

/** 批量导入素材时每个文件的结果。 */
export interface ImportSummary {
  imported: Asset[]
  duplicates: ImportDuplicate[]
  failed: ImportFailure[]
}

export interface QuestBrief {
  assetType: AssetType | ''
  tileSize: number
  paletteId: string
  style: string
  references: string[]
  prompt: string
}

export interface QuestLinks {
  assetIds: string[]
  mapIds: string[]
  urls: string[]
}

export interface Comment {
  at: string
  author: string
  text: string
}

/** 把一张完成的 AI 图像切成清理过的方向性或特效图集。 */
export interface AISheetAdoptRequest {
  jobId: string
  index: number
  name: string
  assetType: AssetType
  columns: number
  rows: number
  /** 源图像的外部留白。 */
  margin?: number
  /** 源图像中相邻单元格之间的间隙。 */
  gutter?: number
  frameSize: number
  fps: number
  tags: string[]
  paletteId?: string
  maxColors?: number
  outline?: boolean
  keyBackground?: boolean
}

/** AI 扩边结果所针对的边。 */
export interface MapOutpaintOptions {
  top: number
  right: number
  bottom: number
  left: number
}

/** 未写回地图的瓦片化扩边预览及诊断统计。 */
export interface MapOutpaintPreview {
  /** 来源地图与图集内容指纹；采用时必须仍然匹配。 */
  sourceVersion: string
  map: GameMap
  newCells: number
  matchedCells: number
  transparentCells: number
  highDifferenceCells: number
  averageDifference: number
}

/** 地图画布扩展时每侧的图块增长量。 */
export interface MapExpandOptions {
  top: number
  right: number
  bottom: number
  left: number
}

/** 从任务交给生成工作台的简报。 */
export interface GenerateIntent {
  questId: string
  questTitle: string
  assetType: AssetType | ''
  tileSize: number
  paletteId: string
  style: string
  prompt: string
  /** 当简报来自设定条目或数据表行时设置。 */
  sourceKind?: 'entity' | 'table'
  sourceLabel?: string
  sourceId?: string
  /** 当 AI 提示词草稿失败、改用原始记录时为 true。 */
  aiFallback?: boolean
  /** AI 草稿失败的原因，作为回退标签上的提示。 */
  aiFallbackDetail?: string
}

/** 从地图编辑器交给生成工作台的上下文。 */
export interface MapGenerateIntent {
  mapId: string
  mapName: string
  width: number
  height: number
  tileSize: number
  /** 地图上已有的图集，便于新素材匹配其外观。 */
  tilesets: string[]
  assetType: AssetType
  /** 结果是整张地图的设计，而不是单个图集。 */
  whole?: boolean
  prompt: string
}

export interface Quest {
  schemaVersion: number
  id: string
  title: string
  type: QuestType
  status: QuestStatus
  priority: Priority
  assignee?: string
  startAt?: string
  dueAt?: string
  description?: string
  brief: QuestBrief
  acceptance: string[]
  links: QuestLinks
  comments: Comment[]
  createdAt: string
  updatedAt: string
}

/** 设定条目上一个自由的键值事实。 */
export interface EntityField {
  key: string
  value: string
}

/** 指向另一条设定条目的有向链接，用作者的措辞标注。 */
export interface EntityRelation {
  entityId: string
  label: string
}

/** 设定库中的角色、地点、阵营、道具、事件或术语。 */
export interface Entity {
  schemaVersion: number
  id: string
  kind: EntityKind
  name: string
  status: EntityStatus
  aliases: string[]
  summary: string
  body: string
  tags: string[]
  fields: EntityField[]
  relations: EntityRelation[]
  assetIds: string[]
  mapIds: string[]
  /** 该条目复用的已确认生成提示词。 */
  artPrompt: string
  createdAt: string
  updatedAt: string
}

export interface Palette {
  schemaVersion: number
  id: string
  name: string
  colors: string[]
  source?: string
  locked: boolean
}

export interface CreateOptions {
  parentDir: string
  name: string
  engine: Engine
  tileSize: number
  template: string
  paletteId: string
}

/** 一个新的手绘素材：编辑器在其上打开的空白画布。 */
export interface CreateBlankAssetInput {
  name: string
  type: AssetType
  width: number
  height: number
  paletteId?: string
}

export const DITHER_MODES = ['none', 'floyd', 'bayer', 'noise'] as const
export type DitherMode = (typeof DITHER_MODES)[number]

export interface SeamReport {
  /** 左右环绕接缝的不匹配比例（0 = 无缝）。 */
  leftRight: number
  /** 上下环绕接缝的不匹配比例。 */
  topBottom: number
}

/** 图像绘制时所用的整数单元格网格；缩放为 1 时即原始尺寸。 */
export interface PixelGrid {
  scale: number
  offsetX: number
  offsetY: number
  confidence: number
}

/** 一次像素画处理的评审数据。 */
export interface PixelStats {
  width: number
  height: number
  colors: number
  opaque: number
  semiAlpha: number
  deadBlackPct: number
  minLum: number
  maxLum: number
}

/** 剪影在浅纸与暗战两种背景上的对比度。 */
export interface BackdropCheck {
  edgeLum: number
  lightContrast: number
  darkContrast: number
  lightShare: number
  darkShare: number
}

/** 流程应如何恢复图像自身的网格。 */
export interface PixelGridOptions {
  mode: 'auto' | 'manual'
  scale?: number
  offsetX?: number
  offsetY?: number
}

/** 后端确认存在的生成原图；旧素材不推断或补造。 */
export interface NativeAssetSource {
  file: string
  url: string
  width: number
  height: number
  hash: string
}

export interface AssetSourceInfo {
  file: string
  url: string
  native?: NativeAssetSource
}

export type PostProcessSource = 'current' | 'native'

/** 像素完美后处理链的输入。 */
export interface PostProcessOptions {
  source?: PostProcessSource
  expectedVersion?: string
  expectedSourceHash?: string
  width: number
  height: number
  trim: boolean
  alphaThreshold: number
  maxColors: number
  colors: string[]
  dither: DitherMode
  ditherStrength: number
  cleanup: boolean
  outline: boolean
  outlineColor: string
  checkSeam: boolean
  /** 设置后，在任何目标尺寸之前先按原始单元格网格重建。 */
  grid?: PixelGridOptions
}

/** 一次后处理运行的 A/B 预览。 */
export interface PostProcessPreview {
  /** 旧后端/mock 可缺省；保存时原样传回，独立于处理参数。 */
  source?: PostProcessSource
  inputVersion?: string
  sourceHash?: string
  /** 处理结果的 PNG data URL。 */
  image: string
  width: number
  height: number
  colors: string[]
  seam: SeamReport
  grid: PixelGrid
  stats: PixelStats
  sourceStats: PixelStats
  backdrops: BackdropCheck
  /** 结果叠加在每种验收背景上的效果（PNG data URL）。 */
  light: string
  dark: string
  /** 浏览器 mock 无法栅格化；改为返回源图。 */
  simulated?: boolean
}

/** 对素材当前图像的评审所发现的内容。 */
export interface AssetQuality {
  version: string
  stats: PixelStats
  grid: PixelGrid
  backdrops: BackdropCheck
  issues: string[]
}

/** AI 图像提供方。密钥由桌面应用保存，绝不存入项目。 */
export const AI_PROVIDERS = ['comfyui', 'openai'] as const
export type AIProviderId = (typeof AI_PROVIDERS)[number]

/** 本地 ComfyUI 依赖管理：只装节点与模型，不装 ComfyUI 本体。 */
export interface ComfySetupNode {
  id: string
  label: string
  repo: string
  dir: string
  installed: boolean
}

export interface ComfySetupFile {
  id: string
  label: string
  target: string
  url: string
  size: number
  sha256?: string
  installed: boolean
  installedSize?: number
}

export interface ComfySetupStatus {
  installPath: string
  baseUrl: string
  running: boolean
  version?: string
  device?: string
  torch?: string
  backend: 'cuda' | 'rocm' | 'directml' | 'cpu' | 'unknown'
  accelerated: boolean
  vramBytes?: number
  warning?: string
  nodes: ComfySetupNode[]
  files: ComfySetupFile[]
  ready: boolean
  missingCount: number
}

export interface ComfySetupProgress {
  fileId?: string
  label?: string
  stage: string
  received?: number
  total?: number
  percent?: number
  done?: boolean
  error?: string
}

export interface ComfySettings {
  /** ComfyUI 根目录（包含 main.py）；用于一键安装节点与模型。 */
  installPath?: string
  baseUrl: string
}

/** 编辑请求的去向：图像接口，或专门的编辑接口。 */
export const AI_EDIT_PROVIDERS = ['shared', 'own'] as const
export type AIEditProviderMode = (typeof AI_EDIT_PROVIDERS)[number]

/** 聊天请求的去向：图像接口，或专门的文本接口。 */
export const AI_TEXT_PROVIDERS = ['shared', 'own'] as const
export type AITextProviderMode = (typeof AI_TEXT_PROVIDERS)[number]

export interface OpenAISettings {
  baseUrl: string
  model: string
  /** 遮罩编辑可选的模型；留空则复用图像模型。 */
  editModel: string
  editProvider: AIEditProviderMode
  /** 独立编辑接口的地址；仅 own 模式使用。 */
  editBaseUrl: string
  editHasKey: boolean
  /** 用于文案撰写与 AI 提示词草拟的聊天模型。 */
  textModel: string
  size: string
  hasKey: boolean
  textProvider: AITextProviderMode
  textBaseUrl: string
  textHasKey: boolean
}

/** 后端返回的遮罩提供方设置。 */
export interface AISettings {
  defaultProvider: AIProviderId
  comfy: ComfySettings
  openai: OpenAISettings
}

export interface OpenAISettingsInput {
  baseUrl: string
  model: string
  editModel?: string
  /** 省略则保留已保存的模式；旧配置按独立地址或密钥推断。 */
  editProvider?: AIEditProviderMode
  /** 独立编辑接口的地址；仅 own 模式使用。 */
  editBaseUrl?: string
  /** 留空则保留已保存的编辑密钥。 */
  editApiKey?: string
  editClearKey?: boolean
  textModel: string
  size: string
  /** 留空则保留已保存的密钥。 */
  apiKey?: string
  clearKey?: boolean
  /** 省略则保留已保存的模式。 */
  textProvider?: AITextProviderMode
  textBaseUrl?: string
  /** 留空则保留已保存的文本密钥。 */
  textApiKey?: string
  textClearKey?: boolean
}

export interface AISettingsInput {
  defaultProvider: AIProviderId
  comfy: ComfySettings
  openai: OpenAISettingsInput
}

export interface AITextRequest {
  system: string
  user: string
  maxTokens?: number
  temperature?: number
}

/** 提示词翻译结果：source = dictionary / api / partial。 */
export interface PromptTranslation {
  prompt: string
  negative: string
  source: 'dictionary' | 'api' | 'partial'
}

export interface LocalPromptInput {
  prompt: string
  negativePrompt: string
  mode?: 'generate' | 'inpaint'
}

/** 本机准备记录；只有明确确认后才调用文本接口。 */
export interface PreparedLocalPrompt {
  preparedId: string
  originalPrompt: string
  originalNegative: string
  effectivePrompt: string
  effectiveNegative: string
  prompt: string
  negative: string
  needsTranslation: boolean
  source: 'dictionary' | 'api'
  textTarget: { baseUrl: string; model: string }
  expiresAt: string
}

export interface AITextResult {
  text: string
  model: string
}

export interface AITestResult {
  ok: boolean
  message: string
  detail?: string
  /** 面向 OpenAI 兼容提供方：文本模型的检查。 */
  text?: AITestResult
}

export type AIJobState = 'queued' | 'running' | 'done' | 'failed' | 'canceled'

/** 地图相关生成任务的结果形态；`stitch` 为地图拼接分块。 */
export const MAP_GENERATE_PURPOSES = ['tile', 'map', 'prop', 'fx', 'outpaint', 'stitch'] as const
export type MapGeneratePurpose = (typeof MAP_GENERATE_PURPOSES)[number]

export interface AIJobImage {
  /** 同一候选的生成原图溯源，不是额外候选。 */
  sourceFile?: string
  sourceWidth?: number
  sourceHeight?: number
  sourceHash?: string
  sourceNode?: string
  index: number
  file: string
  url: string
  width: number
  height: number
  /** 采纳后，该结果保存成的素材。 */
  adoptedAssetId?: string
}

export interface AIJob {
  id: string
  provider: AIProviderId
  state: AIJobState
  progress: number
  stage: string
  /** 本次实际使用的模型（解析后的 checkpoint / UNet / 云模型）。 */
  model?: string
  prompt: string
  negativePrompt: string
  width: number
  height: number
  count: number
  seed: number
  assetType: AssetType
  name: string
  /** 发起该任务的地图，以及结果要变成什么。 */
  mapId?: string
  mapPurpose?: MapGeneratePurpose
  mapTop?: number
  mapRight?: number
  mapBottom?: number
  mapLeft?: number
  /** 地图拼接任务的关联：工作区、目标分块与工作区修订号。 */
  stitchWorkspaceId?: string
  stitchBlockId?: string
  stitchRevision?: number
  mode?: 'generate' | 'inpaint'
  /**
   * 文生图的可选参考图（PNG data URL）。有图时提示词照常作用，
   * 图片只作为风格/主体参考（ComfyUI IP-Adapter；云端走 /images/edits）。
   */
  referenceImage?: string
  /** 参考图权重（ComfyUI IP-Adapter weight，0.05–1.5），0 表示默认 0.7。 */
  referenceWeight?: number
  targetAssetId?: string
  error?: string
  images: AIJobImage[]
  createdAt: string
  updatedAt: string
}

export interface AIJobRequest {
  /** 本次确认的最终英文；原正负文字仍用于服务端快照校验。 */
  preparedPromptId?: string
  provider: AIProviderId
  prompt: string
  negativePrompt: string
  width: number
  height: number
  count: number
  seed: number
  assetType: AssetType
  name: string
  mapId?: string
  mapPurpose?: MapGeneratePurpose
  mapTop?: number
  mapRight?: number
  mapBottom?: number
  mapLeft?: number
  /** 地图拼接任务的关联：工作区、目标分块与工作区修订号。 */
  stitchWorkspaceId?: string
  stitchBlockId?: string
  stitchRevision?: number
  mode?: 'generate' | 'inpaint'
  /**
   * 文生图的可选参考图（PNG data URL）。不给就是纯文字生成；
   * 给了则提示词 + 图片参考，图片不是重绘底图。
   */
  referenceImage?: string
  /** 参考图权重（ComfyUI IP-Adapter weight，0.05–1.5），0 表示默认 0.7。 */
  referenceWeight?: number
  targetAssetId?: string
  baseImage?: string
  mask?: string
}

export const MAP_LAYER_TYPES = [
  'ground',
  'decoration',
  'building',
  'roof',
  'object',
  'collision',
  'light',
] as const
export type MapLayerType = (typeof MAP_LAYER_TYPES)[number]

export const MAP_OBJECT_KINDS = ['spawn', 'npc', 'chest', 'trigger', 'building', 'prop'] as const
export type MapObjectKind = (typeof MAP_OBJECT_KINDS)[number]

export const AUTOTILE_MODES = ['16', '47'] as const
export type AutotileMode = (typeof AUTOTILE_MODES)[number]

/** 地图投影方向；缺省按正交处理，旧地图无需迁移。 */
export const MAP_ORIENTATIONS = ['orthogonal', 'isometric'] as const
export type MapOrientation = (typeof MAP_ORIENTATIONS)[number]

/** 地图中的一个图集，由素材支撑。 */
export interface MapTileset {
  id: string
  assetId: string
  tileSize: number
  columns: number
  tileCount: number
  /** 悬崖侧壁使用的图块序号（0 基）；不设置表示没有专用侧壁。 */
  sideTile?: number
  /** 等距图集按 2:1 菱形切格；正交图集留空沿用 tileSize。 */
  tileWidth?: number
  tileHeight?: number
}

/** 一个格子的地形高度（整数层级，0 表示平地）。 */
export interface MapHeight {
  x: number
  y: number
  level: number
}

/** 地形画笔自动拼贴使用的变体族。 */
export interface MapAutotile {
  set: number
  base: number
  mode: AutotileMode
}

/** 一个已绘制的单元格；坐标以图块为单位，存储是稀疏的。 */
export interface MapTile {
  x: number
  y: number
  set: number
  tile: number
  flipH?: boolean
  flipV?: boolean
  rotate?: 0 | 90 | 180 | 270
}

export interface MapLayer {
  id: string
  name: string
  type: MapLayerType
  elevation: number
  visible: boolean
  opacity: number
  autotile?: MapAutotile
  tiles: MapTile[]
}

export interface MapObject {
  id: string
  name: string
  kind: MapObjectKind
  /** 以图块为单位的左上角坐标；可以是小数。 */
  x: number
  y: number
  w: number
  h: number
  elevation: number
  ySort: boolean
  roofFade: boolean
  solid: boolean
  assetId?: string
  color?: string
  properties?: Record<string, string>
}

export interface MapSettings {
  ySort: boolean
  roofFade: boolean
  /** 每个抬升层级的屏幕偏移像素数。 */
  heightStep: number
  ambient: string
}

/** 一张 2.5D 俯视地图；orientation 缺省为正交。 */
export interface GameMap {
  schemaVersion: number
  id: string
  name: string
  tileSize: number
  width: number
  height: number
  tilesets: MapTileset[]
  layers: MapLayer[]
  objects: MapObject[]
  orientation?: MapOrientation
  /** 地形高度的稀疏列表，只保存 level > 0 的格子。 */
  heights?: MapHeight[]
  settings: MapSettings
  createdAt: string
  updatedAt: string
}

export interface MapSummary {
  id: string
  name: string
  tileSize: number
  width: number
  height: number
  updatedAt: string
}

export type EditorOpenMode = 'fit' | 'actual'

/** 拼接任务的默认生成来源；空字符串表示跟随 aiSettings.defaultProvider。 */
export type StitchProvider = '' | 'comfyui' | 'openai'

/** 应用级的像素编辑器偏好设置，存储在项目之外。 */
export interface EditorSettings {
  showGrid: boolean
  openMode: EditorOpenMode
  /** 可重绑的编辑器单键；键是动作 ID，值是归一化后的按键。 */
  shortcuts?: Record<string, string>
  /** 删除/清空生成任务前是否二次确认。 */
  confirmDeleteJob?: boolean
  /** 拼接任务的默认重叠百分比，0..50。 */
  stitchOverlap?: number
  /** 拼接任务的默认羽化百分比，0..50。 */
  stitchFeather?: number
  /** 拼接任务的默认生成来源。 */
  stitchProvider?: StitchProvider
}

export type ReleaseChannel = 'stable' | 'dev'

/** 应用级更新器配置，存储在 %APPDATA%\PixelBench\update.json。 */
export interface UpdateSettings {
  channel: ReleaseChannel
  autoCheck: boolean
}

/** 一次签名清单更新检查的结果。 */
export interface UpdateStatus {
  currentVersion: string
  latestVersion?: string
  available: boolean
  channel: ReleaseChannel
  notes?: string
  pageUrl?: string
  downloadUrl?: string
  downloadSha256?: string
  downloadSize?: number
  publishedAt?: string
  checkedAt: string
  message: string
}

export type Route =
  | 'dashboard'
  | 'quests'
  | 'lore'
  | 'tables'
  | 'assets'
  | 'editor'
  | 'generate'
  | 'maps'
  | 'settings'
