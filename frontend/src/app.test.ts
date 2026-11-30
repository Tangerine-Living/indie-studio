import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { VueWrapper } from '@vue/test-utils'
import App from './App.vue'
import i18n from './i18n'
import { useAppStore } from './stores/app'
import { useDraftsStore } from './stores/drafts'
import { clearViewState } from './lib/viewState'
import { platform } from './platform'

/**
 * 冒烟测试：用浏览器 mock 平台挂载真实应用。它们
 * 能捕获 vue-tsc 看不到的运行时模板错误，并遍历每条路由。
 */
async function bootApp() {
  const pinia = createPinia()
  useDraftsStore(pinia).reset()
  // 视图存档按会话保存，用例之间必须互相隔离。
  clearViewState()
  const wrapper = mount(App, {
    global: { plugins: [pinia, i18n] },
    attachTo: document.body,
  })
  await flushPromises()
  const store = useAppStore(pinia)
  return { wrapper, store }
}

async function openDemo(store: ReturnType<typeof useAppStore>) {
  const demo = store.recent.find((project) => project.name === '小镇广场') ?? store.recent[0]
  expect(demo).toBeTruthy()
  const ok = await store.openProject(demo.path)
  expect(ok).toBe(true)
  await flushPromises()
}

/** 与真实聊天接口一样，mock 文本模型也需要一个已保存的密钥。 */
async function enableMockAI(store: ReturnType<typeof useAppStore>) {
  const saved = await store.saveAISettings({
    defaultProvider: 'openai',
    comfy: {
      baseUrl: 'http://127.0.0.1:8188',
    },
    openai: {
      baseUrl: 'https://api.openai.com/v1',
      model: 'gpt-image-1',
      textModel: 'gpt-4o-mini',
      size: '1024x1024',
      apiKey: 'sk-test',
    },
  })
  expect(saved).toBeTruthy()
}

/** 按标签打开设置中某个带页签的分区。 */
async function openSettingsTab(
  wrapper: ReturnType<typeof mount>,
  label: string,
) {
  const tab = wrapper.findAll('button').find((button) => button.text() === label)
  expect(tab).toBeTruthy()
  await tab!.trigger('click')
  await flushPromises()
}

/** 地图属性栏按页签分组；测试先切到要检查的页签。 */
async function openMapInspectorTab(label: string) {
  await flushPromises()
  const tab = Array.from(document.querySelectorAll('[role="tab"]')).find(
    (element) => element.textContent?.trim() === label,
  )
  expect(tab).toBeTruthy()
  ;(tab as HTMLElement).click()
  await flushPromises()
}

/** mock 文本调用会在 250 毫秒后完成；先等它结束再断言。 */
async function settleAIText() {
  await new Promise((resolve) => setTimeout(resolve, 300))
  await flushPromises()
}

/** 只有文件头的 PNG，mock 从它读取尺寸（没有真实像素）。 */
function pngDataURL(width: number, height: number): string {
  const bytes = new Uint8Array(24)
  bytes.set([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a], 0)
  bytes[16] = (width >>> 24) & 0xff
  bytes[17] = (width >>> 16) & 0xff
  bytes[18] = (width >>> 8) & 0xff
  bytes[19] = width & 0xff
  bytes[20] = (height >>> 24) & 0xff
  bytes[21] = (height >>> 16) & 0xff
  bytes[22] = (height >>> 8) & 0xff
  bytes[23] = height & 0xff
  return `data:image/png;base64,${btoa(String.fromCharCode(...bytes))}`
}

/** 应用自管的对话框宿主渲染到 body，而不是包裹层内部。 */
function activeDialog(): HTMLElement | null {
  return document.querySelector<HTMLElement>('[role="dialog"]')
}

async function clickDialogButton(label: string) {
  const dialogs = Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"]')).reverse()
  for (const dialog of dialogs) {
    const target = Array.from(dialog.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === label,
    )
    if (target) {
      target.click()
      await flushPromises()
      return
    }
  }
  expect.fail(`${label} button in dialog`)
}

let mounted: VueWrapper | null = null

afterEach(() => {
  mounted?.unmount()
  mounted = null
  document.body.innerHTML = ''
})

describe('Indie Studio app', () => {
  it('boots the picker and lists the seeded demo project', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    expect(store.status).toBe('ready')
    expect(store.recent.length).toBeGreaterThan(0)
    expect(wrapper.text()).toContain('新建项目')
    expect(wrapper.text()).toContain('小镇广场')
  })

  it('creates a blank project from the picker and opens an empty workspace', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    if (store.session) {
      await store.closeProject()
      await flushPromises()
    }

    await wrapper
      .findAll('button')
      .find((button) => button.text().trim() === '新建项目')!
      .trigger('click')
    await flushPromises()
    const dialog = activeDialog()!
    const name = dialog.querySelectorAll('input')[0] as HTMLInputElement
    // 新项目一开始没有名称；模板选择器不应自动填入。
    expect(name.value).toBe('')
    name.value = '空白测试'
    name.dispatchEvent(new Event('input', { bubbles: true }))
    const parent = dialog.querySelectorAll('input')[1] as HTMLInputElement
    parent.value = 'C:\\Work'
    parent.dispatchEvent(new Event('input', { bubbles: true }))
    await flushPromises()
    expect(dialog.textContent).toContain('C:\\Work\\空白测试')
    // 默认模板是空白的，摘要随所选模板变化。
    expect(dialog.textContent).toContain('只创建 project.json')

    const town = Array.from(dialog.querySelectorAll('button')).find((button) =>
      button.textContent?.includes('小镇广场'),
    )
    town!.click()
    await flushPromises()
    expect(dialog.textContent).toContain('示例任务、草地占位素材')

    const blank = Array.from(dialog.querySelectorAll('button')).find((button) =>
      button.textContent?.includes('空白项目'),
    )
    blank!.click()
    await flushPromises()
    const create = Array.from(dialog.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === '创建项目',
    )
    create!.click()
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 30))
    await flushPromises()

    expect(store.session?.project.name).toBe('空白测试')
    expect(store.session?.project.settings.template).toBe('blank')
    expect(store.quests).toHaveLength(0)
    expect(store.assets).toHaveLength(0)
    expect(store.tables).toHaveLength(0)
    expect(wrapper.text()).toContain('还没有素材')
  })

  it('opens the demo project and renders every route', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)

    expect(wrapper.text()).toContain('素材总数')

    const routes = [
      ['quests', '任务'],
      ['lore', '设定'],
      ['tables', '数值表'],
      ['assets', '素材库'],
      ['generate', '提交到队列'],
      ['maps', '行走预览'],
      ['settings', '风格指南'],
      ['dashboard', '任务进展'],
    ] as const

    for (const [route, text] of routes) {
      store.setRoute(route)
      await flushPromises()
      expect(wrapper.text(), route).toContain(text)
    }
  })

  it('pins the shell to the viewport and scrolls long screens inside it', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    // body 的 overflow 是 hidden；外壳必须自己管理视口高度，否则较高的
    // 屏幕会被裁剪掉，而不是滚动显示。
    expect(wrapper.element.classList.contains('h-screen')).toBe(true)
    await openDemo(store)
    store.setRoute('generate')
    await flushPromises()
    expect(wrapper.find('main').classes()).toContain('overflow-y-auto')
  })

  it('opens the command palette, searches and focuses a quest', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true }))
    await flushPromises()
    expect(document.querySelector('[aria-label="命令面板"]')).toBeTruthy()
    expect(document.querySelector('input[aria-label="命令面板搜索"]')).toBeTruthy()

    const input = document.querySelector<HTMLInputElement>('input[aria-label="命令面板搜索"]')
    expect(input).toBeTruthy()
    input!.value = '草地瓦片'
    input!.dispatchEvent(new Event('input'))
    await flushPromises()

    const palette = document.querySelector('[aria-label="命令面板"]')!
    const result = Array.from(palette.querySelectorAll('button')).find((button) =>
      button.textContent?.includes('草地瓦片 16 变体'),
    )
    expect(result).toBeTruthy()
    result!.click()
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 30))
    await flushPromises()

    expect(document.querySelector('[aria-label="命令面板"]')).toBeNull()
    expect(store.route).toBe('quests')
    expect(document.body.textContent).toContain('编辑任务')
  })

  it('replays the onboarding guide from the command palette', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true }))
    await flushPromises()
    const input = document.querySelector<HTMLInputElement>('input[aria-label="命令面板搜索"]')
    expect(input).toBeTruthy()
    input!.value = '引导'
    input!.dispatchEvent(new Event('input'))
    await flushPromises()

    const command = Array.from(
      document.querySelectorAll<HTMLButtonElement>('[aria-label="命令面板"] button'),
    ).find((button) => button.textContent?.includes('重新查看新手引导'))
    expect(command).toBeTruthy()
    command!.click()
    await flushPromises()

    const guide = () => document.querySelector('[aria-labelledby="onboarding-title"]')
    expect(guide()).toBeTruthy()
    expect(guide()?.textContent).toContain('1/3')

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await flushPromises()
    expect(guide()).toBeNull()
  })

  it('edits a setting, saves it manually and lists the entries that reference it', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('lore')
    await flushPromises()

    expect(store.entities.map((entity) => entity.name)).toEqual(
      expect.arrayContaining(['小镇广场', '旅人']),
    )

    const entry = wrapper
      .findAll('button')
      .find((button) => button.text().includes('小镇广场') && button.text().includes('定稿'))
    expect(entry).toBeTruthy()
    await entry!.trigger('click')
    await flushPromises()

    const name = wrapper.find('input[aria-label="设定名称"]')
    expect((name.element as HTMLInputElement).value).toBe('小镇广场')
    // 关联的地图已解析，旅人的“初到”关系会显示为一条反向链接。
    expect(wrapper.text()).toContain('40×30')
    expect(wrapper.text()).toContain('被这些设定引用')
    expect(wrapper.text()).toContain('初到')

    await name.setValue('老广场')
    await flushPromises()
    // 编辑器现在是手动保存：在点击保存之前，素材库保留旧名称。
    expect(wrapper.text()).toContain('未保存')
    expect(store.entities.some((entity) => entity.name === '老广场')).toBe(false)

    const save = wrapper
      .findAll('button')
      .find((button) => button.attributes('title') === '保存这条设定')
    expect(save).toBeTruthy()
    await save!.trigger('click')
    await flushPromises()
    expect(store.entities.some((entity) => entity.name === '老广场')).toBe(true)
    expect(wrapper.text()).not.toContain('未保存')
  })

  it('creates a setting from the library toolbar', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('lore')
    await flushPromises()

    const before = store.entities.length
    const create = wrapper.findAll('button').find((button) => button.text().includes('新建设定'))
    expect(create).toBeTruthy()
    await create!.trigger('click')
    await flushPromises()

    // 新条目在点击保存之前只保留在本地。
    expect(store.entities.length).toBe(before)
    expect(store.entities.some((entity) => entity.name === '未命名设定')).toBe(false)
    expect((wrapper.find('input[aria-label="设定名称"]').element as HTMLInputElement).value).toBe(
      '未命名设定',
    )

    const save = wrapper
      .findAll('button')
      .find((button) => button.attributes('title') === '保存这条设定')
    expect(save).toBeTruthy()
    await save!.trigger('click')
    await flushPromises()
    expect(store.entities.length).toBe(before + 1)
    expect(store.entities.some((entity) => entity.name === '未命名设定')).toBe(true)
  })

  it('edits a data-table cell, autosaves it and adds a row', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('tables')
    await flushPromises()

    expect(store.tables.map((table) => table.key)).toEqual(
      expect.arrayContaining(['items', 'skills', 'enemies']),
    )

    const items = wrapper
      .findAll('button')
      .find((button) => button.text().includes('物品') && button.text().includes('items'))
    expect(items).toBeTruthy()
    await items!.trigger('click')
    await flushPromises()

    const name = wrapper.find('input[aria-label="数值表名称"]')
    expect((name.element as HTMLInputElement).value).toBe('物品')

    const firstCell = wrapper.find('input[aria-label="名称 第 1 行"]')
    expect((firstCell.element as HTMLInputElement).value).toBe('苹果')
    await firstCell.setValue('红苹果')
    // 编辑器会对超出 700 毫秒窗口的写入做防抖。
    await new Promise((resolve) => setTimeout(resolve, 800))
    await flushPromises()
    const saved = store.tables.find((table) => table.key === 'items')!
    const nameColumn = saved.columns.find((column) => column.key === 'name')!
    expect(saved.rows[0]?.values[nameColumn.id]).toBe('红苹果')

    const before = saved.rows.length
    const addRow = wrapper.findAll('button').find((button) => button.text().includes('添加行'))
    expect(addRow).toBeTruthy()
    await addRow!.trigger('click')
    await new Promise((resolve) => setTimeout(resolve, 800))
    await flushPromises()
    expect(store.tables.find((table) => table.key === 'items')!.rows.length).toBe(before + 1)

    // 新行会聚焦第一个单元格；在底部按 Enter 可再新增一行。
    const focused = document.activeElement as HTMLInputElement | null
    expect(focused?.getAttribute('aria-label')).toBe(`名称 第 ${before + 1} 行`)
    const lastCell = wrapper.find(`input[aria-label="名称 第 ${before + 1} 行"]`)
    await lastCell.trigger('keydown', { key: 'Enter' })
    await new Promise((resolve) => setTimeout(resolve, 800))
    await flushPromises()
    expect(store.tables.find((table) => table.key === 'items')!.rows.length).toBe(before + 2)
  })

  it('selects rows and deletes them in one batch', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('tables')
    await flushPromises()

    await wrapper
      .findAll('button')
      .find((button) => button.text().includes('物品') && button.text().includes('items'))!
      .trigger('click')
    await flushPromises()

    const before = store.tables.find((table) => table.key === 'items')!.rows.length
    // 添加两行已填内容的行，再一次性删除它们——种子行保持不动。
    const addRow = wrapper.findAll('button').find((button) => button.text().includes('添加行'))
    await addRow!.trigger('click')
    await addRow!.trigger('click')
    await flushPromises()
    await wrapper
      .find(`input[aria-label="名称 第 ${before + 1} 行"]`)
      .setValue('批量甲')
    await wrapper
      .find(`input[aria-label="名称 第 ${before + 2} 行"]`)
      .setValue('批量乙')
    await flushPromises()
    await wrapper.find(`input[aria-label="选择第 ${before + 1} 行"]`).setValue(true)
    await wrapper.find(`input[aria-label="选择第 ${before + 2} 行"]`).setValue(true)
    await flushPromises()
    expect(wrapper.text()).toContain('已选 2 行')

    const remove = wrapper.findAll('button').find((button) => button.text().includes('删除选中'))
    expect(remove).toBeTruthy()
    await remove!.trigger('click')
    await flushPromises()
    await clickDialogButton('删除 2 行')
    await new Promise((resolve) => setTimeout(resolve, 800))
    await flushPromises()
    expect(store.tables.find((table) => table.key === 'items')!.rows.length).toBe(before)
  })

  it('edits a wide row in the row form', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('tables')
    await flushPromises()

    await wrapper
      .findAll('button')
      .find((button) => button.text().includes('物品') && button.text().includes('items'))!
      .trigger('click')
    await flushPromises()

    const edit = wrapper
      .findAll('button')
      .find((button) => button.attributes('title')?.includes('编辑这一行'))
    expect(edit).toBeTruthy()
    await edit!.trigger('click')
    await flushPromises()
    expect(document.body.textContent).toContain('编辑行')

    const rowDialog = Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"]')).find(
      (dialog) => dialog.textContent?.includes('编辑行'),
    )
    expect(rowDialog).toBeTruthy()
    const items = store.tables.find((table) => table.key === 'items')!
    const nameColumn = items.columns.find((column) => column.key === 'name')!
    const original = String(items.rows[0]?.values[nameColumn.id] ?? '')
    const field = Array.from(rowDialog!.querySelectorAll('input')).find(
      (input) => input.value === original,
    )
    expect(field).toBeTruthy()
    const updated = `${original} 改`
    field!.value = updated
    field!.dispatchEvent(new Event('input', { bubbles: true }))
    await new Promise((resolve) => setTimeout(resolve, 800))
    await flushPromises()
    const saved = store.tables.find((table) => table.key === 'items')!
    const savedColumn = saved.columns.find((column) => column.key === 'name')!
    expect(saved.rows[0]?.values[savedColumn.id]).toBe(updated)

    await clickDialogButton('完成')
  })

  it('keeps decimals and commits numeric cells on change', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('tables')
    await flushPromises()

    await wrapper
      .findAll('button')
      .find((button) => button.text().includes('技能') && button.text().includes('skills'))!
      .trigger('click')
    await flushPromises()

    const cooldown = wrapper.find('input[aria-label="冷却（秒） 第 1 行"]')
    expect((cooldown.element as HTMLInputElement).value).toBe('0.8')
    await cooldown.setValue('0.25')
    await cooldown.trigger('change')
    await new Promise((resolve) => setTimeout(resolve, 800))
    await flushPromises()

    const skills = store.tables.find((table) => table.key === 'skills')!
    const column = skills.columns.find((item) => item.key === 'cooldown')!
    expect(skills.rows[0]?.values[column.id]).toBe(0.25)
  })

  it('asks before dropping edits whose save failed', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('tables')
    await flushPromises()

    await wrapper
      .findAll('button')
      .find((button) => button.text().includes('物品') && button.text().includes('items'))!
      .trigger('click')
    await flushPromises()

    const name = wrapper.find('input[aria-label="数值表名称"]')
    await name.setValue('  ')
    await new Promise((resolve) => setTimeout(resolve, 800))
    await flushPromises()
    expect(wrapper.text()).toContain('保存失败')

    await wrapper
      .findAll('button')
      .find((button) => button.text().includes('技能') && button.text().includes('skills'))!
      .trigger('click')
    await flushPromises()
    expect(activeDialog()?.textContent).toContain('这张表还有修改没能保存')
    await clickDialogButton('丢弃修改')
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 30))
    await flushPromises()
    expect((wrapper.find('input[aria-label="数值表名称"]').element as HTMLInputElement).value).toBe(
      '技能',
    )
  })

  it('jumps to another data table from the palette while the screen is open', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('tables')
    await flushPromises()

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true }))
    await flushPromises()
    const input = document.querySelector<HTMLInputElement>('input[aria-label="命令面板搜索"]')!
    input.value = '技能'
    input.dispatchEvent(new Event('input'))
    await flushPromises()

    const palette = document.querySelector('[aria-label="命令面板"]')!
    const result = Array.from(palette.querySelectorAll('button')).find((button) =>
      button.textContent?.includes('技能'),
    )
    expect(result).toBeTruthy()
    result!.click()
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 30))
    await flushPromises()

    expect(store.route).toBe('tables')
    expect((wrapper.find('input[aria-label="数值表名称"]').element as HTMLInputElement).value).toBe(
      '技能',
    )
  })

  it('asks before deleting a filled data-table row', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('tables')
    await flushPromises()

    await wrapper
      .findAll('button')
      .find((button) => button.text().includes('物品') && button.text().includes('items'))!
      .trigger('click')
    await flushPromises()

    const before = store.tables.find((table) => table.key === 'items')!.rows.length
    // 删除最后一行种子行（旧地图）；敌人的掉落指向其他行。
    const remove = wrapper
      .findAll('button')
      .filter((button) => button.attributes('title') === '删除这一行')[3]
    expect(remove).toBeTruthy()
    await remove!.trigger('click')
    await flushPromises()

    expect(activeDialog()?.textContent).toContain('删除第 4 行')
    await clickDialogButton('删除行')
    await new Promise((resolve) => setTimeout(resolve, 800))
    await flushPromises()
    expect(store.tables.find((table) => table.key === 'items')!.rows.length).toBe(before - 1)
  })

  it('removes a freshly added blank row without a prompt', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('tables')
    await flushPromises()

    await wrapper
      .findAll('button')
      .find((button) => button.text().includes('物品') && button.text().includes('items'))!
      .trigger('click')
    await flushPromises()

    const before = store.tables.find((table) => table.key === 'items')!.rows.length
    const addRow = wrapper.findAll('button').find((button) => button.text().includes('添加行'))
    await addRow!.trigger('click')
    await flushPromises()

    const removes = wrapper
      .findAll('button')
      .filter((button) => button.attributes('title') === '删除这一行')
    await removes[removes.length - 1].trigger('click')
    await flushPromises()
    expect(activeDialog()).toBeNull()

    await new Promise((resolve) => setTimeout(resolve, 800))
    await flushPromises()
    expect(store.tables.find((table) => table.key === 'items')!.rows.length).toBe(before)
  })

  it('creates a data table and exports a valid one', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('tables')
    await flushPromises()

    const before = store.tables.length
    const create = wrapper.findAll('button').find((button) => button.text().includes('新建表'))
    expect(create).toBeTruthy()
    await create!.trigger('click')
    await flushPromises()
    expect(store.tables.length).toBe(before + 1)
    const created = store.tables.find((table) => table.name === '未命名数值表')!
    expect(created).toBeTruthy()
    expect((wrapper.find('input[aria-label="数值表名称"]').element as HTMLInputElement).value).toBe(
      '未命名数值表',
    )

    const enemies = store.tables.find((table) => table.key === 'enemies')!
    await wrapper
      .findAll('button')
      .find((button) => button.text().includes('敌人') && button.text().includes('enemies'))!
      .trigger('click')
    await flushPromises()
    const exportButton = wrapper
      .findAll('button')
      .find((button) => button.text().includes('导出 JSON / CSV'))
    expect(exportButton).toBeTruthy()
    const exported = await store.exportTable(enemies.id)
    expect(exported?.dir).toBe('C:\\PixelBench\\示例项目\\小镇广场\\exports\\tables\\enemies')
  })

  it('opens the record behind a recent activity row', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('dashboard')
    await flushPromises()
    expect(wrapper.text()).toContain('任务进展')

    const row = wrapper
      .findAll('button')
      .find((button) => button.text().includes('小镇广场贴图验收'))
    expect(row).toBeTruthy()
    await row!.trigger('click')
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 30))
    await flushPromises()

    expect(store.route).toBe('quests')
    expect(document.body.textContent).toContain('编辑任务')
    expect(document.body.textContent).toContain('小镇广场贴图验收')
  })

  it('drafts a generation brief and copy from a lore entry', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    await enableMockAI(store)
    store.setRoute('lore')
    await flushPromises()

    const entry = wrapper
      .findAll('button')
      .find((button) => button.text().includes('旅人') && button.text().includes('草稿'))
    expect(entry).toBeTruthy()
    await entry!.trigger('click')
    await flushPromises()

    const copyButton = wrapper.findAll('button').find((button) => button.text().includes('AI 文案'))
    await copyButton!.trigger('click')
    await settleAIText()
    const dialog = activeDialog()
    expect(dialog?.textContent).toContain('AI 文案草稿')
    expect((dialog?.querySelector('textarea') as HTMLTextAreaElement).value).toContain('旅人')
    await clickDialogButton('取消')

    const generateButton = wrapper.findAll('button').find((button) => button.text().includes('生成素材'))
    await generateButton!.trigger('click')
    await settleAIText()

    // 提示词在工作台打开前，先在对话框中确认。
    const promptDialog = Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"]')).find(
      (dialog) => dialog.textContent?.includes('提示词确认'),
    )
    expect(promptDialog).toBeTruthy()
    const prompt = (promptDialog!.querySelector('textarea') as HTMLTextAreaElement).value
    expect(prompt).toContain('像素风')
    const open = Array.from(promptDialog!.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === '打开生成台',
    )
    open!.click()
    await flushPromises()

    expect(store.route).toBe('generate')
    expect(wrapper.text()).toContain('来自设定「旅人」')
    expect((wrapper.find('textarea').element as HTMLTextAreaElement).value).toContain('像素风')
  })

  it('moves the setting selection when a kind filter hides it', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('lore')
    await flushPromises()

    await wrapper
      .findAll('button')
      .find((button) => button.text().startsWith('地点'))!
      .trigger('click')
    await flushPromises()
    expect((wrapper.find('input[aria-label="设定名称"]').element as HTMLInputElement).value).toBe(
      '老广场',
    )

    await wrapper
      .findAll('button')
      .find((button) => button.text().startsWith('角色'))!
      .trigger('click')
    await flushPromises()
    expect((wrapper.find('input[aria-label="设定名称"]').element as HTMLInputElement).value).toBe(
      '旅人',
    )
  })

  it('summarises filtered assets and clears the filters', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('assets')
    await flushPromises()

    const cards = () =>
      wrapper.findAll('button').filter((button) => button.classes().includes('group')).length
    const before = cards()
    expect(before).toBeGreaterThan(1)

    await wrapper.find('select[aria-label="按类型筛选"]').setValue('sprite')
    await flushPromises()
    expect(wrapper.text()).toContain('筛选出')
    expect(cards()).toBeLessThan(before)

    await wrapper
      .findAll('button')
      .find((button) => button.text().includes('清除筛选'))!
      .trigger('click')
    await flushPromises()
    expect(cards()).toBe(before)
    expect(wrapper.text()).not.toContain('筛选出')
  })

  it('keeps versionless assets out of the export list', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    // 导出已经并入项目设置，不再是侧边栏里的一页。
    store.setRoute('settings')
    await flushPromises()
    await openSettingsTab(wrapper, '项目设置')
    await openSettingsTab(wrapper, '导出')

    // 杂货铺（草稿）这一行种子数据没有已保存的版本。
    const row = wrapper.findAll('li').find((item) => item.text().includes('杂货铺'))
    expect(row).toBeTruthy()
    const button = row!.find('button')
    expect(button.attributes('disabled')).toBeDefined()
    expect(button.attributes('title')).toContain('还没有保存过版本')
  })

  it('opens the quest editor from a board card', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('quests')
    await flushPromises()

    const card = wrapper.findAll('article')[0]
    expect(card).toBeTruthy()
    await card.trigger('click')
    await flushPromises()

    expect(document.body.textContent).toContain('编辑任务')
    expect(document.body.textContent).toContain('验收清单')
    expect(document.body.textContent).toContain('保存任务')
  })

  it('approving an asset completes the quests waiting in review', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)

    const quest = store.quests.find((item) => item.status === 'review')!
    expect(quest).toBeTruthy()
    const asset = store.assets.find(
      (item) => item.questIds.includes(quest.id) && item.status !== 'approved',
    )!
    expect(asset).toBeTruthy()

    const result = await store.setAssetStatus(asset.id, 'approved')
    expect(result?.asset.status).toBe('approved')
    expect(result?.promoted.map((item) => item.id)).toContain(quest.id)
    expect(store.quests.find((item) => item.id === quest.id)?.status).toBe('done')
    await flushPromises()
  })

  it('hands a quest brief to the generate screen and consumes it once', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)

    const quest = store.quests[0]!
    store.openGenerateFromQuest(quest)
    expect(store.route).toBe('generate')
    expect(store.generateIntent?.questId).toBe(quest.id)
    expect(store.generateIntent?.assetType).toBe(quest.brief.assetType)
    await flushPromises()
    // 生成页会挂载并恰好消费一次该意图。
    expect(store.generateIntent).toBeNull()
    expect(wrapper.text()).toContain(quest.title)
    expect(wrapper.text()).toContain('来自任务')
  })

  it('opens the seeded 2.5D map, paints and exports Tiled files', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('maps')
    await flushPromises()

    expect(store.maps).toHaveLength(1)
    expect(wrapper.text()).toContain('小镇广场')
    expect(wrapper.text()).toContain('地面')

    const summary = store.maps[0]!
    const map = await store.openMap(summary.id)
    expect(map).toBeTruthy()
    expect(map!.layers).toHaveLength(6)
    expect(map!.settings.ySort).toBe(true)
    expect(map!.objects.some((object) => object.kind === 'spawn')).toBe(true)

    const result = await store.exportMap(summary.id)
    expect(result?.dir).toContain('exports\\maps\\小镇广场')
    expect(result?.format).toBe('tiled')
    expect(result?.files.some((file) => file.endsWith('.tmx'))).toBe(true)
    expect(result?.files.some((file) => file.endsWith('.json'))).toBe(true)

    const godot = await store.exportMap(summary.id, 'godot')
    expect(godot?.dir).toContain('小镇广场-godot')
    expect(godot?.format).toBe('godot')
    for (const name of ['project.godot', '小镇广场.tscn', '小镇广场.tres', 'pixelbench_tiles.gd']) {
      expect(godot?.files).toContain(name)
    }
    await flushPromises()
  })

  it('imports an asset and shows it in the grid', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('assets')
    await flushPromises()

    const before = store.assets.length
    const summary = await store.importAssets(['C:\\导入\\木头箱子.png'], 'prop')
    expect(summary?.imported).toHaveLength(1)
    await flushPromises()

    expect(store.assets.length).toBe(before + 1)
    expect(wrapper.text()).toContain('木头箱子')
    expect(wrapper.text()).toContain(`${before + 1} 个`)
  })

  it('imports through the toolbar and reports duplicates and bad files', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('assets')
    await flushPromises()

    const prompt = vi.spyOn(window, 'prompt').mockReturnValue('C:\\导入\\工具栏导入.png')
    const importBtn = wrapper.findAll('button').find((button) => button.text().trim() === '导入')
    expect(importBtn).toBeTruthy()

    const runImport = async () => {
      await importBtn!.trigger('click')
      await flushPromises()
      await new Promise((resolve) => setTimeout(resolve, 30))
      await flushPromises()
    }

    await runImport()
    expect(wrapper.text()).toContain('导入 1 个')
    const imported = store.assets.find((asset) => asset.name === '工具栏导入')
    expect(imported?.type).toBe('sprite')
    expect(imported?.status).toBe('draft')

    prompt.mockReturnValue('C:\\导入\\工具栏导入.png')
    await runImport()
    expect(wrapper.text()).toContain('跳过 1 个重复（工具栏导入）')

    prompt.mockReturnValue('C:\\导入\\说明.txt')
    await runImport()
    expect(wrapper.text()).toContain('1 个失败：不支持的格式')

    prompt.mockRestore()
  })

  it('opens the asset detail modal', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('assets')
    await flushPromises()

    const card = wrapper.findAll('button').find((button) => button.classes().includes('group'))
    expect(card).toBeTruthy()
    await card!.trigger('click')
    await flushPromises()

    expect(document.body.textContent).toContain('素材 ID')
    expect(document.body.textContent).toContain('版本')
  })

  it('persists updater settings and records a manual check', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    const loaded = await store.loadUpdateSettings()
    expect(loaded?.channel).toBe('stable')
    expect(loaded?.autoCheck).toBe(true)

    await store.saveUpdateSettings({ channel: 'dev' })
    expect(store.updateSettings?.channel).toBe('dev')

    const status = await store.checkUpdates()
    expect(status?.channel).toBe('dev')
    expect(store.updateStatus?.checkedAt).toBeTruthy()
    expect(store.updateBusy).toBe(false)
  })

  it('creates a blank asset and opens it in the pixel editor', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('assets')
    await flushPromises()

    const before = store.assets.length
    const openButton = wrapper
      .findAll('button')
      .find((button) => button.text().trim() === '新建素材')
    expect(openButton).toBeTruthy()
    await openButton!.trigger('click')
    await flushPromises()

    const dialog = activeDialog()!
    const name = dialog.querySelector('input[aria-label="新建素材名称"]') as HTMLInputElement
    name.value = '手绘测试'
    name.dispatchEvent(new Event('input', { bubbles: true }))
    const width = dialog.querySelector('input[aria-label="新建素材宽度"]') as HTMLInputElement
    width.value = '24'
    width.dispatchEvent(new Event('input', { bubbles: true }))
    const height = dialog.querySelector('input[aria-label="新建素材高度"]') as HTMLInputElement
    height.value = '16'
    height.dispatchEvent(new Event('input', { bubbles: true }))
    await flushPromises()

    const create = Array.from(dialog.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === '创建并开始绘制',
    )
    create!.click()
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 30))
    await flushPromises()

    expect(store.route).toBe('editor')
    expect(store.assets.length).toBe(before + 1)
    const asset = store.assets.find((item) => item.name === '手绘测试')
    expect(asset?.dimensions).toEqual({ w: 24, h: 16 })
    expect(asset?.versions).toHaveLength(0)
    expect(store.editorAssetId).toBe(asset?.id)
    expect(wrapper.text()).toContain('手绘测试')
    expect(wrapper.text()).toContain('24 × 16 px')
    expect(wrapper.text()).toContain('未保存')
  })

  it('reopens a saved sprite sheet with all its frames', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)

    const blank = await store.createBlankAsset({
      name: '动画面板',
      type: 'sprite',
      width: 8,
      height: 8,
    })
    expect(blank).toBeTruthy()
    const saved = await store.saveAssetSheet(blank!.id, pngDataURL(16, 8), {
      frameWidth: 8,
      frameHeight: 8,
      frameCount: 2,
      columns: 2,
      rows: 1,
      margin: 0,
      spacing: 0,
      fps: 10,
      loop: true,
      durations: [100, 200],
      tags: ['idle'],
    })
    expect(saved?.animation?.frameCount).toBe(2)

    store.openEditor(blank!.id)
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 100))
    await flushPromises()

    expect(store.route).toBe('editor')
    expect(wrapper.text()).toContain('2 帧')
    expect(wrapper.text()).toContain('第 1 / 2 帧')
    expect(wrapper.text()).toContain('v0001')
  })

  it('blocks saving a post-process result after the settings change', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('assets')
    await flushPromises()

    const card = wrapper
      .findAll('button')
      .find((button) => button.classes().includes('group') && button.text().includes('草地占位图'))
    await card!.trigger('click')
    await flushPromises()
    const postButton = Array.from(document.querySelectorAll('button')).find((button) =>
      button.textContent?.includes('像素化'),
    )
    expect(postButton).toBeTruthy()
    postButton!.click()
    await new Promise((resolve) => setTimeout(resolve, 60))
    await flushPromises()

    const modal = () =>
      Array.from(document.querySelectorAll('[role="dialog"]')).find((dialog) =>
        dialog.textContent?.includes('像素完美处理'),
      )!
    const saveButton = () =>
      Array.from(modal().querySelectorAll('button')).find((button) =>
        button.textContent?.includes('保存为新版本'),
      ) as HTMLButtonElement
    expect(saveButton().disabled).toBe(false)

    const width = modal().querySelectorAll('input[type="number"]')[0] as HTMLInputElement
    width.value = '16'
    width.dispatchEvent(new Event('input', { bubbles: true }))
    await flushPromises()
    expect(saveButton().disabled).toBe(true)
    expect(modal().textContent).toContain('参数已修改')

    const refresh = Array.from(modal().querySelectorAll('button')).find((button) =>
      button.textContent?.includes('重新预览'),
    )
    refresh!.click()
    await new Promise((resolve) => setTimeout(resolve, 60))
    await flushPromises()
    expect(saveButton().disabled).toBe(false)

    const before = store.assets.find((asset) => asset.name === '草地占位图')?.versions.length ?? 0
    saveButton().click()
    await new Promise((resolve) => setTimeout(resolve, 60))
    await flushPromises()
    const after = store.assets.find((asset) => asset.name === '草地占位图')?.versions.length ?? 0
    expect(after).toBe(before + 1)
    expect(store.assets.find((asset) => asset.name === '草地占位图')?.dimensions).toEqual({
      w: 16,
      h: 32,
    })
  })

  it('shows the grid, review numbers and both backdrops in the pixel dialog', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('assets')
    await flushPromises()

    const card = wrapper
      .findAll('button')
      .find((button) => button.classes().includes('group') && button.text().includes('草地占位图'))
    await card!.trigger('click')
    await flushPromises()

    // 现在素材卡片会显示评审数据（对话框会传送到 body）。
    const detail = Array.from(document.querySelectorAll('[role="dialog"]')).find((dialog) =>
      dialog.textContent?.includes('草地占位图'),
    )!
    expect(detail.textContent).toContain('质量')
    expect(detail.textContent).toContain('半透明')

    const postButton = Array.from(document.querySelectorAll('button')).find((button) =>
      button.textContent?.includes('像素化'),
    )
    postButton!.click()
    await new Promise((resolve) => setTimeout(resolve, 60))
    await flushPromises()

    const modal = () =>
      Array.from(document.querySelectorAll('[role="dialog"]')).find((dialog) =>
        dialog.textContent?.includes('像素完美处理'),
      )!
    const text = modal().textContent ?? ''
    expect(text).toContain('像素网格')
    expect(text).toContain('自动检测')
    expect(text).toContain('半透明')
    expect(text).toContain('死黑')
    expect(text).toContain('原生网格')

    // 切换验收背景会替换面板并说明切换内容。
    const darkButton = Array.from(modal().querySelectorAll('button')).find((button) =>
      button.textContent?.trim() === '深底',
    )!
    darkButton.click()
    await flushPromises()
    // 选中态由共用分段控件表达：同一时刻只有一个底，且状态可被读屏识别。
    expect(darkButton.getAttribute('aria-pressed')).toBe('true')
    expect(darkButton.className).toContain('text-accent')
    expect(modal().textContent).toContain('轮廓可读')
  })

  it('takes a single matting colour and leaves the picker on click', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    const source = store.assets.find((asset) => asset.type === 'sprite') ?? store.assets[0]!
    store.openEditor(source.id)
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 80))
    await flushPromises()

    await wrapper.findAll('button').find((item) => item.text().trim() === '处理')!.trigger('click')
    await flushPromises()

    const section = wrapper.findAll('section').find((item) => item.text().includes('抠图'))
    expect(section).toBeTruthy()
    // 只有一种颜色：不显示列表，只显示一个色块及其十六进制值。
    expect(section!.text()).toContain('未取色')

    const pick = section!.findAll('button').find((button) => button.text().includes('吸管取色'))
    await pick!.trigger('click')
    await flushPromises()
    expect(section!.text()).toContain('点画布取色')
  })

  it('restores an old version as a new current version', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    const source = store.assets.find((asset) => asset.type === 'sprite') ?? store.assets[0]!
    await store.saveAssetVersion(source.id, pngDataURL(16, 16))
    await store.saveAssetVersion(source.id, pngDataURL(24, 24))
    await flushPromises()
    const before = store.assets.find((asset) => asset.id === source.id)!
    expect(before.versions.length).toBeGreaterThanOrEqual(2)

    store.setRoute('assets')
    await flushPromises()
    const card = wrapper
      .findAll('button')
      .find((button) => button.classes().includes('group') && button.text().includes(source.name))
    await card!.trigger('click')
    await flushPromises()

    const detail = Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"]')).find(
      (item) => item.textContent?.includes('素材 ID'),
    )!
    const restore = Array.from(detail.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === '恢复',
    )
    expect(restore).toBeTruthy()
    restore!.click()
    await flushPromises()

    const after = store.assets.find((asset) => asset.id === source.id)!
    expect(after.currentVersion).not.toBe(before.currentVersion)
    expect(after.versions.length).toBe(before.versions.length + 1)
  })

  it('gates onion, filled shapes and pixel-perfect to where they apply', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    const source = store.assets.find((asset) => asset.type === 'sprite') ?? store.assets[0]!
    store.openEditor(source.id)
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 80))
    await flushPromises()

    await wrapper.findAll('button').find((item) => item.text().trim() === '工具')!.trigger('click')
    await flushPromises()

    const button = (label: string) =>
      wrapper.findAll('button').find((item) => item.text().includes(label))!
    const disabled = (label: string) => (button(label).element as HTMLButtonElement).disabled

    // 只有一帧：洋葱皮没有可对比的内容。
    expect(disabled('洋葱皮')).toBe(true)
    // 当前是铅笔工具，所以“填充形状”不适用；像素完美才适用。
    expect(disabled('填充形状')).toBe(true)
    expect(disabled('像素完美手绘')).toBe(false)

    // R 选择矩形工具，B 回到铅笔工具。
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'r', bubbles: true }))
    await flushPromises()
    expect(disabled('填充形状')).toBe(false)

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'b', bubbles: true }))
    await flushPromises()
    await wrapper.findAll('button').find((item) => item.text().trim() === '2px')!.trigger('click')
    await flushPromises()
    expect(disabled('像素完美手绘')).toBe(true)
  })

  it('duplicates, merges and renames layers from the panel', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    const source = store.assets.find((asset) => asset.type === 'sprite') ?? store.assets[0]!
    store.openEditor(source.id)
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 80))
    await flushPromises()

    const byTitle = (title: string) =>
      wrapper.findAll('button').find((item) => (item.attributes('title') ?? '').includes(title))
    const layerNames = () =>
      wrapper.findAll('.layer-row').map((item) => (item.find('span.truncate').exists()
        ? item.find('span.truncate').text()
        : '') )

    expect(layerNames()).toHaveLength(1)

    // 副本位于源图层上方并成为当前图层。
    await byTitle('复制图层')!.trigger('click')
    await flushPromises()
    expect(layerNames()).toEqual(['图层 1 副本', '图层 1'])

    // Alt+↓ 会把当前图层在层栈中下移（拖动效果相同）。
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', altKey: true, bubbles: true }))
    await flushPromises()
    expect(layerNames()).toEqual(['图层 1', '图层 1 副本'])
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowUp', altKey: true, bubbles: true }))
    await flushPromises()
    expect(layerNames()).toEqual(['图层 1 副本', '图层 1'])

    // 双击名称即可重命名。
    await wrapper.findAll('span').find((item) => item.text() === '图层 1 副本')!.trigger('dblclick')
    await flushPromises()
    const input = wrapper.findAll('input').find((item) => (item.element as HTMLInputElement).value === '图层 1 副本')
    expect(input).toBeTruthy()
    ;(input!.element as HTMLInputElement).value = '线稿'
    await input!.trigger('change')
    await input!.trigger('blur')
    await flushPromises()
    expect(layerNames()[0]).toBe('线稿')

    // “向下合并”把当前图层并入下方图层。
    await byTitle('向下合并')!.trigger('click')
    await flushPromises()
    expect(layerNames()).toHaveLength(1)
  })

  it('moves the selection toolbar into the app header', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    const source = store.assets.find((asset) => asset.type === 'sprite') ?? store.assets[0]!
    store.openEditor(source.id)
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 80))
    await flushPromises()

    const slot = document.querySelector('#context-actions')!
    expect(slot).toBeTruthy()
    expect(slot.textContent).toContain('选区')
    const labels = Array.from(slot.querySelectorAll('button')).map((item) => item.textContent?.trim())
    expect(labels).toEqual(['全选', '取消', '反选', '剪切', '复制', '粘贴', '清除'])
  })

  it('opens the pixel editor from the asset detail', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('assets')
    await flushPromises()

    const card = wrapper
      .findAll('button')
      .find((button) => button.classes().includes('group') && button.text().includes('草地占位图'))
    expect(card).toBeTruthy()
    await card!.trigger('click')
    await flushPromises()

    const edit = Array.from(document.querySelectorAll('button')).find((button) =>
      button.textContent?.includes('像素编辑'),
    )
    expect(edit).toBeTruthy()
    edit!.click()
    await flushPromises()

    expect(store.route).toBe('editor')
    const editing = store.assets.find((asset) => asset.id === store.editorAssetId)
    expect(editing).toBeTruthy()
    expect(wrapper.text()).toContain(editing!.name)
    expect(wrapper.text()).toContain('保存版本')
    expect(wrapper.text()).toContain('图层')
    expect(wrapper.text()).toContain('洋葱皮')
    expect(wrapper.text()).toContain('帧')
    // 时间轴是帧×图层矩阵，而不是单纯的帧条。
    expect(wrapper.text()).toContain('图层 \\ 帧')

    await wrapper.findAll('button').find((item) => item.text().trim() === '工具')!.trigger('click')
    await flushPromises()

    // 选区、像素完美、对称和换色都已接到面板上。
    expect(wrapper.text()).toContain('选区')
    expect(wrapper.text()).toContain('像素完美手绘')
    expect(wrapper.text()).toContain('对称绘制')
    expect(wrapper.text()).toContain('替换')
    // 打开已保存的版本按该版本读取，而不是当作未保存的改动。
    expect(wrapper.text()).toMatch(/v\d{4}/)
    expect(wrapper.text()).not.toContain('未保存')

    await wrapper.find('button[title="新建图层"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('2 图层')

    const marquee = wrapper.find('button[title^="矩形选区"]')
    expect(marquee.exists()).toBe(true)
    await marquee.trigger('click')
    expect(wrapper.text()).toContain('select')

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'a', ctrlKey: true }))
    await flushPromises()
    const clearSelection = wrapper.find('button[title="清除选区内容 (Delete)"]')
    expect(clearSelection.exists()).toBe(true)
    expect(clearSelection.attributes('disabled')).toBeUndefined()

    store.closeEditor()
    await flushPromises()
    expect(store.route).toBe('assets')
  })

  it('multi-selects assets and applies a review status in one batch', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('assets')
    await flushPromises()

    const targets = store.assets.slice(0, 2).map((asset) => asset.id)
    const boxes = wrapper.findAll('[role="checkbox"]')
    expect(boxes.length).toBeGreaterThanOrEqual(2)
    await boxes[0]!.trigger('click')
    await boxes[1]!.trigger('click')
    expect(wrapper.text()).toContain('已选 2 个')

    const select = wrapper.find('select[aria-label="批量设置评审状态"]')
    expect(select.exists()).toBe(true)
    await select.setValue('approved')
    await flushPromises()

    for (const id of targets) {
      expect(store.assets.find((asset) => asset.id === id)?.status).toBe('approved')
    }
    expect(wrapper.text()).toContain('2 个素材标记为')
  })

  it('adds and removes one tag across checked assets', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('assets')
    await flushPromises()

    const boxes = wrapper.findAll('[role="checkbox"]')
    await boxes[0]!.trigger('click')
    await boxes[1]!.trigger('click')
    expect(wrapper.text()).toContain('已选 2 个')

    const ids = store.assets.slice(0, 2).map((asset) => asset.id)
    const input = wrapper.find('input[aria-label="批量标签"]')
    expect(input.exists()).toBe(true)
    await input.setValue('夜景')

    const add = wrapper.findAll('button').find((button) => button.text() === '加标签')
    expect(add).toBeTruthy()
    await add!.trigger('click')
    await flushPromises()
    for (const id of ids) {
      expect(store.assets.find((asset) => asset.id === id)?.tags).toContain('夜景')
    }
    expect(wrapper.text()).toContain('2 个素材添加标签')

    await input.setValue('夜景')
    const remove = wrapper.findAll('button').find((button) => button.text() === '移除标签')
    expect(remove).toBeTruthy()
    await remove!.trigger('click')
    await flushPromises()
    for (const id of ids) {
      expect(store.assets.find((asset) => asset.id === id)?.tags).not.toContain('夜景')
    }
  })

  it('moves checked and selected assets into the project trash', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('assets')
    await flushPromises()

    const before = store.assets.length

    await wrapper.findAll('[role="checkbox"]')[0]!.trigger('click')
    const batchDelete = wrapper.findAll('button').find((button) => button.text().includes('删除'))
    expect(batchDelete).toBeTruthy()
    await batchDelete!.trigger('click')
    await flushPromises()

    const box = activeDialog()
    expect(box?.textContent).toContain('删除素材')
    expect(box?.textContent).toContain('.workbench/trash/assets/')
    await clickDialogButton('移入项目回收站')
    expect(store.assets.length).toBe(before - 1)
    expect(wrapper.text()).toContain('已移入项目回收站')

    const target = store.assets[0]!
    const card = wrapper.findAll('button').find((button) => button.text().includes(target.name))
    expect(card).toBeTruthy()
    await card!.trigger('click')
    await flushPromises()
    await flushPromises()

    const detailDelete = Array.from(document.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === '删除素材',
    )
    expect(detailDelete).toBeTruthy()
    detailDelete!.click()
    await flushPromises()
    expect(activeDialog()?.textContent).toContain(target.name)
    await clickDialogButton('移入项目回收站')
    await flushPromises()

    expect(store.assets.some((asset) => asset.id === target.id)).toBe(false)
    expect(store.assets.length).toBe(before - 2)
  })

  it('deletes an old asset version but protects the current one', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)

    const asset = store.assets.find((item) => item.type === 'tile')!
    await store.saveAssetVersion(asset.id, pngDataURL(16, 16))
    await store.saveAssetVersion(asset.id, pngDataURL(8, 8))
    await flushPromises()
    const before = store.assets.find((item) => item.id === asset.id)!.versions.length
    expect(before).toBeGreaterThan(1)

    store.setRoute('assets')
    await flushPromises()
    const card = wrapper.findAll('button').find((item) => item.text().includes(asset.name))
    expect(card).toBeTruthy()
    await card!.trigger('click')
    await flushPromises()

    const dialog = Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"]')).find(
      (item) => item.textContent?.includes('素材 ID'),
    )
    expect(dialog).toBeTruthy()
    const deletes = Array.from(dialog!.querySelectorAll('button')).filter(
      (item) => item.title === '删除此版本（移入项目回收站）',
    )
    // 当前版本没有删除按钮。
    expect(deletes.length).toBe(before - 1)

    deletes[0]!.click()
    await flushPromises()
    await clickDialogButton('移入项目回收站')
    await flushPromises()

    const updated = store.assets.find((item) => item.id === asset.id)!
    expect(updated.versions.length).toBe(before - 1)
  })

  it('switches the asset library between grid and list views', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('assets')
    await flushPromises()

    const list = wrapper.find('button[title="列表视图"]')
    expect(list.exists()).toBe(true)
    await list.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('版本')
    expect(wrapper.text()).toContain(store.assets[0]!.name)
    expect(wrapper.find('button[title="列表视图"]').attributes('aria-pressed')).toBe('true')

    await wrapper.find('button[title="网格视图"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).not.toContain('版本')
    expect(wrapper.find('button[title="网格视图"]').attributes('aria-pressed')).toBe('true')
  })

  it('shows which maps reference an asset', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('assets')
    await flushPromises()

    const summary = store.maps[0]!
    const map = await store.openMap(summary.id)
    const assetId = map!.tilesets[0]!.assetId
    const asset = store.assets.find((item) => item.id === assetId)!
    expect(asset).toBeTruthy()

    const card = wrapper.findAll('button').find((button) => button.text().includes(asset.name))
    expect(card).toBeTruthy()
    await card!.trigger('click')
    await flushPromises()
    await flushPromises()

    expect(document.body.textContent).toContain('地图引用')
    expect(document.body.textContent).toContain('小镇广场')
    expect(document.body.textContent).toContain('图集')
  })

  it('compares two versions of an asset side by side', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('assets')
    await flushPromises()

    const asset = store.assets.find((item) => item.versions.length > 0)!
    expect(asset).toBeTruthy()
    const card = wrapper.findAll('button').find((button) => button.text().includes(asset.name))
    expect(card).toBeTruthy()
    await card!.trigger('click')
    await flushPromises()

    const compare = Array.from(document.querySelectorAll('button')).find((button) =>
      button.textContent?.trim() === '对比',
    )
    expect(compare).toBeTruthy()
    compare!.click()
    await flushPromises()

    expect(document.body.textContent).toContain('版本对比')
    expect(document.body.textContent).toContain('基准版本')
    expect(document.body.textContent).toContain('对比版本')
  })

  it('persists pixel-editor preferences from settings', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('settings')
    await flushPromises()
    await openSettingsTab(wrapper, '通用设置')
    await openSettingsTab(wrapper, '编辑器')

    const grid = wrapper.find('input[type="checkbox"]')
    expect(grid.exists()).toBe(true)
    await grid.setValue(false)
    await flushPromises()
    expect(store.editorSettings?.showGrid).toBe(false)

    const mode = wrapper.find('select')
    await mode.setValue('actual')
    await flushPromises()
    expect(store.editorSettings?.openMode).toBe('actual')
  })

  it('keeps an AI copy draft on reopen and overwrites the body', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    await enableMockAI(store)
    store.setRoute('lore')
    await flushPromises()

    const entry = wrapper
      .findAll('button')
      .find((button) => button.text().includes('旅人') && button.text().includes('草稿'))
    await entry!.trigger('click')
    await flushPromises()

    const openCopy = async () => {
      const button = wrapper.findAll('button').find((item) => item.text().includes('AI 文案'))
      await button!.trigger('click')
      await flushPromises()
      return Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"]')).find((item) =>
        item.textContent?.includes('AI 文案草稿'),
      )
    }

    let dialog = await openCopy()
    await settleAIText()
    const draft = (dialog!.querySelector('textarea') as HTMLTextAreaElement).value
    expect(draft).toContain('旅人')
    await clickDialogButton('取消')

    // 重新打开时立即显示缓存的草稿——没有加载动画。
    dialog = await openCopy()
    const kept = dialog!.querySelector('textarea') as HTMLTextAreaElement
    expect(kept.value).toBe(draft)
    const cover = Array.from(dialog!.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === '覆盖正文',
    )
    cover!.click()
    await flushPromises()

    const body = wrapper.find('textarea[aria-label="设定正文"]').element as HTMLTextAreaElement
    expect(body.value).toBe(draft)
  })

  it('keeps AI copy drafts across route changes', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    await enableMockAI(store)
    store.setRoute('lore')
    await flushPromises()

    const openEntry = async () => {
      const entry = wrapper
        .findAll('button')
        .find((button) => button.text().includes('旅人') && button.text().includes('草稿'))
      await entry!.trigger('click')
      await flushPromises()
    }
    const dialog = () =>
      Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"]')).find((item) =>
        item.textContent?.includes('AI 文案草稿'),
      )

    await openEntry()
    await wrapper.findAll('button').find((item) => item.text().includes('AI 文案'))!.trigger('click')
    await settleAIText()
    const draft = (dialog()!.querySelector('textarea') as HTMLTextAreaElement).value
    await clickDialogButton('取消')

    store.setRoute('dashboard')
    await flushPromises()
    store.setRoute('lore')
    await flushPromises()
    await openEntry()
    await wrapper.findAll('button').find((item) => item.text().includes('AI 文案'))!.trigger('click')
    await flushPromises()
    expect((dialog()!.querySelector('textarea') as HTMLTextAreaElement).value).toBe(draft)
    await clickDialogButton('取消')
  })

  it('fixes an asset prompt so later generations reuse it', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    await enableMockAI(store)
    store.setRoute('lore')
    await flushPromises()

    const entry = wrapper
      .findAll('button')
      .find((button) => button.text().includes('旅人') && button.text().includes('草稿'))
    await entry!.trigger('click')
    await flushPromises()

    await wrapper.findAll('button').find((item) => item.text().includes('生成素材'))!.trigger('click')
    await settleAIText()
    const promptDialog = () =>
      Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"]')).find((item) =>
        item.textContent?.includes('提示词确认'),
      )
    const prompt = (promptDialog()!.querySelector('textarea') as HTMLTextAreaElement).value
    const fix = Array.from(promptDialog()!.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === '设为固定提示词',
    )
    fix!.click()
    await flushPromises()
    expect(store.entities.find((entity) => entity.name === '旅人')?.artPrompt).toBe(prompt)

    await clickDialogButton('取消')
    await wrapper.findAll('button').find((item) => item.text().includes('生成素材'))!.trigger('click')
    await flushPromises()
    expect((promptDialog()!.querySelector('textarea') as HTMLTextAreaElement).value).toBe(prompt)
    expect(promptDialog()!.textContent).toContain('角色固定提示词')
    await clickDialogButton('取消')
  })

  it('sends only visible negative input without hidden project defaults', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('settings')
    await flushPromises()
    await openSettingsTab(wrapper, '项目设置')
    await openSettingsTab(wrapper, '风格指南')

    const field = wrapper
      .findAll('textarea')
      .find((item) => (item.element as HTMLTextAreaElement).placeholder.includes('blurry'))
    expect(field).toBeTruthy()
    await field!.setValue('low clarity, banding')
    await field!.trigger('change')
    await flushPromises()

    store.setRoute('generate')
    await flushPromises()
    // 没有主动选风格时，项目默认负面词不能隐藏追加。
    const values = wrapper.findAll('textarea').map((item) => (item.element as HTMLTextAreaElement).value)
    expect(values).not.toContain('low clarity, banding')
    // 说明改为悬浮提示：鼠标停在负面词框上才显示，不再常驻占一行。
    const negativeField = wrapper
      .findAll('textarea')
      .find((item) => (item.element as HTMLTextAreaElement).placeholder.includes('留空不追加负面词'))!
    expect(negativeField.attributes('title')).toBeUndefined()

    const prompt = wrapper
      .findAll('textarea')
      .find((item) => (item.element as HTMLTextAreaElement).placeholder.includes('杂货铺'))!
    await prompt.setValue('杂货铺')
    const extra = wrapper
      .findAll('textarea')
      .find((item) => (item.element as HTMLTextAreaElement).placeholder.includes('留空不追加负面词'))!
    await extra.setValue('文字残留')
    await wrapper.findAll('button').find((item) => item.text().includes('提交到队列'))!.trigger('click')
    await flushPromises()
    const confirm = Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"]')).find(
      (item) =>
        item.textContent?.includes('发送到云 API') ||
        item.textContent?.includes('发送到本地 ComfyUI'),
    )
    if (confirm) {
      const go = Array.from(confirm.querySelectorAll('button')).find((item) =>
        ['发送请求', '开始生成'].includes(item.textContent?.trim() ?? ''),
      )
      go!.click()
      await flushPromises()
    }

    const job = store.aiJobs[0]
    expect(job).toBeTruthy()
    expect(job.negativePrompt).toContain('文字残留')
    expect(job.negativePrompt).toBe('文字残留')
  })

  it('applies a style template to the project style guide', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('settings')
    await flushPromises()
    await openSettingsTab(wrapper, '项目设置')
    await openSettingsTab(wrapper, '风格指南')

    const before = store.session!.project.settings.styleGuide
    const card = wrapper.findAll('button').find((item) => item.text().includes('8 位复古'))
    expect(card).toBeTruthy()
    await card!.trigger('click')
    await flushPromises()

    const guide = store.session!.project.settings.styleGuide
    expect(guide.maxColors).toBe(8)
    expect(guide.stylePrompt).toContain('8-bit')
    expect(guide.negativePrompt).toContain('anti-aliasing')
    // 8 位模板不决定视角，项目的原有设定保持不变。
    expect(guide.perspective).toBe(before.perspective)

    const snes = wrapper.findAll('button').find((item) => item.text().includes('16 位 RPG'))
    await snes!.trigger('click')
    await flushPromises()
    // 而 RPG 模板本身就决定了 3/4 俯视。
    expect(store.session!.project.settings.styleGuide.perspective).toBe(
      '3/4-topdown-orthographic',
    )

    // 取消风格锚点和负面词，但保留已选编辑元数据。
    await snes!.trigger('click')
    await flushPromises()
    const cleared = store.session!.project.settings.styleGuide
    expect(cleared.stylePrompt).toBe('')
    expect(cleared.maxColors).toBe(24)
    expect(cleared.negativePrompt).toBe('')
    expect(cleared.outline).toBe('1px-dark')
  })

  it('picks a style template from the generator header', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('generate')
    await flushPromises()

    const open = wrapper.findAll('button').find((item) => item.text().trim() === '风格')
    expect(open).toBeTruthy()
    await open!.trigger('click')
    await flushPromises()

    const dialog = Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"]')).find(
      (item) => item.textContent?.includes('风格模板'),
    )
    expect(dialog).toBeTruthy()
    const card = Array.from(dialog!.querySelectorAll('button')).find((item) =>
      item.textContent?.includes('16 位 RPG'),
    )
    expect(card).toBeTruthy()
    card!.click()
    await flushPromises()

    const guide = store.session!.project.settings.styleGuide
    expect(guide.maxColors).toBe(24)
    expect(guide.perspective).toBe('3/4-topdown-orthographic')
    // 套用后按钮直接显示当前风格，且带上「风格」前缀与素材模板区分。
    expect(wrapper.findAll('button').some((item) => item.text().trim() === '风格 · 16 位 RPG')).toBe(
      true,
    )
  })

  it('appends the project style to the submitted prompt', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('generate')
    await flushPromises()

    const open = wrapper.findAll('button').find((item) => item.text().trim() === '风格')
    await open!.trigger('click')
    await flushPromises()
    const dialog = Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"]')).find(
      (item) => item.textContent?.includes('风格模板'),
    )
    Array.from(dialog!.querySelectorAll('button'))
      .find((item) => item.textContent?.includes('8 位复古'))!
      .click()
    await flushPromises()

    const prompt = wrapper
      .findAll('textarea')
      .find((item) => (item.element as HTMLTextAreaElement).placeholder.includes('杂货铺'))!
    await prompt.setValue('杂货铺')
    await wrapper.findAll('button').find((item) => item.text().includes('提交到队列'))!.trigger('click')
    await flushPromises()
    // 云端提供方会先弹费用确认；ComfyUI 直接入队。
    const confirm = Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"]')).find(
      (item) =>
        item.textContent?.includes('发送到云 API') ||
        item.textContent?.includes('发送到本地 ComfyUI'),
    )
    if (confirm) {
      const go = Array.from(confirm.querySelectorAll('button')).find((item) =>
        ['发送请求', '开始生成'].includes(item.textContent?.trim() ?? ''),
      )
      go!.click()
      await flushPromises()
    }

    const job = store.aiJobs[0]
    expect(job).toBeTruthy()
    expect(job.prompt).toContain('杂货铺')
    expect(job.prompt).toContain('8-bit')
    expect(job.prompt).toContain('colors or fewer')
    // 与实际后端 ApplyStyle 一致，明确选定的项目风格完整展示。
    expect(job.prompt).toContain('three-quarter top-down view')
  })

  it('picks a material template from the header popup', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('generate')
    await flushPromises()

    const open = wrapper.findAll('button').find((item) => item.text().trim() === '模板')
    expect(open).toBeTruthy()
    await open!.trigger('click')
    await flushPromises()

    const dialog = Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"]')).find(
      (item) => item.textContent?.includes('素材模板'),
    )
    expect(dialog).toBeTruthy()

    // 搜索会先缩小列表，再执行任何操作。
    const search = dialog!.querySelector<HTMLInputElement>('input[aria-label="搜索素材模板"]')
    expect(search).toBeTruthy()
    search!.value = '场景'
    search!.dispatchEvent(new Event('input'))
    await flushPromises()
    expect(dialog!.textContent).toContain('地形图集')
    expect(dialog!.textContent).not.toContain('单帧角色')

    search!.value = ''
    search!.dispatchEvent(new Event('input'))
    await flushPromises()

    const pick = Array.from(dialog!.querySelectorAll('button')).find((item) =>
      item.textContent?.includes('单帧角色'),
    )
    expect(pick).toBeTruthy()
    pick!.click()
    await flushPromises()

    // 点击仅预览；应用需要显式按钮（或双击）。
    expect(dialog!.textContent).toContain('会写入的提示词')
    expect(dialog!.textContent).toContain('全身')
    const use = Array.from(dialog!.querySelectorAll('button')).find((item) =>
      item.textContent?.includes('使用此模板'),
    )
    expect(use).toBeTruthy()
    use!.click()
    await flushPromises()

    expect(
      Array.from(document.querySelectorAll('[role="dialog"]')).some((item) =>
        item.textContent?.includes('素材模板'),
      ),
    ).toBe(false)
    const prompt = wrapper.find('textarea')
    expect((prompt.element as HTMLTextAreaElement).value).toContain('全身')
    expect(
      wrapper.findAll('button').some((item) => item.text().includes('单帧角色')),
    ).toBe(true)

    // 清除的 × 在模板按钮旁边：只去掉标记，内容保留。
    const clear = wrapper
      .findAll('button')
      .find((item) => item.attributes('title')?.startsWith('清除模板'))
    expect(clear).toBeTruthy()
    await clear!.trigger('click')
    await flushPromises()

    expect(wrapper.findAll('button').some((item) => item.text().trim() === '模板')).toBe(true)
    expect(
      wrapper.findAll('button').some((item) => item.attributes('title')?.startsWith('清除模板')),
    ).toBe(false)
    expect((wrapper.find('textarea').element as HTMLTextAreaElement).value).toBe('')
    const numbers = wrapper.findAll('input[type="number"]')
    expect((numbers[0]!.element as HTMLInputElement).value).toBe('512')
    expect((numbers[1]!.element as HTMLInputElement).value).toBe('512')
  })

  it('undoes a canvas expansion back to the previous size', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('maps')
    await flushPromises()
    await openMapInspectorTab('地图')

    const summary = store.maps[0]!
    const section = Array.from(document.querySelectorAll('section')).find((element) =>
      element.textContent?.includes('扩展画布'),
    )
    expect(section).toBeTruthy()
    const edges = section!.querySelectorAll<HTMLInputElement>('input[type="number"]')
    edges[1]!.value = '2'
    edges[1]!.dispatchEvent(new Event('input'))
    await flushPromises()
    const expand = Array.from(section!.querySelectorAll('button')).find((button) =>
      button.textContent?.includes('扩展画布'),
    )
    expand!.click()
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 30))
    await flushPromises()
    // 扩展与画笔相同：先保留在内存，显式保存之前不改磁盘。
    expect(store.maps.find((map) => map.id === summary.id)?.width).toBe(summary.width)
    expect(wrapper.text()).toContain(`${summary.width + 2}×${summary.height}`)
    const saveExpanded = Array.from(document.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === '保存',
    )!
    saveExpanded.click()
    await flushPromises()
    expect((await platform.loadMap(summary.id)).width).toBe(summary.width + 2)

    ;(document.activeElement as HTMLElement | null)?.blur()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'z', ctrlKey: true }))
    await flushPromises()

    // 撤销只改内存，磁盘上的地图要等用户保存。
    const footer = Array.from(document.querySelectorAll('footer')).find((item) =>
      item.textContent?.includes('px'),
    )
    expect(footer?.textContent).toContain(`${summary.width}×${summary.height}`)
    const expandedOnDisk = store.maps.find((map) => map.id === summary.id)
    expect(expandedOnDisk?.width).toBe(summary.width + 2)

    const save = Array.from(document.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === '保存',
    )
    expect(save).toBeTruthy()
    save!.click()
    await flushPromises()
    const restored = store.maps.find((map) => map.id === summary.id)
    expect(restored?.width).toBe(summary.width)
    expect(restored?.height).toBe(summary.height)
  })

  it('packs a tile atlas into a clean tileset from the asset library', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)

    const source = store.assets.find((asset) => asset.type === 'tile')!
    expect(source).toBeTruthy()
    if (!source.currentVersion) {
      await store.saveAssetVersion(source.id, pngDataURL(32, 32))
    }
    // 切片现在位于像素编辑器中；素材卡片不再包含它。
    store.openEditor(source.id)
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 60))
    await flushPromises()
    const slice = wrapper.findAll('button').find((button) => button.text().trim() === '切片')
    expect(slice).toBeTruthy()
    await slice!.trigger('click')
    await flushPromises()

    const dialog = Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"]')).find(
      (item) => item.textContent?.includes('切成瓦片图集'),
    )
    expect(dialog).toBeTruthy()
    expect(dialog!.textContent).toContain('瓦片图集')
    const confirm = Array.from(dialog!.querySelectorAll('button')).find((item) =>
      item.textContent?.includes('切分为图集'),
    )
    expect(confirm).toBeTruthy()
    confirm!.click()
    await flushPromises()

    // 切片只修改画布；素材在保存之前不会被改动。
    expect(wrapper.text()).toContain('已切分为')
    expect(wrapper.text()).toContain('尚未保存')
    const packed = store.assets.find((asset) => asset.id === source.id)!
    expect(packed.versions.length).toBe(source.versions.length)
    expect(packed.dimensions).toEqual(source.dimensions)
    expect(store.assets.some((asset) => asset.name === `${source.name} 图集`)).toBe(false)
  })

  it('links adopted map AI results back into the map', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)

    const summary = store.maps[0]!
    const before = await store.openMap(summary.id)
    expect(before).toBeTruthy()

    async function runJob(purpose: 'tile' | 'map' | 'prop', assetType: 'tile' | 'prop', name: string) {
      const job = await store.submitAIJob({
        provider: 'comfyui',
        prompt: `${name}，与地图风格一致`,
        negativePrompt: '',
        width: 512,
        height: 512,
        count: 1,
        seed: 3,
        assetType,
        name,
        mapId: summary.id,
        mapPurpose: purpose,
      })
      expect(job).toBeTruthy()
      const created = job!
      for (let attempt = 0; attempt < 40; attempt += 1) {
        await store.refreshAIJobs()
        if (store.aiJobs.find((item) => item.id === created.id)?.state === 'done') break
        await new Promise((resolve) => setTimeout(resolve, 50))
      }
      const settled = store.aiJobs.find((item) => item.id === created.id)!
      expect(settled.state).toBe('done')
      const asset = await store.adoptAIJobImage(created.id, 0, name)
      expect(asset).toBeTruthy()
      return { job: settled, asset: asset! }
    }

    const tile = await runJob('tile', 'tile', 'AI 地形图集')
    const tileRun = await store.attachAIAssetToMap(tile.job, tile.asset)
    expect(tileRun).toBe(summary.name)
    const withTile = await store.openMap(summary.id)
    expect(withTile!.tilesets.some((set) => set.assetId === tile.asset.id)).toBe(true)

    // 整张地图的设计会绘制地面图层，而不是新增图集。
    const whole = await runJob('map', 'tile', 'AI 整图')
    const wholeRun = await store.attachAIAssetToMap(whole.job, whole.asset)
    expect(wholeRun).toBe(summary.name)
    const withWhole = await store.openMap(summary.id)
    const wholeSet = withWhole!.tilesets.find((set) => set.assetId === whole.asset.id)
    expect(wholeSet).toBeTruthy()
    const groundLayer = withWhole!.layers.find((layer) => layer.type === 'ground')!
    expect(groundLayer.tiles.length).toBe(Math.min(16, withWhole!.width) * Math.min(16, withWhole!.height))
    expect(groundLayer.tiles.every((tile) => tile.set === withWhole!.tilesets.length - 1)).toBe(true)

    const prop = await runJob('prop', 'prop', 'AI 路灯')
    const propRun = await store.attachAIAssetToMap(prop.job, prop.asset)
    expect(propRun).toBe(summary.name)
    const withProp = await store.openMap(summary.id)
    const placed = withProp!.objects.find((object) => object.assetId === prop.asset.id)
    expect(placed).toBeTruthy()
    expect(placed!.name).toBe('AI 路灯')
  })

  it('creates the map before handing AI tileset generation to the workbench', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    await enableMockAI(store)
    store.setRoute('maps')
    await flushPromises()

    const before = store.maps.length
    const create = wrapper.findAll('button').find((item) => item.attributes('title') === '新建地图')
    expect(create).toBeTruthy()
    await create!.trigger('click')
    await flushPromises()
    const dialog = Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"]')).find(
      (item) => item.textContent?.includes('新建地图'),
    )
    expect(dialog).toBeTruthy()
    const nameInput = dialog!.querySelector('input') as HTMLInputElement | null
    expect(nameInput).toBeTruthy()
    nameInput!.value = '港镇'
    nameInput!.dispatchEvent(new Event('input'))
    await flushPromises()

    const ai = Array.from(dialog!.querySelectorAll('button')).find((item) =>
      item.textContent?.includes('AI 生成整张地图'),
    )
    expect(ai).toBeTruthy()
    ai!.click()
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 30))
    await flushPromises()

    expect(store.route).toBe('generate')
    expect(store.maps.length).toBe(before + 1)
    const created = store.maps.find((item) => item.name === '港镇')
    expect(created).toBeTruthy()
    expect(wrapper.text()).toContain('来自地图「港镇」')

    // 强制使用本地提供方，避免已保存的云端默认值
    // 在任务入队前弹出计费确认。
    const provider = wrapper
      .findAll('select')
      .find((item) => item.text().includes('ComfyUI') && item.text().includes('OpenAI'))
    if (provider) {
      await provider.setValue('comfyui')
      await flushPromises()
    }

    const submit = wrapper.findAll('button').find((item) => item.text().includes('提交到队列'))
    expect(submit).toBeTruthy()
    await submit!.trigger('click')
    await flushPromises()
    // 中文原稿先单独确认文字发送和完整译文，然后仍须确认本地生图。
    const translate = Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"] button')).find(
      (item) => item.textContent?.trim() === '发送并翻译',
    )
    expect(translate).toBeTruthy()
    translate!.click()
    await settleAIText()
    const approve = Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"] button')).find(
      (item) => item.textContent?.trim() === '确认译文',
    )
    expect(approve).toBeTruthy()
    approve!.click()
    await flushPromises()
    const go = Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"] button')).find(
      (item) => item.textContent?.trim() === '开始生成',
    )
    expect(go).toBeTruthy()
    go!.click()
    await flushPromises()
    const job = store.aiJobs.find((item) => item.name === '港镇 整图')
    expect(job).toBeTruthy()
    expect(job!.mapId).toBe(created!.id)
    expect(job!.mapPurpose).toBe('map')
  })

  it('expands the map and adds an AI-outpaint layer after adoption', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)

    const summary = store.maps[0]!
    const before = await store.openMap(summary.id)
    expect(before).toBeTruthy()
    const job = await store.submitAIJob({
      provider: 'comfyui',
      prompt: '延续地图边缘的地形与风格',
      negativePrompt: '',
      width: before!.width * before!.tileSize + 32,
      height: before!.height * before!.tileSize + 32,
      count: 1,
      seed: 0,
      assetType: 'tile',
      name: 'AI 扩边',
      mapId: summary.id,
      mapPurpose: 'outpaint',
      mapTop: 1,
      mapRight: 1,
      mapBottom: 1,
      mapLeft: 1,
    })
    expect(job).toBeTruthy()
    for (let attempt = 0; attempt < 40; attempt += 1) {
      await store.refreshAIJobs()
      if (store.aiJobs.find((item) => item.id === job!.id)?.state === 'done') break
      await new Promise((resolve) => setTimeout(resolve, 50))
    }
    const settled = store.aiJobs.find((item) => item.id === job!.id)!
    expect(settled.state).toBe('done')
    const asset = await store.adoptAIJobImage(job!.id, 0, 'AI 扩边图')
    expect(asset).toBeTruthy()
    const version = await platform.getMapOutpaintVersion(before!)
    const linked = await store.attachAIAssetToMap(settled, asset!, before!, version)
    expect(linked).toBe(summary.name)

    const expanded = await store.openMap(summary.id)
    expect(expanded!.width).toBe(before!.width + 2)
    expect(expanded!.height).toBe(before!.height + 2)
    expect(expanded!.layers.some((layer) => layer.name === 'AI 扩边')).toBe(true)
  })

  it('settles an outpaint job started from the map without leaving it', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)

    const summary = store.maps[0]!
    const before = await store.openMap(summary.id)
    expect(before).toBeTruthy()
    const job = await store.submitAIJob({
      provider: 'comfyui',
      prompt: '向四周扩展地形',
      negativePrompt: '',
      width: before!.width * before!.tileSize + 32,
      height: before!.height * before!.tileSize + 32,
      count: 1,
      seed: 0,
      assetType: 'tile',
      name: 'AI 扩边',
      mapId: summary.id,
      mapPurpose: 'outpaint',
      mapTop: 1,
      mapRight: 1,
      mapBottom: 1,
      mapLeft: 1,
    })
    expect(job).toBeTruthy()
    store.trackOutpaint(job!.id, before!, await platform.getMapOutpaintVersion(before!))

    for (let attempt = 0; attempt < 60; attempt += 1) {
      await store.refreshAIJobs()
      if (store.outpaintResult) break
      await new Promise((resolve) => setTimeout(resolve, 50))
    }
    const result = store.outpaintResult
    expect(result).toBeTruthy()
    expect(result!.error).toBe('')
    expect(result!.imageUrl).toBeTruthy()
    // 预览阶段不自动铺回地图。
    const pending = await store.openMap(summary.id)
    expect(pending!.width).toBe(before!.width)
    expect(pending!.height).toBe(before!.height)

    const adopted = await store.adoptOutpaint(job!.id)
    expect(adopted).toBe(summary.name)
    const expanded = await store.openMap(summary.id)
    expect(expanded!.width).toBe(before!.width + 2)
    expect(expanded!.height).toBe(before!.height + 2)
    expect(expanded!.layers.some((layer) => layer.name === 'AI 扩边')).toBe(true)
    expect(store.outpaintResult).toBeNull()
  })

  it('offers worldbuilding and story entries in the lore filters', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('lore')
    await flushPromises()

    expect(wrapper.text()).toContain('世界观')
    expect(wrapper.text()).toContain('故事')
    expect(wrapper.text()).toContain('术语')

    // 文献条目会隐藏档案字段，并得到一段很长的正文。
    const before = store.entities.length
    const create = wrapper.findAll('button').find((item) => item.text().includes('新建设定'))
    expect(create).toBeTruthy()
    await create!.trigger('click')
    await flushPromises()
    // 在显式保存之前不会写入任何内容。
    expect(store.entities.length).toBe(before)

    const kindSelect = wrapper
      .findAll('select')
      .find((item) => item.text().includes('世界观') && item.text().includes('术语'))
    expect(kindSelect).toBeTruthy()
    await kindSelect!.setValue('world')
    await kindSelect!.trigger('change')
    await flushPromises()

    expect(wrapper.text()).not.toContain('添加素材')
    expect(wrapper.findAll('button').some((item) => item.text().includes('生成素材'))).toBe(false)
    expect(wrapper.findAll('button').some((item) => item.text().includes('AI 扩写'))).toBe(true)
    const body = wrapper.find('textarea[aria-label="设定正文"]')
    expect(body.classes()).toContain('h-24')
    expect(body.attributes('placeholder')).toContain('历史')

    // Markdown 标题会变成可点击的大纲。
    await body.setValue(`# 历史
## 规则`)
    await flushPromises()
    expect(wrapper.text()).toContain('目录')
    expect(wrapper.findAll('button').some((item) => item.text() === '历史')).toBe(true)
    expect(wrapper.findAll('button').some((item) => item.text() === '规则')).toBe(true)

    await kindSelect!.setValue('character')
    await kindSelect!.trigger('change')
    await flushPromises()
    expect(wrapper.text()).toContain('添加素材')
    expect(wrapper.findAll('button').some((item) => item.text().includes('生成素材'))).toBe(true)
    expect(wrapper.find('textarea[aria-label="设定正文"]').classes()).toContain('h-24')

    const save = wrapper.findAll('button').find((item) => item.text().trim() === '保存')
    expect(save).toBeTruthy()
    await save!.trigger('click')
    await flushPromises()
    expect(store.entities.length).toBe(before + 1)
  })

  it('shows only the fields and AI actions that fit each lore kind', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('lore')
    await flushPromises()

    const create = wrapper.findAll('button').find((item) => item.text().includes('新建设定'))
    await create!.trigger('click')
    await flushPromises()
    const kindSelect = wrapper
      .findAll('select')
      .find((item) => item.text().includes('世界观') && item.text().includes('术语'))
    expect(kindSelect).toBeTruthy()
    await kindSelect!.setValue('character')
    await kindSelect!.trigger('change')
    await flushPromises()

    const has = (label: string) =>
      wrapper.findAll('button').some((item) => item.text().includes(label))
    const assetSelect = () => wrapper.find('select[aria-label="添加素材"]')
    const mapSelect = () => wrapper.find('select[aria-label="添加地图"]')

    // 角色：支持素材，不支持地图。
    expect(assetSelect().exists()).toBe(true)
    expect(mapSelect().exists()).toBe(false)
    expect(has('生成素材')).toBe(true)

    // 地点：支持地图，不支持素材，改为走地图交接而非素材生成。
    await kindSelect!.setValue('place')
    await kindSelect!.trigger('change')
    await flushPromises()
    expect(assetSelect().exists()).toBe(false)
    expect(mapSelect().exists()).toBe(true)
    expect(has('新建地图')).toBe(true)
    expect(has('生成素材')).toBe(false)

    // 事件与术语：只支持文本。
    for (const kind of ['event', 'term']) {
      await kindSelect!.setValue(kind)
      await kindSelect!.trigger('change')
      await flushPromises()
      expect(assetSelect().exists()).toBe(false)
      expect(mapSelect().exists()).toBe(false)
      expect(has('生成素材')).toBe(false)
      expect(has('AI 文案')).toBe(true)
      expect(has('AI 扩写')).toBe(false)
    }

    // 世界：只写文档，不含别名/素材/地图，仅使用长文 AI。
    await kindSelect!.setValue('world')
    await kindSelect!.trigger('change')
    await flushPromises()
    expect(wrapper.find('input[placeholder*="旧名"]').exists()).toBe(false)
    expect(assetSelect().exists()).toBe(false)
    expect(mapSelect().exists()).toBe(false)
    expect(has('生成素材')).toBe(false)
    expect(has('AI 扩写')).toBe(true)

    // 按类型区分的字段模板会合并，而不是重复。
    await kindSelect!.setValue('character')
    await kindSelect!.trigger('change')
    await flushPromises()
    const fill = wrapper.findAll('button').find((item) => item.text().includes('填入常用字段'))
    expect(fill).toBeTruthy()
    await fill!.trigger('click')
    await flushPromises()
    const values = wrapper.findAll('input').map((item) => (item.element as HTMLInputElement).value)
    expect(values).toContain('年龄')
    expect(values).toContain('所属')

    await kindSelect!.setValue('place')
    await kindSelect!.trigger('change')
    await flushPromises()
    await wrapper.findAll('button').find((item) => item.text().includes('填入常用字段'))!.trigger('click')
    await flushPromises()
    const nextValues = wrapper.findAll('input').map((item) => (item.element as HTMLInputElement).value)
    expect(nextValues).toContain('区域')
    expect(nextValues.filter((value) => value === '年龄')).toHaveLength(1)
  })

  it('sets the per-asset version limit in project settings', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('settings')
    await flushPromises()
    await openSettingsTab(wrapper, '项目设置')
    await openSettingsTab(wrapper, '基本信息')

    const input = wrapper.find('input[aria-label="版本保留上限"]')
    expect(input).toBeTruthy()
    await input.setValue('5')
    await input.trigger('change')
    await flushPromises()
    expect(store.session!.project.settings.versionLimit).toBe(5)
  })

  it('opens model settings from the command palette', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('dashboard')
    await flushPromises()

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true }))
    await flushPromises()
    const input = document.querySelector<HTMLInputElement>('input[aria-label="命令面板搜索"]')
    expect(input).toBeTruthy()
    input!.value = '模型配置'
    input!.dispatchEvent(new Event('input'))
    await flushPromises()

    const palette = document.querySelector('[aria-label="命令面板"]')!
    const result = Array.from(palette.querySelectorAll('button')).find((item) =>
      item.textContent?.includes('打开模型配置'),
    )
    expect(result).toBeTruthy()
    result!.click()
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 30))
    await flushPromises()

    expect(store.route).toBe('settings')
    expect(wrapper.text()).toContain('本地 ComfyUI')
    expect(store.settingsSection).toBeNull()
  })

  it('shows the fixed built-in model and persists the trigger word', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('settings')
    await flushPromises()
    await openSettingsTab(wrapper, '项目设置')
    await openSettingsTab(wrapper, '生成档案')

    // 模型固定内置：不再展示模型选择或包选择，只留需要控制的参数。
    expect(wrapper.text()).toContain('需要控制的生成参数')
    expect(wrapper.findAll('select').find((item) => item.text().includes('自动（按素材类型）'))).toBeUndefined()
    expect(wrapper.text()).not.toContain('sd_xl_base_1.0.safetensors')

    const trigger = wrapper
      .findAll('input')
      .find((item) => item.attributes('placeholder') === 'pixelstyle')
    expect(trigger).toBeTruthy()
    await trigger!.setValue('pxst')
    await trigger!.trigger('change')
    await flushPromises()
    expect(store.session!.project.settings.generation!.trigger).toBe('pxst')

    const check = wrapper.findAll('button').find((item) => item.text().includes('检查依赖'))
    expect(check).toBeTruthy()
    await check!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('已模拟依赖检查')
  })

  it('deletes an unused palette copy and protects the default one', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('settings')
    await flushPromises()
    await openSettingsTab(wrapper, '项目设置')
    await openSettingsTab(wrapper, '调色板')

    const before = store.palettes.length
    const create = wrapper.findAll('button').find((button) => button.text().includes('新建副本'))
    await create!.trigger('click')
    await flushPromises()
    expect(store.palettes.length).toBe(before + 1)

    const remove = wrapper
      .findAll('button')
      .find((button) => button.attributes('title')?.startsWith('删除调色板'))
    expect(remove).toBeTruthy()
    await remove!.trigger('click')
    await flushPromises()
    await clickDialogButton('删除调色板')
    await flushPromises()
    expect(store.palettes.length).toBe(before)
  })

  it('creates a palette copy from settings and persists it', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('settings')
    await flushPromises()
    await openSettingsTab(wrapper, '项目设置')
    await openSettingsTab(wrapper, '调色板')

    const before = store.palettes.length
    const create = wrapper.findAll('button').find((button) => button.text().includes('新建副本'))
    expect(create).toBeTruthy()
    await create!.trigger('click')
    await flushPromises()

    expect(store.palettes.length).toBe(before + 1)
    expect(store.palettes.some((palette) => palette.name.includes('副本'))).toBe(true)
    expect(wrapper.text()).toContain('项目色数上限')
  })

  it('confirms the exact payload before calling a cloud image API', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('generate')
    await flushPromises()

    const provider = wrapper.findAll('select').find((select) => select.text().includes('OpenAI'))
    expect(provider).toBeTruthy()
    await provider!.setValue('openai')
    const prompt = wrapper.find('textarea')
    await prompt.setValue('一间杂货铺，暖色招牌')
    await flushPromises()

    const submit = wrapper.findAll('button').find((button) => button.text().includes('提交到队列'))
    expect(submit).toBeTruthy()
    const before = store.aiJobs.length

    await submit!.trigger('click')
    await flushPromises()
    const box = activeDialog()
    expect(box?.textContent).toContain('一间杂货铺，暖色招牌')
    expect(box?.textContent).toContain('不会发送项目文件')
    await clickDialogButton('取消')
    expect(store.aiJobs.length).toBe(before)

    await submit!.trigger('click')
    await flushPromises()
    await clickDialogButton('发送请求')
    await flushPromises()
    expect(store.aiJobs.length).toBe(before + 1)
  })

  it('cuts an asset version into an 8-direction sheet from the asset library', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)

    const source = store.assets.find((asset) => asset.type === 'sprite') ?? store.assets[0]!
    await store.saveAssetVersion(source.id, pngDataURL(16, 16))
    await flushPromises()
    const versionsBefore = store.assets.find((asset) => asset.id === source.id)!.versions.length

    store.openEditor(source.id)
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 60))
    await flushPromises()
    const sliceButton = wrapper.findAll('button').find((button) => button.text().trim() === '切片')
    expect(sliceButton).toBeTruthy()
    await sliceButton!.trigger('click')
    await flushPromises()

    const dialog = Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"]')).find(
      (item) => item.textContent?.includes('切成精灵表'),
    )
    expect(dialog).toBeTruthy()
    const eightDir = Array.from(dialog!.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === '8 方向',
    )
    expect(eightDir).toBeTruthy()
    eightDir!.click()
    await flushPromises()

    const confirm = Array.from(dialog!.querySelectorAll('button')).find((button) =>
      button.textContent?.includes('切分为动画'),
    )
    expect(confirm).toBeTruthy()
    confirm!.click()
    await flushPromises()

    // 画布变成 8 帧动画，仍未保存。
    expect(wrapper.text()).toContain('已切分为 8 帧')
    expect(wrapper.text()).toContain('第 1 / 8 帧')
    const saved = store.assets.find((asset) => asset.id === source.id)!
    expect(saved.versions.length).toBe(versionsBefore)
    expect(store.editorAssetId).toBe(source.id)

    // 只有一个保存按钮：有帧时会变成“保存动画”并打开图集对话框。
    const saveButton = wrapper.findAll('button').find((item) => item.text().includes('保存动画'))
    expect(saveButton).toBeTruthy()
    await saveButton!.trigger('click')
    await flushPromises()
    expect(document.body.textContent).toContain('保存精灵表版本')
    const cancel = Array.from(document.querySelectorAll<HTMLButtonElement>('[role="dialog"] button')).find(
      (item) => item.textContent?.trim() === '取消',
    )
    cancel?.click()
    await flushPromises()

    // 撤销会把图集恢复原样，且不影响素材。
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'z', ctrlKey: true }))
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 30))
    expect(wrapper.text()).toContain('第 1 / 1 帧')
  })

  it('deletes finished AI jobs and refuses to drop a running one', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)

    const job = await store.submitAIJob({
      provider: 'comfyui',
      prompt: '木箱',
      negativePrompt: '',
      width: 256,
      height: 256,
      count: 1,
      seed: 1,
      assetType: 'prop',
      name: '木箱',
    })
    expect(job).toBeTruthy()
    expect(store.aiJobs.some((item) => item.id === job!.id)).toBe(true)

    // 必须先取消正在运行的任务。
    expect(await store.deleteAIJob(job!.id)).toBe(false)
    expect(store.error?.code).toBe('JOB_ACTIVE')
    expect(store.aiJobs.some((item) => item.id === job!.id)).toBe(true)

    for (let attempt = 0; attempt < 40; attempt += 1) {
      await store.refreshAIJobs()
      if (store.aiJobs.find((item) => item.id === job!.id)?.state === 'done') break
      await new Promise((resolve) => setTimeout(resolve, 50))
    }
    expect(store.aiJobs.find((item) => item.id === job!.id)?.state).toBe('done')

    expect(await store.deleteAIJob(job!.id)).toBe(true)
    expect(store.aiJobs.some((item) => item.id === job!.id)).toBe(false)
  })

  it('collapses the queue after deleting the expanded job instead of opening another', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)

    async function makeJob(name: string) {
      return store.submitAIJob({
        provider: 'comfyui',
        prompt: `${name}，像素木箱`,
        negativePrompt: '',
        width: 256,
        height: 256,
        count: 1,
        seed: 3,
        assetType: 'prop',
        name,
      })
    }
    const first = await makeJob('甲箱')
    const second = await makeJob('乙箱')
    expect(first && second).toBeTruthy()
    for (let attempt = 0; attempt < 60; attempt += 1) {
      await store.refreshAIJobs()
      const states = [first!.id, second!.id].map(
        (id) => store.aiJobs.find((job) => job.id === id)?.state,
      )
      if (states.every((state) => state === 'done')) break
      await new Promise((resolve) => setTimeout(resolve, 50))
    }

    store.setRoute('generate')
    await flushPromises()
    const cards = wrapper.findAll('article').filter((card) => card.text().includes('种子'))
    expect(cards.length).toBeGreaterThanOrEqual(2)
    const remaining = cards.length - 1
    const expanded = cards.find((card) => card.findAll('img[alt^="AI 结果"]').length > 0)
    expect(expanded).toBeTruthy()

    const remove = expanded!
      .findAll('button')
      .find((button) => button.attributes('title')?.startsWith('删除任务及其生成结果'))
    expect(remove).toBeTruthy()
    await remove!.trigger('click')
    await flushPromises()
    await clickDialogButton('删除')
    await flushPromises()

    const visible = wrapper.findAll('article').filter((card) => card.text().includes('种子'))
    expect(visible.length).toBe(remaining)
    // 删除当前打开的卡片不应自动打开其余任务中的一个。
    expect(visible.every((card) => card.findAll('img[alt^="AI 结果"]').length === 0)).toBe(true)
  })

  it('expands the map canvas and points to stitching for new content', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    store.setRoute('maps')
    await flushPromises()
    await openMapInspectorTab('地图')

    const summary = store.maps[0]!
    const section = Array.from(document.querySelectorAll('section')).find((element) =>
      element.textContent?.includes('扩展画布'),
    )
    expect(section).toBeTruthy()
    // 旧的「跳转生成台」按钮已经移除，改为在分区内直接说明两条扩展路径。
    expect(section!.textContent).toContain('地图拼接')
    expect(section!.textContent).not.toContain('地形瓦片')

    const edges = section!.querySelectorAll<HTMLInputElement>('input[type="number"]')
    expect(edges.length).toBeGreaterThanOrEqual(4)
    edges[1]!.value = '2'
    edges[1]!.dispatchEvent(new Event('input'))
    await flushPromises()

    const expand = Array.from(section!.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === '扩展画布',
    )
    expect(expand).toBeTruthy()
    expand!.click()
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 20))
    await flushPromises()

    expect((await platform.loadMap(summary.id)).width).toBe(summary.width)
    expect(wrapper.text()).toContain(`${summary.width + 2}×${summary.height}`)
    expect(wrapper.text()).toContain('已扩展至')
    const save = Array.from(document.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === '保存',
    )!
    save.click()
    await flushPromises()
    const grown = store.maps.find((map) => map.id === summary.id)
    expect(grown?.width).toBe(summary.width + 2)
  })

  it('leaves the new-map dialog closed on an empty map list and offers AI tiles', async () => {
    const { wrapper, store } = await bootApp()
    mounted = wrapper
    await openDemo(store)
    for (const summary of [...store.maps]) await store.deleteMap(summary.id)
    store.setRoute('maps')
    await flushPromises()

    expect(store.maps).toHaveLength(0)
    expect(wrapper.text()).toContain('还没有打开地图')
    // 打开地图页不应自动弹出对话框。
    expect(document.querySelector('[role="dialog"]')).toBeNull()

    const ai = Array.from(wrapper.findAll('button')).find((button) =>
      button.text().includes('AI 生成地图'),
    )
    expect(ai).toBeTruthy()
    await ai!.trigger('click')
    await flushPromises()

    expect(store.route).toBe('generate')
    const prompt = wrapper.find('textarea')
    expect((prompt.element as HTMLTextAreaElement).value).toContain('完整地图')
  })
})