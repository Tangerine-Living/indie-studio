/**
 * 取色：背景去除（去底）控件、换色
 * 来源，以及画笔吸管。它们共用同一份“下一次画布点击
 * 要填入什么”的状态，因此放在一起，页面只需绑定它们。
 */
import { ref } from 'vue'
import { borderPalette, keyColors, matteHex, parseMatteColor } from './matte'
import type { MatteColor } from './matte'
import { activeLayerImage } from './document'
import type { EditorDoc } from './document'
import { pixelAt } from './pixels'
import type { PixelImage, RGBA } from './pixels'
import type { ToolId } from './tools'

export type PickTarget = 'matte' | 'recolor' | 'brush' | null

export interface SamplingDeps {
  getDoc: () => EditorDoc | null
  /** 当前帧的合成图，即吸管读取的内容。 */
  getComposite: () => PixelImage | null
  getTool: () => ToolId
  setTool: (id: ToolId) => void
  setColor: (hex: string) => void
  setSecondaryColor: (hex: string) => void
  setRecolorFrom: (hex: string) => void
  clearLoupe: () => void
  /** 编辑器自身语气的简短提示。 */
  notify: (text: string) => void
  pushUndo: () => void
  invalidate: () => void
  markDirty: () => void
  bumpLayer: () => void
  render: () => void
  toHex: (pixel: RGBA) => string
}

export function createSampling(deps: SamplingDeps) {
  const matteColor = ref('')
  const matteTolerance = ref(24)
  /** 整图模式会去除未与边缘连通的外框或网格线。 */
  const matteGlobal = ref(false)
  const pickingMatte = ref(false)
  /** 下一次画布点击应填入的内容：去底颜色或换色来源。 */
  const pickTarget = ref<PickTarget>(null)
  const matteNotice = ref('')

  let toolBeforePick: ToolId | null = null

  function setMatteColor(hex: string): void {
    matteColor.value = hex.slice(0, 7).toLowerCase()
    matteNotice.value = ''
  }

  /** 取画布边缘的主色。 */
  function pickMatteColorsAuto(): void {
    const doc = deps.getDoc()
    if (!doc) return
    const palette = borderPalette(activeLayerImage(doc), 1)
    if (palette.length === 0) {
      matteNotice.value = '边缘没有可识别的颜色'
      return
    }
    matteColor.value = matteHex(palette[0])
    matteNotice.value = `取到 ${matteColor.value}`
  }

  function startPick(target: 'matte' | 'recolor' | 'brush'): void {
    if (pickTarget.value === target) {
      stopPick()
      return
    }
    pickTarget.value = target
    pickingMatte.value = target === 'matte'
    toolBeforePick = deps.getTool()
    deps.setTool('eyedropper')
    matteNotice.value = '点画布上的颜色即取色'
  }

  function toggleMattePicker(): void {
    startPick('matte')
  }

  function stopPick(): void {
    pickTarget.value = null
    deps.clearLoupe()
    pickingMatte.value = false
    if (toolBeforePick) deps.setTool(toolBeforePick)
    toolBeforePick = null
    matteNotice.value = ''
  }

  function applyMatte(): void {
    const doc = deps.getDoc()
    if (!doc) return
    const colors = [parseMatteColor(matteColor.value)].filter(
      (entry): entry is MatteColor => entry !== null,
    )
    if (colors.length === 0) {
      matteNotice.value = '先取一个背景色'
      return
    }
    deps.pushUndo()
    const cleared = keyColors(activeLayerImage(doc), {
      colors,
      tolerance: matteTolerance.value,
      contiguous: !matteGlobal.value,
    })
    deps.invalidate()
    deps.markDirty()
    deps.bumpLayer()
    deps.render()
    matteNotice.value = cleared > 0 ? `清掉 ${cleared} 个像素` : '没有匹配的像素'
  }

  /** 把取到的一个像素应用到请求它的控件。 */
  function pickColor(x: number, y: number, secondary = false): void {
    const composite = deps.getComposite()
    if (!composite) return
    const picked = pixelAt(composite, x, y)
    if (picked.a === 0) return
    const hex = deps.toHex(picked).slice(0, 7)
    if (pickTarget.value === 'matte') {
      setMatteColor(hex)
      // 一次点击，一种颜色：取色器会立即自行关闭。
      stopPick()
      return
    }
    if (pickTarget.value === 'recolor') {
      deps.setRecolorFrom(hex)
      stopPick()
      deps.notify(`原色已取为 ${hex}`)
      return
    }
    if (pickTarget.value === 'brush') {
      deps.setColor(hex)
      stopPick()
      deps.notify(`画笔颜色取为 ${hex}`)
      return
    }
    if (secondary) {
      deps.setSecondaryColor(hex)
      deps.notify(`背景色取为 ${hex}`)
      return
    }
    deps.setColor(hex)
  }

  return {
    matteColor,
    matteTolerance,
    matteGlobal,
    pickingMatte,
    pickTarget,
    matteNotice,
    setMatteColor,
    pickMatteColorsAuto,
    startPick,
    toggleMattePicker,
    stopPick,
    applyMatte,
    pickColor,
  }
}
