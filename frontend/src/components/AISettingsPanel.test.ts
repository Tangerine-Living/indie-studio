import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, describe, expect, it, vi } from 'vitest'
import AISettingsPanel from './AISettingsPanel.vue'
import { useAppStore } from '../stores/app'

let wrapper: VueWrapper | undefined

afterEach(() => {
  wrapper?.unmount()
  wrapper = undefined
  vi.restoreAllMocks()
})

async function setup() {
  const pinia = createPinia()
  const store = useAppStore(pinia)
  await store.loadAISettings()
  const settings = store.aiSettings!
  await store.saveAISettings({
    ...settings,
    openai: { ...settings.openai, editProvider: 'shared', editModel: '', editClearKey: true },
  })
  wrapper = mount(AISettingsPanel, { global: { plugins: [pinia] } })
  await flushPromises()
  return { store, pinia }
}

function field(label: string) {
  return wrapper!.findAll('label').find((node) => node.find('.pb-label').exists() && node.find('.pb-label').text() === label)!.find('input')
}

async function selectEditMode(label: string) {
  const group = wrapper!.find('[aria-label="编辑接口来源"]')
  await group.findAll('button').find((button) => button.text() === label)!.trigger('click')
  await flushPromises()
}

async function save() {
  await wrapper!.findAll('button').find((button) => button.text() === '保存 AI 设置')!.trigger('click')
  await flushPromises()
}

describe('editing model interface settings', () => {
  it('shows the model but hides independent credentials in shared mode', async () => {
    await setup()
    expect(wrapper!.find('[aria-label="编辑接口来源"] button[aria-pressed="true"]').text()).toBe('沿用图像接口')
    expect(field('编辑模型').exists()).toBe(true)
    expect(wrapper!.text()).not.toContain('编辑接口地址')
    expect(wrapper!.text()).not.toContain('编辑 API Key')
    await selectEditMode('独立接口')
    expect(field('编辑接口地址').exists()).toBe(true)
    expect(field('编辑 API Key').attributes('type')).toBe('password')
  })

  it('persists independent mode and preserves saved credentials across shared mode', async () => {
    const { store, pinia } = await setup()
    await selectEditMode('独立接口')
    await field('编辑模型').setValue('edit-model')
    await field('编辑接口地址').setValue('https://edit.example.com/v1/')
    await field('编辑 API Key').setValue('edit-test-key')
    await save()
    expect(store.aiSettings!.openai).toMatchObject({
      editProvider: 'own', editModel: 'edit-model', editBaseUrl: 'https://edit.example.com/v1', editHasKey: true,
    })
    expect(field('编辑 API Key').element).toHaveProperty('value', '')
    expect(JSON.stringify(store.aiSettings)).not.toContain('edit-test-key')

    wrapper!.unmount()
    wrapper = mount(AISettingsPanel, { global: { plugins: [pinia] } })
    await flushPromises()
    expect(wrapper.find('[aria-label="编辑接口来源"] button[aria-pressed="true"]').text()).toBe('独立接口')
    expect(field('编辑接口地址').element).toHaveProperty('value', 'https://edit.example.com/v1')

    await selectEditMode('沿用图像接口')
    await save()
    expect(store.aiSettings!.openai).toMatchObject({ editProvider: 'shared', editHasKey: true })
    expect(wrapper.text()).not.toContain('编辑接口地址')
    await selectEditMode('独立接口')
    await save()
    expect(store.aiSettings!.openai).toMatchObject({ editProvider: 'own', editBaseUrl: 'https://edit.example.com/v1', editHasKey: true })
  })

  it('discards pending key replacement and clearing when switching to shared', async () => {
    const { store } = await setup()
    await selectEditMode('独立接口')
    await field('编辑接口地址').setValue('https://edit.example.com/v1')
    await field('编辑 API Key').setValue('unsaved-edit-key')
    const clear = wrapper!.findAll('label').find((node) => node.text().includes('清除已保存的编辑 API Key'))!
    await clear.find('input').setValue(true)
    await selectEditMode('沿用图像接口')
    const spy = vi.spyOn(store, 'saveAISettings')
    await save()
    expect(spy).toHaveBeenCalledWith(expect.objectContaining({
      openai: expect.objectContaining({ editProvider: 'shared', editApiKey: '', editClearKey: false }),
    }))
    expect(store.aiSettings!.openai.editHasKey).toBe(false)
  })
})
