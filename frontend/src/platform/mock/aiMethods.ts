/**
 * 面向 AI 队列与设置的 mock 平台方法。基于共享上下文的普通函数，
 * 由 createMockPlatform 组合而成。
 */
import type { Platform } from '../types'
import type { MockContext } from './context'
import { AppError } from '../../lib/errors'
import { aiSettingsView, aiState, editProviderMode } from './aiSettings'
import type { AIJob, AIProviderId, AITestResult, Asset, AssetType, ComfyDetection, ComfySetupStatus, PromptTranslation, GenerationProfile, PackCheckResult, StyleGuide } from '../../domain/types'
import { ASSET_TYPES } from '../../domain/types'
import { clone, hashString, requireRecord } from './model'
import { newID, nowISO } from '../../lib/utils'
import { aiInpaintSVG, clampInt, mockInpaint } from './media'
import { projectStyleFragment } from '../../lib/promptGlossary'
import { createPromptPreparation, preparedProjectText } from './promptPreparation'

/**
 * 与后端 ApplyStyle 保持一致：风格词在提交时统一以英文追加一次，
 * 局部重绘不处理。浏览器 mock 也模拟这一步，预览里的任务负载才会
 * 和真实后端一致。
 */
function applyProjectStyle(
  prompt: string,
  negative: string,
  guide: StyleGuide | undefined,
  _assetType: AssetType,
): { prompt: string; negative: string } {
  const fragment = projectStyleFragment(guide)
  if (!fragment) return { prompt, negative }
  if (!prompt.toLowerCase().includes(fragment.toLowerCase())) {
    prompt = `${prompt.replace(/[ ,]+$/gu, '')}, ${fragment}`
  }
  return { prompt, negative }
}

export function aiMethods(ctx: MockContext): Partial<Platform> {
  const prepared = createPromptPreparation(ctx, (input) => {
    const settings = requireRecord(ctx.db).session.project.settings
    return preparedProjectText(input, settings.styleGuide, settings.generation)
  })
  return {
    prepareLocalPrompt: prepared.prepareLocalPrompt,
    translatePreparedPrompt: prepared.translatePreparedPrompt,
    cancelPreparedPrompt: prepared.cancelPreparedPrompt,
    async getAISettings() {
      return aiSettingsView(aiState(ctx.db).settings)
    },

    async saveAISettings(input) {
      const state = aiState(ctx.db)
      const next = state.settings
      const editProvider = input.openai.editProvider ?? next.openai.editProvider ?? editProviderMode({
        ...next.openai,
        editBaseUrl: input.openai.editBaseUrl?.trim() || next.openai.editBaseUrl,
        // Determine the legacy mode before applying a clear-key request, so
        // clearing an old standalone key cannot silently switch to shared.
        editApiKey: input.openai.editApiKey?.trim() || next.openai.editApiKey,
      })
      next.defaultProvider = input.defaultProvider === 'openai' ? 'openai' : 'comfyui'
      next.comfy = {
        baseUrl: input.comfy.baseUrl.trim() || 'http://127.0.0.1:8188',
      }
      next.openai = {
        baseUrl: input.openai.baseUrl.trim() || 'https://api.openai.com/v1',
        model: input.openai.model.trim() || 'gpt-image-1',
        editModel: (input.openai.editModel ?? '').trim(),
        editProvider,
        editBaseUrl: input.openai.editBaseUrl?.trim().replace(/\/+$/, '') || next.openai.editBaseUrl || '',
        textModel: input.openai.textModel.trim() || 'gpt-4o-mini',
        size: input.openai.size.trim() || '1024x1024',
        apiKey: next.openai.apiKey,
        editApiKey: next.openai.editApiKey,
        textProvider: input.openai.textProvider === 'own' ? 'own' : 'shared',
        textBaseUrl: (input.openai.textBaseUrl ?? '').trim().replace(/\/+$/, ''),
        textApiKey: next.openai.textApiKey,
      }
      if (input.openai.clearKey) {
        delete next.openai.apiKey
      } else if (input.openai.apiKey?.trim()) {
        next.openai.apiKey = input.openai.apiKey.trim()
      }
      if (input.openai.editClearKey) {
        delete next.openai.editApiKey
      } else if (input.openai.editApiKey?.trim()) {
        next.openai.editApiKey = input.openai.editApiKey.trim()
      }
      if (input.openai.textClearKey) {
        delete next.openai.textApiKey
      } else if (input.openai.textApiKey?.trim()) {
        next.openai.textApiKey = input.openai.textApiKey.trim()
      }
      ctx.commit()
      return aiSettingsView(next)
    },

    async testAIProvider(id: AIProviderId): Promise<AITestResult> {
      const settings = aiState(ctx.db).settings
      const target = id === 'openai' ? settings.openai.baseUrl : settings.comfy.baseUrl
      if (!target.trim()) {
        throw new AppError('PROVIDER_WORKFLOW', '请先填写接口地址')
      }
      if (id === 'openai' && !settings.openai.apiKey) {
        throw new AppError('PROVIDER_AUTH', '请先填写 API Key')
      }
      if (id === 'comfyui') {
        return {
          ok: true,
          message: '浏览器预览：已模拟连接',
          detail: `${target}（浏览器模式不会真正请求）`,
        }
      }
      const own = settings.openai.textProvider === 'own'
      const textBase = own ? (settings.openai.textBaseUrl ?? '') : settings.openai.baseUrl
      const textKey = own ? settings.openai.textApiKey : settings.openai.apiKey
      const text: AITestResult = textBase.trim() && textKey
        ? {
            ok: true,
            message: '浏览器预览：文本模型已模拟连接',
            detail: `${settings.openai.textModel} @ ${textBase}（浏览器模式不会真正请求）`,
          }
        : {
            ok: false,
            message: '文本接口未配置',
            detail: '填写文本接口地址与 API Key，或改为沿用图像接口。',
          }
      return {
        ok: true,
        message: '浏览器预览：已模拟连接',
        detail: `${target}（浏览器模式不会真正请求）`,
        text,
      }
    },

    async generateText(request) {
      const settings = aiState(ctx.db).settings
      const own = settings.openai.textProvider === 'own'
      const textBase = own ? (settings.openai.textBaseUrl ?? '') : settings.openai.baseUrl
      const textKey = own ? settings.openai.textApiKey : settings.openai.apiKey
      if (!textBase?.trim()) {
        throw new AppError('PROVIDER_AUTH', '文本接口是独立配置，但还没填地址')
      }
      if (!textKey) {
        throw new AppError('PROVIDER_AUTH', 'AI 文案和 AI 起稿需要文本接口的 API Key，先在设置里填写')
      }
      const user = request.user.trim()
      if (!user) throw new AppError('INVALID_TEXT', '没有可交给模型的内容')
      await new Promise((resolve) => setTimeout(resolve, 250))
      const promptTask = /提示词|像素美术|文生图/i.test(request.system)
      const lines = user
        .split(/\r?\n/)
        .map((line) => line.trim())
        .filter(Boolean)
      // 设定与表格简报都带有“名称”一行，但未必总是排在第一行。
      const name = user.match(/名称[：:]\s*([^\n，,]+)/)?.[1]?.trim() || '角色'
      const text = promptTask
        ? `${name}，像素风单件素材，3/4 俯视（正交），主体居中，轮廓清晰，1 像素深色描边，受光来自左上，16 色以内，透明背景，底部对齐，无文字无水印`
        : `【浏览器模拟文案】${lines.slice(0, 3).join('；')}`
      return { text, model: 'mock-text' }
    },

    async translatePrompt(prompt: string, negative: string): Promise<PromptTranslation> {
      return prepared.translatePrompt(prompt, negative)
    },

    async detectComfyUI(preferred: string): Promise<ComfyDetection> {
      // 浏览器预览没有本机 ComfyUI：只模拟服务探测，不读取模型清单。
      const baseUrl = preferred.trim() || 'http://127.0.0.1:8188'
      return { baseUrl, tried: [baseUrl] }
    },

    async getComfySetupStatus(installPath: string): Promise<ComfySetupStatus> {
      // 浏览器预览没有本机 ComfyUI，只演示面板结构与 AMD/CPU 提示。
      return {
        installPath: installPath.trim() || 'D:\\ComfyUI_AMD\\ComfyUI',
        baseUrl: aiState(ctx.db).settings.comfy.baseUrl || 'http://127.0.0.1:8188',
        running: false,
        backend: 'unknown',
        accelerated: false,
        warning: '浏览器预览未连接 ComfyUI；桌面版会读取真实 GPU 与依赖状态。',
        nodes: [
          { id: 'ipadapter-plus', label: 'ComfyUI_IPAdapter_plus', repo: 'https://github.com/cubiq/ComfyUI_IPAdapter_plus.git', dir: '', installed: false },
        ],
        files: [
          { id: 'sdxl-base', label: 'SDXL 底模', target: 'models/checkpoints/sd_xl_base_1.0.safetensors', url: '', size: 0, installed: false },
          { id: 'sdxl-ipadapter', label: 'SDXL IP-Adapter', target: 'models/ipadapter/ip-adapter-plus_sdxl_vit-h.safetensors', url: '', size: 0, installed: false },
          { id: 'clip-vision', label: 'CLIP Vision ViT-H', target: 'models/clip_vision/CLIP-ViT-H-14-laion2B-s32B-b79K.safetensors', url: '', size: 0, installed: false },
        ],
        ready: false,
        missingCount: 3,
      }
    },

    async installComfyDependencies(): Promise<void> {
      throw new AppError('COMFY_SETUP_UNAVAILABLE', '浏览器预览无法安装本地依赖，请在桌面版中使用。')
    },

    async cancelComfyDependencies(): Promise<void> {
      /* 浏览器预览没有后台安装任务 */
    },

    onComfySetup(): () => void {
      return () => {}
    },

    async checkGenerationProfile(): Promise<PackCheckResult> {
      // 模型固定内置：预检只演示「服务可达 + 内置模型就绪」的结论。
      return {
        ok: true,
        message: '浏览器预览：已模拟依赖检查（内置 SDXL 模型就绪）。',
        detail: '固定模型：sd_xl_base_1.0.safetensors',
      }
    },

    async submitAIJob(request) {
      const record = requireRecord(ctx.db)
      const prompt = request.prompt.trim()
      if (!prompt) throw new AppError('INVALID_PROMPT', '请先填写提示词')
      const mode = request.mode === 'inpaint' ? 'inpaint' : 'generate'
      // 参考图是文生图的可选输入，不是独立模式；数据仍须是 PNG data URL。
      const referenceImage = mode === 'generate' ? (request.referenceImage?.trim() ?? '') : ''
      // 本地模型固定为内置 SDXL，参考图始终可用。
      if (referenceImage && !referenceImage.startsWith('data:image/png')) {
        throw new AppError('INVALID_REFERENCE', '参考图必须是 PNG data URL')
      }
      const referenceWeight = referenceImage ? request.referenceWeight || 0.7 : 0
      if (referenceWeight && (!Number.isFinite(referenceWeight) || referenceWeight < 0.05 || referenceWeight > 1.5)) {
        throw new AppError('INVALID_REFERENCE', '参考图权重必须在 0.05 到 1.5 之间')
      }
      if (mode === 'inpaint' && (!request.baseImage || !request.mask)) {
        throw new AppError('INVALID_INPAINT', '局部重绘需要原图与蒙版')
      }
      const assetType = ASSET_TYPES.includes(request.assetType as AssetType)
        ? (request.assetType as AssetType)
        : 'sprite'
      // An approved local preparation already includes style/profile text. Consume once,
      // after other request validation; never silently fall back for an invalid ID.
      const styled = request.preparedPromptId !== undefined
        ? prepared.consume(request)
        : mode === 'inpaint'
          ? { prompt, negative: request.negativePrompt.trim() }
          : applyProjectStyle(prompt, request.negativePrompt.trim(), record.session?.project?.settings?.styleGuide, assetType)
      const now = nowISO()
      const job: AIJob = {
        id: newID(),
        provider: request.provider === 'openai' ? 'openai' : 'comfyui',
        state: 'queued',
        progress: 0,
        stage: '排队中',
        prompt: styled.prompt,
        negativePrompt: styled.negative,
        width: clampInt(request.width, mode === 'inpaint' ? 1 : 64, 2048),
        height: clampInt(request.height, mode === 'inpaint' ? 1 : 64, 2048),
        count: mode === 'inpaint' ? 1 : clampInt(request.count, 1, 4),
        seed: Math.trunc(request.seed) || 0,
        assetType,
        name: request.name.trim(),
        mapId: request.mapId,
        mapPurpose: request.mapPurpose,
        mapTop: request.mapTop,
        mapRight: request.mapRight,
        mapBottom: request.mapBottom,
        mapLeft: request.mapLeft,
        stitchWorkspaceId: request.stitchWorkspaceId,
        stitchBlockId: request.stitchBlockId,
        stitchRevision: request.stitchRevision,
        mode,
        referenceImage: referenceImage || undefined,
        referenceWeight: referenceImage ? referenceWeight : undefined,
        targetAssetId: mode === 'inpaint' ? request.targetAssetId?.trim() || undefined : undefined,
        images: [],
        createdAt: now,
        updatedAt: now,
      }
      if (mode === 'inpaint') {
        mockInpaint.set(job.id, {
          url: aiInpaintSVG(request.baseImage!, job.width, job.height, job.id),
          width: job.width,
          height: job.height,
        })
      }
      // mock 任务只需要演示项目存在即可。
      void record
      aiState(ctx.db).jobs.push(job)
      ctx.commit()
      ctx.emitAIJobs()
      ctx.scheduleAIJob(job)
      return clone(job)
    },

    async previewAIJobModel(request): Promise<string> {
      if (request.provider === 'openai') {
        const settings = aiState(ctx.db).settings.openai
        // 带参考图的文生图走 /images/edits，显示编辑模型；纯文字走生成模型。
        const usesEdit = request.mode === 'inpaint' || Boolean(request.referenceImage?.trim())
        return (usesEdit ? settings.editModel || settings.model : settings.model) || 'gpt-image-1'
      }
      // 本地模型内置且固定。
      return 'sd_xl_base_1.0.safetensors'
    },

    async cancelAIJob(id) {
      ctx.patchAIJob(id, (job) => {
        if (job.state !== 'queued' && job.state !== 'running') return false
        job.state = 'canceled'
        job.progress = 0
        job.stage = '已取消'
      })
      mockInpaint.delete(id)
      const job = aiState(ctx.db).jobs.find((item) => item.id === id)
      if (!job) throw new AppError('JOB_NOT_FOUND', '任务不存在', id)
      return clone(job)
    },

    async deleteAIJob(id) {
      const state = aiState(ctx.db)
      const index = state.jobs.findIndex((item) => item.id === id)
      if (index < 0) throw new AppError('JOB_NOT_FOUND', '任务不存在', id)
      const job = state.jobs[index]!
      if (job.state === 'queued' || job.state === 'running') {
        throw new AppError('JOB_ACTIVE', '任务进行中，请先取消再删除')
      }
      state.jobs.splice(index, 1)
      mockInpaint.delete(id)
      ctx.commit()
      ctx.emitAIJobs()
    },

    async listAIJobs() {
      return clone(aiState(ctx.db).jobs)
    },

    async adoptAIJobImage(jobId, index, name, assetType = '') {
      const record = requireRecord(ctx.db)
      const job = aiState(ctx.db).jobs.find((item) => item.id === jobId)
      if (!job) throw new AppError('JOB_NOT_FOUND', '任务不存在', jobId)
      if (job.state !== 'done') throw new AppError('JOB_NOT_READY', '任务尚未完成，不能采用')
      if (job.mode === 'inpaint' && job.mapPurpose !== 'outpaint') {
        throw new AppError('INPAINT_ADOPT', '局部重绘的结果请在素材详情里采用为版本')
      }
      const image = job.images[index]
      if (!image) throw new AppError('JOB_NOT_READY', '生成结果序号超出范围')
      if (image.adoptedAssetId) {
        const existing = record.assets.find((asset) => asset.id === image.adoptedAssetId)
        if (existing) return clone(existing)
      }
      const now = nowISO()
      const id = newID()
      const asset: Asset = {
        schemaVersion: 1,
        id,
        name: name.trim() || job.name.trim() || `AI 素材 ${index + 1}`,
        // 采用时选定的类型优先；留空时沿用生成任务记下的类型。
        type: (ASSET_TYPES.includes(assetType as AssetType) ? assetType : job.assetType) as AssetType,
        tags: ['生成', 'AI'],
        status: 'draft',
        dimensions: { w: image.width, h: image.height },
        pivot: { x: Math.trunc(image.width / 2), y: Math.max(0, image.height - 1) },
        paletteId: record.session.project.settings.defaultPaletteId,
        questIds: [],
        license: 'generated',
        source: { kind: 'generated', provider: job.provider, workflow: 'ai-image' },
        currentVersion: '0001',
        versions: [
          {
            id: '0001',
            createdAt: now,
            hash: hashString(`${id}:${job.id}:${index}`).toString(16).padStart(8, '0').repeat(8),
            metaFile: 'versions/0001/meta.json',
            size: Math.round((image.url.length * 3) / 4),
          },
        ],
        createdAt: now,
        updatedAt: now,
      }
      record.assets.push(asset)
      record.thumbs = { ...record.thumbs, [asset.id]: image.url }
      image.adoptedAssetId = asset.id
      ctx.commit()
      ctx.emitAIJobs()
      return clone(asset)
    },

    async adoptAIJobSheet(request) {
      const record = requireRecord(ctx.db)
      const job = aiState(ctx.db).jobs.find((item) => item.id === request.jobId)
      if (!job) throw new AppError('JOB_NOT_FOUND', '任务不存在', request.jobId)
      if (job.state !== 'done') throw new AppError('JOB_NOT_READY', '任务尚未完成，不能采用')
      const image = job.images[request.index]
      if (!image) throw new AppError('JOB_NOT_READY', '生成结果序号超出范围')
      const columns = Math.min(16, Math.max(1, Math.trunc(request.columns || 1)))
      const rows = Math.min(16, Math.max(1, Math.trunc(request.rows || 1)))
      if (columns * rows > 64) throw new AppError('INVALID_SHEET', '一张精灵表最多 64 帧')
      const frameSize = Math.min(512, Math.max(8, Math.trunc(request.frameSize || 64)))
      const now = nowISO()
      const id = newID()
      const tags = ['生成', 'AI', ...request.tags.map((tag) => tag.trim()).filter(Boolean)]
      const asset: Asset = {
        schemaVersion: 1,
        id,
        name: request.name.trim() || job.name.trim() || 'AI 精灵表',
        type: request.assetType || job.assetType,
        tags,
        status: 'draft',
        dimensions: { w: frameSize + 2, h: frameSize + 2 },
        pivot: { x: Math.trunc((frameSize + 2) / 2), y: frameSize + 1 },
        paletteId: request.paletteId || record.session.project.settings.defaultPaletteId,
        questIds: [],
        license: 'generated',
        source: { kind: 'generated', provider: job.provider, workflow: 'ai-sheet' },
        animation: {
          fps: Math.min(60, Math.max(1, Math.trunc(request.fps || 8))),
          loop: true,
          tags: [...request.tags],
          frameWidth: frameSize + 2,
          frameHeight: frameSize + 2,
          frameCount: columns * rows,
          columns,
        },
        currentVersion: '0001',
        versions: [
          {
            id: '0001',
            createdAt: now,
            hash: hashString(`${id}:${job.id}:${request.index}:sheet`).toString(16).padStart(8, '0').repeat(8),
            metaFile: 'versions/0001/meta.json',
            size: Math.round((image.url.length * 3) / 4),
          },
        ],
        createdAt: now,
        updatedAt: now,
      }
      record.assets.push(asset)
      record.thumbs = { ...record.thumbs, [asset.id]: image.url }
      ctx.commit()
      return clone(asset)
    },

    onAIJobs(listener) {
      ctx.aiListeners.add(listener)
      return () => {
        ctx.aiListeners.delete(listener)
      }
    },
  }
}
