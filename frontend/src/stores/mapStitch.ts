import { computed, onScopeDispose, ref, watch } from 'vue'
import { defineStore } from 'pinia'
import { platform } from '../platform'
import { projectStyleNegative } from '../lib/promptGlossary'
import { useAppStore } from './app'
import { confirmDialog, createConfirmationController } from '../lib/dialogs'
import { createLocalPromptPreparation } from '../lib/localPromptPreparation'
import { readOutpaintPNG } from '../maps/outpaint'
import type { AIJob, AIJobRequest, AIProviderId, GameMap } from '../domain/types'
import type { MapStitchUpdate, MapStitchWorkspace } from '../maps/stitchTypes'

/** 工作区属于项目/地图，任务属于具体块和修订；不依赖当前路由和选中块。 */
export const useMapStitchStore = defineStore('map-stitch', () => {
  const app = useAppStore()
  const workspaces = ref<Record<string, MapStitchWorkspace>>({})
  const mapId = ref('')
  const error = ref('')
  const busy = ref(false)
  const current = computed(() => workspaces.value[mapId.value] ?? null)
  let epoch = 0
  let settling = false
  let resettle = false
  const processed = new Set<string>()
  const loading = new Set<string>()
  let recoveryRunning = false
  let recoveryAgain = false
  const promptPreparation = createLocalPromptPreparation()
  const generationConfirmation = createConfirmationController(confirmDialog)
  let preparationRevision = 0
  let disposed = false
  function preparationSignature() {
    return JSON.stringify({
      projectId: app.session?.project.id,
      path: app.session?.path,
      style: app.session?.project.settings.styleGuide,
      profile: app.session?.project.settings.generation,
      settings: app.aiSettings,
      mapId: mapId.value,
      workspaceId: current.value?.id,
      revision: current.value?.revision,
    })
  }
  function cancelPromptPreparation() {
    ++preparationRevision
    promptPreparation.cancel()
    generationConfirmation.cancel()
  }
  watch(preparationSignature, cancelPromptPreparation, { flush: 'sync' })
  onScopeDispose(() => {
    disposed = true
    ++preparationRevision
    promptPreparation.cancel()
    generationConfirmation.cancel()
  })

  function put(ws: MapStitchWorkspace) {
    workspaces.value = { ...workspaces.value, [ws.mapId]: ws }
  }
  function message(raw: unknown) { error.value = raw instanceof Error ? raw.message : String(raw) }
  async function load(id: string) {
    const token = epoch
    const ws = await platform.getMapStitch(id)
    if (token !== epoch) return null
    if (ws) put(ws)
    return ws
  }
  async function open(source: GameMap, center: () => Promise<string>) {
    if (busy.value) return false
    busy.value = true
    error.value = ''
    const token = epoch
    const sourcePath = app.session?.path
    try {
      mapId.value = source.id
      let ws = await load(source.id)
      if (ws?.blocks.some((block) => block.jobId)) throw new Error('该地图仍有拼接任务，请从进度窗口查看或取消后再建立新快照')
      // 旧草稿可能按小地图预算了过大的分块；没有已确认图片时自动按当前尺寸重排。
      if (
        ws &&
        !ws.applied &&
        ws.blocks.every((block) => !block.hasImage && !block.hasCandidate) &&
        ws.blocks.some((block) => block.width > 2048 || block.height > 2048)
      ) {
        ws = await platform.updateMapStitch(ws.mapId, ws.id, ws.revision, {
          action: 'layout',
          split: ws.split,
          overlapX: ws.overlapX,
          overlapY: ws.overlapY,
        })
        if (token !== epoch) return false
      }
      if (ws?.applied) {
        // 已采用的草稿以当前地图为新中心，不再要求用户手动确认或点「重新开始」。
        await platform.resetMapStitch(ws.mapId, ws.id, ws.revision)
        if (token !== epoch) return false
        const cleared = { ...workspaces.value }; delete cleared[source.id]; workspaces.value = cleared
        ws = null
      }
      if (!ws) {
        const png = await center()
        if (token !== epoch || app.session?.path !== sourcePath) return false
        await sourceUnchanged({ mapId: source.id, sourceVersion: await platform.getMapOutpaintVersion(source) } as MapStitchWorkspace)
        if (token !== epoch) return false
        const overlap = app.editorSettings?.stitchOverlap ?? 15
        ws = await platform.createMapStitch(await platform.loadMap(source.id), png, 4, overlap, overlap)
        // 新分块的默认羽化跟随设置；布局操作会重建空块，这里统一套用一次。
        const feather = app.editorSettings?.stitchFeather ?? 10
        if (feather !== 10) {
          for (const block of ws.blocks) {
            ws = await platform.updateMapStitch(ws.mapId, ws.id, ws.revision, {
              action: 'feather', blockId: block.id,
              feather: { top: feather, right: feather, bottom: feather, left: feather },
            })
          }
        }
      }
      if (token !== epoch) return false
      put(ws)
      return true
    } catch (raw) { message(raw); return false }
    finally { busy.value = false }
  }
  async function update(update: MapStitchUpdate) {
    const ws = current.value
    if (!ws || busy.value || settling || ws.applied) {
      error.value = ws?.applied ? '此草稿已采用，请存档后基于当前地图重新开始' : '拼接工作区正在处理，请稍后重试'
      return null
    }
    busy.value = true
    error.value = ''
    const token = epoch
    try {
      const next = await platform.updateMapStitch(ws.mapId, ws.id, ws.revision, update)
      if (token !== epoch) return null
      put(next)
      return next
    } catch (raw) { message(raw); return null }
    finally { busy.value = false }
  }
  async function reset() {
    const ws = current.value
    if (!ws || busy.value || settling || ws.blocks.some((block) => block.jobId)) return false
    const ok = await confirmDialog({ title: '重新建立拼接快照', message: '当前拼接草稿会移入项目存档；地图和已保存图片不会删除。下次打开将以当前地图重新建立中心图。', confirmText: '存档并重新开始' })
    if (!ok) return false
    busy.value = true
    const token = epoch
    try {
      await platform.resetMapStitch(ws.mapId, ws.id, ws.revision)
      if (token !== epoch) return false
      const next = { ...workspaces.value }; delete next[ws.mapId]; workspaces.value = next
      return true
    } catch (raw) { message(raw); return false }
    finally { busy.value = false }
  }
  function workspaceChanged(ws: MapStitchWorkspace): boolean {
    const latest = workspaces.value[ws.mapId]
    return !latest || latest.id !== ws.id || latest.revision !== ws.revision
  }
  async function sourceUnchanged(ws: MapStitchWorkspace) {
    const source = await platform.loadMap(ws.mapId)
    if (await platform.getMapOutpaintVersion(source) !== ws.sourceVersion) throw new Error('来源地图或图集已变化，请存档草稿并基于当前地图重新开始拼接')
  }
  async function generate(blockId: string, provider: AIProviderId, prompt: string) {
    const ws = current.value ? JSON.parse(JSON.stringify(current.value)) as MapStitchWorkspace : null
    if (!ws || busy.value || settling || ws.applied || Object.values(workspaces.value).some((entry) => entry.blocks.some((block) => block.jobId))) {
      error.value = '请先完成当前拼接任务或候选确认'; return null
    }
    const block = ws.blocks.find((entry) => entry.id === blockId)
    if (!block || block.hasCandidate) { error.value = '请先确认或丢弃该块已有候选'; return null }
    busy.value = true
    app.mapStitchBusy = true
    error.value = ''
    const token = epoch
    const revision = preparationRevision
    const signature = preparationSignature()
    const negativePrompt = projectStyleNegative(app.session?.project.settings.styleGuide)
    const model = app.aiSettings?.openai.editModel || app.aiSettings?.openai.model || '自动匹配'
    const isCurrent = () => !disposed && token === epoch && revision === preparationRevision && signature === preparationSignature() && !workspaceChanged(ws)
    try {
      if (app.session) {
        await app.saveNow()
        if (!isCurrent()) return null
        if (app.error || app.saveState !== 'saved') throw app.error || new Error('项目尚未保存，请重试')
      }
      await sourceUnchanged(ws)
      if (!isCurrent()) return null
      const frames = await platform.getMapStitchTemplate(ws.mapId, ws.id, ws.revision, blockId)
      if (!isCurrent()) return null
      if (frames.width < 64 || frames.height < 64 || frames.width > 2048 || frames.height > 2048) throw new Error('单块生成尺寸须为 64–2048px；请选择更细的分块布局')
      const request: AIJobRequest = {
        provider, mode: 'inpaint', prompt, negativePrompt,
        width: frames.width, height: frames.height, count: 1, seed: 0, assetType: 'tile', name: `${ws.sourceMap.name} 拼接分块`,
        baseImage: frames.base, mask: frames.mask, mapId: ws.mapId, mapPurpose: 'stitch',
        stitchWorkspaceId: ws.id, stitchBlockId: blockId, stitchRevision: ws.revision,
      }
      let preview = { prompt, negative: negativePrompt }
      if (provider === 'comfyui') {
        const prepared = await promptPreparation.prepare({ prompt, negativePrompt, mode: 'inpaint' }, isCurrent)
        if (!prepared || !isCurrent()) return null
        request.preparedPromptId = prepared.preparedId
        preview = { prompt: prepared.prompt, negative: prepared.negative }
      }
      const ok = await generationConfirmation.confirm(provider === 'comfyui'
        ? { title: '发送拼接分块到本地 ComfyUI', message: '只把所选分块的参考图、蒙版和下列内容交给本机 ComfyUI，不上传网络。', detail: `模型：SDXL（本地）\n尺寸：${frames.width}×${frames.height}\n提示词：${preview.prompt}\n负面提示词：${preview.negative || '（空）'}`, confirmText: '开始生成' }
        : { title: '发送拼接分块到云 API', message: '只发送所选分块的参考图、蒙版和提示词，可能产生费用；不发送项目文件或本地路径。', detail: `模型：${model}\n尺寸：${frames.width}×${frames.height}\n提示词：${prompt}\n负面提示词：${negativePrompt || '（空）'}`, confirmText: '发送请求' })
      if (!ok || !isCurrent()) return null
      await sourceUnchanged(ws)
      if (!isCurrent()) return null
      const job = await app.submitAIJob(request)
      if (!job) throw app.error || new Error('生成请求未提交，原块仍保留')
      if (!isCurrent()) { await app.cancelAIJob(job.id); return null }
      try {
        const bound = await platform.updateMapStitch(ws.mapId, ws.id, ws.revision, { action: 'bindJob', blockId, jobId: job.id, jobRevision: ws.revision })
        if (token === epoch) put(bound)
      } catch (raw) {
        // 提交已成功但绑定失败：任务仍可从进度窗口查看，绝不把它绑定到新工作区。
        await app.cancelAIJob(job.id)
        throw raw
      }
      return job
    } catch (raw) { if (isCurrent()) message(raw); return null }
    finally { promptPreparation.release(); busy.value = false; app.mapStitchBusy = false; void settle() }
  }
  async function jobPNG(job: AIJob): Promise<string> {
    const url = job.images[0]?.url
    if (!url) throw new Error('任务未返回图片；原分块仍保留')
    if (platform.kind !== 'mock') return readOutpaintPNG(url)
    // mock 的 SVG 仅用于浏览器演练，不承担原生合成或像素一致性验收。
    return new Promise((resolve, reject) => {
      const image = new Image()
      image.onload = () => {
        const canvas = document.createElement('canvas'); canvas.width = job.width; canvas.height = job.height
        const ctx = canvas.getContext('2d')
        if (!ctx) { reject(new Error('浏览器无法解码模拟图片')); return }
        ctx.imageSmoothingEnabled = false; ctx.drawImage(image, 0, 0, canvas.width, canvas.height)
        resolve(canvas.toDataURL('image/png'))
      }
      image.onerror = () => reject(new Error('无法读取模拟结果'))
      image.src = url
    })
  }
  async function settle() {
    if (busy.value || settling) { resettle = true; return }
    settling = true
    const token = epoch
    try {
      for (const ws of Object.values(workspaces.value)) {
        for (const block of ws.blocks) {
          if (!block.jobId) continue
          const job = app.aiJobs.find((entry) => entry.id === block.jobId)
          if (!job) {
            // 队列记录丢失时解除孤立绑定，保留已确认图片；不能永久锁住工作区。
            try { put(await platform.updateMapStitch(ws.mapId, ws.id, ws.revision, { action: 'unbindJob', blockId: block.id, jobId: block.jobId, jobRevision: block.jobRevision })) } catch (raw) { message(raw) }
            continue
          }
          if (!['done', 'failed', 'canceled'].includes(job.state) || processed.has(job.id)) continue
          if (job.mapId !== ws.mapId || job.stitchWorkspaceId !== ws.id || job.stitchBlockId !== block.id || job.stitchRevision !== block.jobRevision) {
            processed.add(job.id); error.value = '任务与拼接块的版本不匹配，已保留结果；不会覆盖当前分块'; continue
          }
          app.mapStitchBusy = true
          try {
            const update: MapStitchUpdate = job.state === 'done'
              ? { action: 'upload', blockId: block.id, jobId: job.id, jobRevision: block.jobRevision, imageDataURL: await jobPNG(job) }
              : { action: 'unbindJob', blockId: block.id, jobId: job.id, jobRevision: block.jobRevision }
            if (token !== epoch) return
            const next = await platform.updateMapStitch(ws.mapId, ws.id, ws.revision, update)
            if (token !== epoch) return
            processed.add(job.id); put(next)
            if (job.state !== 'done') error.value = `${job.error || '生成已取消'}；原分块仍保留`
          } catch (raw) { processed.add(job.id); message(raw) }
          finally { app.mapStitchBusy = false }
        }
      }
    } finally {
      settling = false
      if (resettle) { resettle = false; queueMicrotask(() => { void settle() }) }
    }
  }
  async function recover(refreshQueue = false) {
    if (recoveryRunning) { recoveryAgain = true; return }
    recoveryRunning = true
    const token = epoch
    try {
      if (refreshQueue) { await app.refreshAIJobs(); if (token !== epoch) return }
      const ids = new Set([
        ...app.aiJobs.filter((job) => job.mapPurpose === 'stitch' && job.mapId).map((job) => job.mapId!),
        ...Object.values(workspaces.value).filter((ws) => ws.blocks.some((block) => block.jobId)).map((ws) => ws.mapId),
      ])
      for (const id of ids) {
        if (token !== epoch) return
        if (workspaces.value[id] || loading.has(id)) continue
        loading.add(id)
        try { await load(id) } catch (raw) { message(raw) } finally { loading.delete(id) }
      }
      if (token === epoch) await settle()
    } finally {
      recoveryRunning = false
      if (recoveryAgain) { recoveryAgain = false; queueMicrotask(() => { void recover() }) }
    }
  }
  async function retryResults() { processed.clear(); await recover(true) }
  async function apply() {
    const ws = current.value
    if (!ws || busy.value || settling || ws.applied || ws.blocks.some((block) => block.jobId || block.hasCandidate)) return null
    busy.value = true; app.mapStitchBusy = true; error.value = ''
    const token = epoch
    try {
      await sourceUnchanged(ws)
      if (token !== epoch || workspaceChanged(ws)) return null
      const result = await platform.applyMapStitch(ws.mapId, ws.id, ws.revision)
      if (token !== epoch) return null
      const maps = await platform.listMaps(), assets = await platform.listAssets()
      if (token !== epoch) return null
      app.maps = maps; app.assets = assets
      await load(ws.mapId)
      return token === epoch ? result : null
    } catch (raw) { message(raw); return null }
    finally { busy.value = false; app.mapStitchBusy = false }
  }
  watch(() => app.session?.path, (path) => {
    ++epoch; workspaces.value = {}; mapId.value = ''; error.value = ''; processed.clear(); loading.clear()
    if (path) void recover(true)
  }, { immediate: true })
  watch(() => app.aiJobs, () => { void recover() })
  watch(workspaces, () => { void settle() })
  return { current, mapId, workspaces, error, busy, open, load, update, generate, reset, apply, retryResults, cancelPromptPreparation }
})
