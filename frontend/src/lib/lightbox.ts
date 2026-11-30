import { reactive } from 'vue'

export interface LightboxOptions {
  /** 动画素材的各帧 URL；打开时显示第一帧。 */
  frames?: string[]
  fps?: number
  /** 每帧的停留时间（毫秒），在素材有记录时使用。 */
  frameDurations?: number[]
  /** false 时停在最后一帧，而不是从头开始。 */
  loop?: boolean
}

export const lightboxState = reactive({
  open: false,
  src: '',
  label: '',
  frames: [] as string[],
  fps: 8,
  frameDurations: [] as number[],
  loop: true,
})

export function openLightbox(src: string, label = '', options: LightboxOptions = {}) {
  const frames = options.frames?.filter(Boolean) ?? []
  lightboxState.src = frames[0] ?? src
  lightboxState.label = label
  lightboxState.frames = frames
  lightboxState.fps = Math.min(60, Math.max(1, Math.round(options.fps || 8)))
  lightboxState.frameDurations = options.frameDurations?.slice() ?? []
  lightboxState.loop = options.loop ?? true
  lightboxState.open = true
}

export function closeLightbox() {
  lightboxState.open = false
}
