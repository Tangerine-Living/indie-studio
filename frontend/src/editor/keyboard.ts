/**
 * 编辑器快捷键：工具面板的按键、编辑修饰键，以及
 * 播放/导航按键。每个操作都是回调，让页面保留自己的
 * 状态，映射读起来就像一个简短的分支。
 */
import { imageFromPasteEvent } from './clipboard'
import type { PixelImage } from './pixels'
import type { ToolId } from './tools'
import { actionForKey, actionTool } from './shortcuts'
import type { ShortcutMap } from './shortcuts'

export interface KeyboardDeps {
  /** 当前打开的模态框；有模态框时快捷键不应触发。 */
  modalsOpen: () => boolean
  isSpaceDown: () => boolean
  setSpaceDown: (value: boolean) => void
  isSampling: () => boolean
  stopPick: () => void
  hasDrag: () => boolean
  hasSelection: () => boolean
  hasSelectionBounds: () => boolean
  cancelInteraction: () => void
  clearSelection: () => void
  releaseRight: () => void
  render: () => void
  goBack: () => void
  save: () => Promise<void> | void
  undo: () => void
  redo: () => void
  moveActiveLayer: (delta: number) => void
  selectAllPixels: () => void
  deselect: () => void
  copySelection: () => void
  cutSelection: () => void
  hasInternalClipboard: () => boolean
  pasteInternal: () => void
  deleteSelectionContents: () => void
  togglePlayback: () => void
  selectFrame: (index: number) => void
  activeFrame: () => number
  setTool: (id: ToolId) => void
  brushSize: () => number
  setBrushSize: (value: number) => void
  zoomIn: () => void
  zoomOut: () => void
  fitZoom: () => void
  /** 可重绑的单键映射；组合键保持固定。 */
  shortcuts: () => ShortcutMap
  swapColors: () => void
  togglePixelPerfect: () => void
  toggleOnion: () => void
  pasteCentered: (image: PixelImage) => void
}


export function createKeyboard(deps: KeyboardDeps) {
  function onKeyDown(event: KeyboardEvent): void {
    if (event.key === 'Escape' && deps.isSampling()) {
      deps.stopPick()
      return
    }
    if (deps.modalsOpen()) return
    const target = event.target as HTMLElement | null
    // 表单字段自己拥有正在输入的按键。
    if (target && /^(INPUT|TEXTAREA|SELECT)$/.test(target.tagName)) return
    if (event.code === 'Space' && target?.tagName !== 'BUTTON') {
      deps.setSpaceDown(true)
      event.preventDefault()
      return
    }
    const mod = event.ctrlKey || event.metaKey
    const key = event.key.toLowerCase()
    if (mod && key === 's') {
      event.preventDefault()
      event.stopPropagation()
      void deps.save()
      return
    }
    if (mod && key === 'z') {
      event.preventDefault()
      if (event.shiftKey) deps.redo()
      else deps.undo()
      return
    }
    if (mod && key === 'y') {
      event.preventDefault()
      deps.redo()
      return
    }
    if (event.altKey && (key === 'arrowup' || key === 'arrowdown')) {
      event.preventDefault()
      deps.moveActiveLayer(key === 'arrowup' ? 1 : -1)
      return
    }
    if (mod && key === 'a') {
      event.preventDefault()
      deps.selectAllPixels()
      return
    }
    if (mod && key === 'd') {
      event.preventDefault()
      deps.deselect()
      return
    }
    if (mod && key === 'c') {
      event.preventDefault()
      deps.copySelection()
      return
    }
    if (mod && key === 'x') {
      event.preventDefault()
      deps.cutSelection()
      return
    }
    if (mod && key === 'v') {
      // 没有内部副本时，保持事件不变，让原生粘贴
      // （系统剪贴板图像）能到达 onWindowPaste。
      if (deps.hasInternalClipboard()) {
        event.preventDefault()
        deps.pasteInternal()
      }
      return
    }
    if (mod) return
    if ((key === 'delete' || key === 'backspace') && !actionForKey(deps.shortcuts(), key)) {
      if (deps.hasSelectionBounds()) {
        event.preventDefault()
        deps.deleteSelectionContents()
        return
      }
      return
    }
    const action = actionForKey(deps.shortcuts(), key)
    if (action) {
      // 按钮聚焦时 Enter 属于按钮自身（会触发点击），不抢播放。
      if (action === 'frame.play' && target?.tagName === 'BUTTON') return
      event.preventDefault()
      const tool = actionTool(action)
      if (tool) {
        deps.setTool(tool)
        return
      }
      switch (action) {
        case 'brush.smaller':
          deps.setBrushSize(Math.max(1, deps.brushSize() - 1))
          return
        case 'brush.larger':
          deps.setBrushSize(Math.min(8, deps.brushSize() + 1))
          return
        case 'color.swap':
          deps.swapColors()
          return
        case 'view.zoomIn':
          deps.zoomIn()
          return
        case 'view.zoomOut':
          deps.zoomOut()
          return
        case 'view.fit':
          deps.fitZoom()
          return
        case 'frame.play':
          deps.togglePlayback()
          return
        case 'frame.prev':
          deps.selectFrame(deps.activeFrame() - 1)
          return
        case 'frame.next':
          deps.selectFrame(deps.activeFrame() + 1)
          return
        case 'canvas.pixelPerfect':
          deps.togglePixelPerfect()
          return
        case 'canvas.onion':
          deps.toggleOnion()
          return
      }
      return
    }
    if (key === 'escape') {
      if (deps.hasSelection() || deps.hasDrag()) {
        deps.clearSelection()
        deps.cancelInteraction()
        deps.render()
        return
      }
      void deps.goBack()
    }
  }

  function onKeyUp(event: KeyboardEvent): void {
    if (event.code === 'Space') deps.setSpaceDown(false)
  }

  function onWindowBlur(): void {
    deps.setSpaceDown(false)
    deps.releaseRight()
  }

  async function onWindowPaste(event: ClipboardEvent): Promise<void> {
    if (deps.modalsOpen()) return
    const target = event.target as HTMLElement | null
    if (target && /^(INPUT|TEXTAREA|SELECT)$/.test(target.tagName)) return
    const image = await imageFromPasteEvent(event)
    if (!image) return
    event.preventDefault()
    deps.pasteCentered(image)
  }

  return { onKeyDown, onKeyUp, onWindowBlur, onWindowPaste }
}
