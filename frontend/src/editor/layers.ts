/**
 * 图层面板操作：选择、可见性、不透明度、重命名、增删、
 * 排序与拖动状态。文档通过 getter 原地修改，
 * 页面只提供变更回调。
 */
import { ref } from 'vue'
import { clamp } from '../lib/utils'
import {
  createLayer,
  duplicateLayer,
  layerById,
  mergeLayerDown,
  moveLayer,
  reorderLayers,
} from './document'
import type { EditorDoc } from './document'

export interface LayersDeps {
  getDoc: () => EditorDoc | null
  bumpLayers: () => void
  invalidate: () => void
  markDirty: () => void
  render: () => void
  pushUndo: () => void
}

export function createLayers(deps: LayersDeps) {
  const renamingLayerId = ref<string | null>(null)
  const draggingLayerId = ref<string | null>(null)
  const dropLayerId = ref<string | null>(null)
  /**
   * 行可以拖动，但不能从控件上拖动：拖动不透明度
   * 滑块必须移动滑块，而不是图层。`draggable` 在
   * mousedown 时决定，而 mousedown 总是先于 dragstart。
   */
  const layerDragEnabled = ref(true)

  function selectLayer(id: string): void {
    const doc = deps.getDoc()
    if (!doc) return
    doc.activeLayerId = id
    deps.bumpLayers()
  }

  /** 层栈位置辅助：列表按从上到下绘制，数组按从下到上存储。 */
  function canMoveLayer(id: string, delta: number): boolean {
    const doc = deps.getDoc()
    if (!doc) return false
    const index = doc.layers.findIndex((layer) => layer.id === id)
    if (index < 0) return false
    const target = index + delta
    return target >= 0 && target < doc.layers.length
  }

  function canMergeDown(id: string): boolean {
    const doc = deps.getDoc()
    return doc ? doc.layers.findIndex((layer) => layer.id === id) > 0 : false
  }

  function onLayerMouseDown(event: MouseEvent): void {
    const target = event.target as HTMLElement | null
    layerDragEnabled.value = !target?.closest('input, button')
  }

  function onLayerDragStart(id: string, event: DragEvent): void {
    draggingLayerId.value = id
    if (event.dataTransfer) {
      event.dataTransfer.effectAllowed = 'move'
      event.dataTransfer.setData('text/plain', id)
    }
  }

  function onLayerDragOver(id: string, event: DragEvent): void {
    if (!draggingLayerId.value || draggingLayerId.value === id) return
    event.preventDefault()
    if (event.dataTransfer) event.dataTransfer.dropEffect = 'move'
    dropLayerId.value = id
  }

  function resetLayerDrag(): void {
    draggingLayerId.value = null
    dropLayerId.value = null
    layerDragEnabled.value = true
  }

  function onLayerDrop(id: string): void {
    const doc = deps.getDoc()
    const dragged = draggingLayerId.value
    resetLayerDrag()
    if (!doc || !dragged || dragged === id) return
    const visual = [...doc.layers].reverse().map((layer) => layer.id)
    const target = visual.indexOf(id)
    if (target < 0) return
    deps.pushUndo()
    if (!reorderLayers(doc, dragged, target)) return
    deps.invalidate()
    deps.bumpLayers()
    deps.markDirty()
    deps.render()
  }

  function moveActiveLayer(id: string, delta: number): void {
    const doc = deps.getDoc()
    if (!doc || !canMoveLayer(id, delta)) return
    deps.pushUndo()
    moveLayer(doc, id, delta)
    deps.invalidate()
    deps.bumpLayers()
    deps.markDirty()
    deps.render()
  }

  function duplicateActiveLayer(id: string): void {
    const doc = deps.getDoc()
    if (!doc) return
    deps.pushUndo()
    const copy = duplicateLayer(doc, id)
    if (!copy) return
    doc.activeLayerId = copy.id
    deps.invalidate()
    deps.bumpLayers()
    deps.markDirty()
    deps.render()
  }

  function mergeActiveDown(id: string): void {
    const doc = deps.getDoc()
    if (!doc || !canMergeDown(id)) return
    deps.pushUndo()
    mergeLayerDown(doc, id)
    deps.invalidate()
    deps.bumpLayers()
    deps.markDirty()
    deps.render()
  }

  function commitRename(id: string, event: Event): void {
    const doc = deps.getDoc()
    const layer = doc ? layerById(doc, id) : undefined
    const value = (event.target as HTMLInputElement).value.trim()
    renamingLayerId.value = null
    if (!layer || !value || value === layer.name) return
    deps.pushUndo()
    layer.name = value
    deps.bumpLayers()
    deps.markDirty()
  }

  function addLayer(): void {
    const doc = deps.getDoc()
    if (!doc) return
    deps.pushUndo()
    const layer = createLayer(`图层 ${doc.layers.length + 1}`, doc.width, doc.height, doc.frameCount)
    doc.layers.push(layer)
    doc.activeLayerId = layer.id
    deps.invalidate()
    deps.bumpLayers()
    deps.markDirty()
    deps.render()
  }

  function removeLayer(id: string): void {
    const doc = deps.getDoc()
    if (!doc || doc.layers.length <= 1) return
    const index = doc.layers.findIndex((layer) => layer.id === id)
    if (index < 0) return
    deps.pushUndo()
    doc.layers.splice(index, 1)
    if (doc.activeLayerId === id) {
      doc.activeLayerId = doc.layers[Math.min(index, doc.layers.length - 1)].id
    }
    deps.invalidate()
    deps.bumpLayers()
    deps.markDirty()
    deps.render()
  }

  function toggleVisible(id: string): void {
    const doc = deps.getDoc()
    const layer = doc ? layerById(doc, id) : undefined
    if (!layer) return
    layer.visible = !layer.visible
    deps.invalidate()
    deps.bumpLayers()
    deps.markDirty()
    deps.render()
  }

  function setOpacity(id: string, event: Event): void {
    const doc = deps.getDoc()
    const layer = doc ? layerById(doc, id) : undefined
    if (!layer) return
    const value = Number((event.target as HTMLInputElement).value)
    layer.opacity = clamp(value / 100, 0, 1)
    deps.invalidate()
    deps.bumpLayers()
    deps.markDirty()
    deps.render()
  }

  return {
    renamingLayerId,
    draggingLayerId,
    dropLayerId,
    layerDragEnabled,
    selectLayer,
    canMoveLayer,
    canMergeDown,
    onLayerMouseDown,
    onLayerDragStart,
    onLayerDragOver,
    resetLayerDrag,
    onLayerDrop,
    moveActiveLayer,
    duplicateActiveLayer,
    mergeActiveDown,
    commitRename,
    addLayer,
    removeLayer,
    toggleVisible,
    setOpacity,
  }
}
