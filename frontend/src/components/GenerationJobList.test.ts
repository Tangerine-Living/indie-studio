import { mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { describe, expect, it } from 'vitest'
import GenerationJobList from './GenerationJobList.vue'
import type { AIJob } from '../domain/types'

function job(overrides: Partial<AIJob> = {}): AIJob {
  return {
    id: 'job-1',
    provider: 'comfyui',
    state: 'done',
    progress: 100,
    stage: '完成',
    prompt: '像素风游戏特效序列 4 帧横向排列',
    negativePrompt: '',
    width: 768,
    height: 512,
    count: 1,
    seed: 96198445,
    assetType: 'fx',
    name: '',
    images: [{ index: 0, file: '000.png', url: 'data:image/png;base64,AA==', width: 768, height: 512 }],
    createdAt: '2026-11-30T00:00:00Z',
    updatedAt: '2026-11-30T00:00:00Z',
    ...overrides,
  }
}

function mountList(jobs: AIJob[]) {
  return mount(GenerationJobList, { props: { jobs }, global: { plugins: [createPinia()] } })
}

describe('generation job card', () => {
  it('keeps the prompt out of the header and shows it as the gray line below', () => {
    const wrapper = mountList([job()])
    const article = wrapper.find('article')
    const header = article.element.firstElementChild as HTMLElement
    expect(header.textContent).not.toContain('像素风游戏特效序列')
    const lines = article.findAll('p')
    const promptLine = lines.find((line) => line.text().includes('像素风游戏特效序列'))
    expect(promptLine).toBeTruthy()
    expect(promptLine!.classes().join(' ')).toContain('text-faint')
  })

  it('shows the user-written name in the header and the prompt below', () => {
    const wrapper = mountList([job({ name: '爆炸特效' })])
    const article = wrapper.find('article')
    expect((article.element.firstElementChild as HTMLElement).textContent).toContain('爆炸特效')
    expect(article.text()).toContain('像素风游戏特效序列')
  })

  it('does not duplicate the prompt when it equals the name', () => {
    const wrapper = mountList([job({ name: '像素风游戏特效序列 4 帧横向排列' })])
    const text = wrapper.text()
    expect(text.split('像素风游戏特效序列').length - 1).toBe(1)
  })
})
