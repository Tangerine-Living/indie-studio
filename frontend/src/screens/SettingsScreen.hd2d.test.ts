import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, expect, it, vi } from 'vitest'
import SettingsScreen from './SettingsScreen.vue'
import StyleTemplateGrid from '../components/StyleTemplateGrid.vue'
import { ASSET_STYLES } from '../lib/assetStyles'
import { clearViewState } from '../lib/viewState'
import { useAppStore } from '../stores/app'
import i18n from '../i18n'

let wrapper: ReturnType<typeof mount> | null = null
afterEach(() => { wrapper?.unmount(); wrapper = null; vi.restoreAllMocks(); clearViewState() })
it('sets style identity from Settings, preserves it on numeric/outline edits, and removes it on anchor edits or clear', async () => {
  clearViewState()
  const pinia = createPinia()
  const store = useAppStore(pinia)
  await store.boot(); await store.openProject(store.recent[0]!.path)
  wrapper = mount(SettingsScreen, { global: { plugins: [pinia, i18n] } })
  await flushPromises()
  await wrapper.findAll('button').find((button) => button.text().trim() === '风格指南')!.trigger('click')
  await flushPromises()
  const grid = wrapper.findComponent(StyleTemplateGrid)
  const hd2d = ASSET_STYLES.find((style) => style.id === 'hd2d')!
  grid.vm.$emit('pick', hd2d); await flushPromises()
  expect(store.session!.project.settings.styleGuide.styleId).toBe('hd2d')
  await wrapper.findAll('input[type="number"]').find((input) => input.attributes('max') === '64')!.setValue(50)
  await wrapper.find('select').setValue('1px-dark')
  expect(store.session!.project.settings.styleGuide).toMatchObject({ styleId: 'hd2d', maxColors: 50, outline: '1px-dark' })
  await wrapper.find('textarea').setValue('custom pixel material')
  expect(store.session!.project.settings.styleGuide).not.toHaveProperty('styleId')
  grid.vm.$emit('pick', hd2d); await flushPromises()
  grid.vm.$emit('clear'); await flushPromises()
  expect(store.session!.project.settings.styleGuide).not.toHaveProperty('styleId')
  expect(store.session!.project.settings.styleGuide).toMatchObject({ stylePrompt: '', negativePrompt: '', maxColors: 40 })
})
