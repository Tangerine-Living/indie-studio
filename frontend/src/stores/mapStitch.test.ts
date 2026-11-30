import { flushPromises } from '@vue/test-utils'
import { createPinia, disposePinia, setActivePinia, type Pinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useAppStore } from './app'
import { useMapStitchStore } from './mapStitch'
import { platform } from '../platform'
import { confirmDialog } from '../lib/dialogs'
import type { AIJob, LocalPromptInput, PreparedLocalPrompt } from '../domain/types'
import type { MapStitchWorkspace } from '../maps/stitchTypes'

vi.mock('../lib/dialogs', async (original) => ({ ...await original<object>(), confirmDialog: vi.fn() }))
let pinia: Pinia
beforeEach(() => {
  pinia = createPinia()
  setActivePinia(pinia)
  vi.mocked(confirmDialog).mockReset().mockResolvedValue(true)
})
afterEach(() => { disposePinia(pinia); vi.restoreAllMocks(); vi.clearAllMocks() })

async function setup() {
  const app = useAppStore()
  await app.boot()
  await app.openProject(app.recent[0]!.path)
  await app.loadAISettings()
  app.aiJobs = []
  vi.spyOn(app, 'refreshAIJobs').mockResolvedValue(undefined)
  const sourceMap = await platform.loadMap(app.maps[0]!.id)
  const workspace: MapStitchWorkspace = {
    schemaVersion: 1, id: 'stitch-workspace', mapId: sourceMap.id,
    sourceVersion: 'source-v1', sourceMap, revision: 2, split: 4, overlapX: 15, overlapY: 15,
    blocks: [{ id: 'north', x: 0, y: 0, width: 512, height: 512, hasImage: false, hasCandidate: false,
      feather: { top: 10, right: 10, bottom: 10, left: 10 } }],
  }
  vi.spyOn(platform, 'loadMap').mockResolvedValue(sourceMap)
  const version = vi.spyOn(platform, 'getMapOutpaintVersion').mockResolvedValue('source-v1')
  vi.spyOn(platform, 'getMapStitchTemplate').mockResolvedValue({ width: 512, height: 512, base: 'private-base-png', mask: 'private-mask-png' })
  const bind = vi.spyOn(platform, 'updateMapStitch').mockImplementation(async () => ({ ...workspace, revision: 3 }))
  let input: LocalPromptInput = { prompt: '', negativePrompt: '' }
  const prepared = (translated: boolean): PreparedLocalPrompt => ({
    preparedId: 'stitch-prepared', originalPrompt: input.prompt.trim(), originalNegative: input.negativePrompt.trim(),
    effectivePrompt: input.prompt, effectiveNegative: input.negativePrompt,
    prompt: translated ? 'extend the forest north' : input.prompt,
    negative: translated ? 'no writing' : input.negativePrompt,
    needsTranslation: !translated, source: translated ? 'api' : 'dictionary',
    textTarget: { baseUrl: 'http://text.invalid', model: 'test-text' },
    expiresAt: new Date(Date.now() + 60_000).toISOString(),
  })
  const prepare = vi.spyOn(platform, 'prepareLocalPrompt').mockImplementation(async (value) => { input = value; return prepared(false) })
  const translate = vi.spyOn(platform, 'translatePreparedPrompt').mockImplementation(async () => prepared(true))
  const cancel = vi.spyOn(platform, 'cancelPreparedPrompt').mockResolvedValue(undefined)
  const submit = vi.spyOn(app, 'submitAIJob').mockImplementation(async (request) => ({ ...request, id: 'stitch-job', state: 'queued', progress: 0, stage: '', images: [], createdAt: '', updatedAt: '' } as AIJob))
  const stitch = useMapStitchStore()
  await flushPromises()
  stitch.workspaces = { [workspace.mapId]: workspace }
  stitch.mapId = workspace.mapId
  await flushPromises()
  return { app, stitch, workspace, prepare, translate, cancel, submit, prepared, bind, version }
}

describe('map stitch local prompt preparation', () => {
  it('does not send project default negatives without an explicit style', async () => {
    const { app, stitch, prepare, submit } = await setup()
    app.patchSettings({ styleGuide: { ...app.session!.project.settings.styleGuide, stylePrompt: '', negativePrompt: 'must not silently send' } })
    await stitch.generate('north', 'comfyui', '向北延伸森林')
    expect(prepare).toHaveBeenCalledWith({ prompt: '向北延伸森林', negativePrompt: '', mode: 'inpaint' })
    expect(submit).toHaveBeenCalledWith(expect.objectContaining({ negativePrompt: '' }))
  })
  it('prepares only original text and style negative, then confirms English before submitting the bound id', async () => {
    const { app, stitch, prepare, submit, bind } = await setup()
    app.patchSettings({ styleGuide: { ...app.session!.project.settings.styleGuide, stylePrompt: 'pixel art' } })
    const negativePrompt = app.session!.project.settings.styleGuide.negativePrompt || ''
    await stitch.generate('north', 'comfyui', '向北延伸森林')
    expect(prepare).toHaveBeenCalledWith({ prompt: '向北延伸森林', negativePrompt, mode: 'inpaint' })
    expect(confirmDialog).toHaveBeenLastCalledWith(expect.objectContaining({
      title: '发送拼接分块到本地 ComfyUI', detail: expect.stringContaining('提示词：extend the forest north\n负面提示词：no writing'),
    }))
    expect(submit).toHaveBeenCalledWith(expect.objectContaining({ prompt: '向北延伸森林', negativePrompt, preparedPromptId: 'stitch-prepared', baseImage: 'private-base-png', mask: 'private-mask-png', stitchRevision: 2 }))
    expect(bind).toHaveBeenCalledWith(expect.any(String), 'stitch-workspace', 2, expect.objectContaining({ action: 'bindJob', jobId: 'stitch-job' }))
  })

  it('does not submit after cancellation of the final local generation confirmation', async () => {
    const { stitch, submit, cancel } = await setup()
    vi.mocked(confirmDialog).mockResolvedValueOnce(true).mockResolvedValueOnce(true).mockResolvedValueOnce(false)
    expect(await stitch.generate('north', 'comfyui', '向北延伸森林')).toBeNull()
    expect(submit).not.toHaveBeenCalled()
    expect(cancel).toHaveBeenCalledWith('stitch-prepared')
  })

  it.each(['workspace', 'map', 'project', 'style'] as const)('discards late translations when %s changes', async (change) => {
    const { app, stitch, workspace, submit, translate, prepared, cancel } = await setup()
    let finish!: (value: PreparedLocalPrompt) => void
    translate.mockImplementationOnce(() => new Promise((resolve) => { finish = resolve }))
    const pending = stitch.generate('north', 'comfyui', '向北延伸森林')
    await flushPromises()
    expect(finish).toBeTypeOf('function')
    if (change === 'workspace') stitch.workspaces = { [workspace.mapId]: { ...workspace, revision: 9 } }
    if (change === 'map') stitch.mapId = 'another-map'
    if (change === 'project') app.session = { ...app.session!, project: { ...app.session!.project, id: 'another-project' } }
    if (change === 'style') app.patchSettings({ generation: { trigger: 'new-project-trigger' } })
    finish(prepared(true))
    expect(await pending).toBeNull()
    expect(submit).not.toHaveBeenCalled()
    expect(cancel).toHaveBeenCalledWith('stitch-prepared')
    expect(confirmDialog).toHaveBeenCalledTimes(1)
  })

  it('rechecks the source after confirmation and stops if it changed while confirming', async () => {
    const { stitch, version, submit } = await setup()
    version.mockResolvedValueOnce('source-v1').mockResolvedValueOnce('changed-source')
    expect(await stitch.generate('north', 'comfyui', '向北延伸森林')).toBeNull()
    expect(submit).not.toHaveBeenCalled()
    expect(stitch.error).toContain('来源地图或图集已变化')
  })

  it('checks the workspace again after the second asynchronous source check', async () => {
    const { stitch, workspace, version, submit } = await setup()
    version.mockResolvedValueOnce('source-v1').mockImplementationOnce(async () => {
      stitch.workspaces = { [workspace.mapId]: { ...workspace, revision: 10 } }
      return 'source-v1'
    })
    expect(await stitch.generate('north', 'comfyui', '向北延伸森林')).toBeNull()
    expect(submit).not.toHaveBeenCalled()
  })

  it('keeps cloud text unchanged and allows canceling before upload without preparing translation', async () => {
    const { stitch, prepare, submit } = await setup()
    vi.mocked(confirmDialog).mockResolvedValueOnce(false)
    expect(await stitch.generate('north', 'openai', '向北延伸森林')).toBeNull()
    expect(prepare).not.toHaveBeenCalled()
    expect(confirmDialog).toHaveBeenLastCalledWith(expect.objectContaining({ title: '发送拼接分块到云 API', detail: expect.stringContaining('向北延伸森林') }))
    expect(submit).not.toHaveBeenCalled()
  })
})
