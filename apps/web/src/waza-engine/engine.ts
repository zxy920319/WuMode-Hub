import { parsePack, type Anchors, type Pack } from './pack'
import { paint } from './render'
import type { Playback } from './media'

/** One transparent surface, one active performance. Host owns layout and input. */
export class WazaEngine {
  private ctx: CanvasRenderingContext2D
  private audio?: AudioContext
  private nodes = new Set<AudioScheduledSourceNode>()
  private media?: Playback
  private frame: number | null = null
  private base = 0
  private clock = 0
  private speed = 1
  private volume = 0
  private pack: Pack
  private time = 0
  private anchors: Anchors
  scale = 1
  onFrame?: (time: number, playing: boolean) => void
  constructor(canvas: HTMLCanvasElement, json: string, anchors: Anchors) {
    this.ctx = canvas.getContext('2d')!
    this.pack = parsePack(json)
    this.anchors = anchors
  }
  get duration() {
    return this.pack.duration
  }
  get playing() {
    return this.frame !== null
  }
  get currentTime() {
    return this.time
  }
  load(json: string, media?: Playback) {
    const pack = parsePack(json, !!media?.frames)
    this.stop()
    this.pack = pack
    this.media = media
  }
  setAnchors(anchors: Anchors) {
    this.anchors = anchors
    this.render()
  }
  private clear() {
    const c = this.ctx
    c.save()
    c.resetTransform()
    c.clearRect(0, 0, c.canvas.width, c.canvas.height)
    c.restore()
  }
  render() {
    this.clear()
    paint(this.ctx, this.pack, this.anchors, this.time, this.scale, this.media?.frames)
  }
  private silence() {
    for (const node of this.nodes) {
      node.stop()
      node.disconnect()
    }
    this.nodes.clear()
  }
  private schedule() {
    this.silence()
    if (!this.volume || !globalThis.AudioContext) return
    try {
      const ac = (this.audio ??= new AudioContext())
      if (ac.state === 'suspended') void ac.resume().catch(() => this.silence())
      if (this.media?.audio) {
        const { audio, offset } = this.media
        const elapsed = Math.max(0, this.time - offset) / 1000
        if (elapsed >= audio.duration) return
        const node = ac.createBufferSource(),
          gain = ac.createGain()
        node.buffer = audio
        node.playbackRate.value = this.speed
        gain.gain.value = this.volume
        node.connect(gain).connect(ac.destination)
        this.nodes.add(node)
        node.onended = () => {
          node.disconnect()
          this.nodes.delete(node)
        }
        const now = ac.currentTime
        node.start(now + Math.max(0, offset - this.time) / 1000 / this.speed, elapsed)
        node.stop(now + (this.duration - this.time) / 1000 / this.speed)
        return
      }
      for (const cue of this.pack.sounds) {
        if (cue.at < this.time) continue
        const start = ac.currentTime + (cue.at - this.time) / 1000 / this.speed
        const length = cue.ms / 1000 / this.speed
        const osc = ac.createOscillator(),
          gain = ac.createGain()
        this.nodes.add(osc)
        osc.frequency.setValueAtTime(cue.hz, start)
        osc.frequency.exponentialRampToValueAtTime(cue.toHz, start + length)
        gain.gain.setValueAtTime(0, start)
        gain.gain.linearRampToValueAtTime(this.volume * 0.09, start + length * 0.1)
        gain.gain.exponentialRampToValueAtTime(0.0001, start + length)
        osc.connect(gain).connect(ac.destination)
        osc.onended = () => {
          osc.disconnect()
          this.nodes.delete(osc)
        }
        osc.start(start)
        osc.stop(start + length)
      }
    } catch {
      this.silence()
    } // Audio disabled by host; visual playback remains usable.
  }
  setVolume(volume: number) {
    if (!Number.isFinite(volume) || volume < 0 || volume > 1) throw RangeError('volume')
    this.volume = volume
    if (this.playing) this.schedule()
  }
  setSpeed(speed: number) {
    if (!Number.isFinite(speed) || speed < 0.25 || speed > 3) throw RangeError('speed')
    this.speed = speed
    if (this.playing) this.play(this.time)
  }
  private tick = (now: number) => {
    this.time = Math.min(this.duration, this.base + Math.max(0, now - this.clock) * this.speed)
    if (this.time >= this.duration) {
      this.pause()
      this.clear()
      return
    }
    try {
      this.render()
    } catch (error) {
      this.stop()
      throw error
    }
    this.frame = requestAnimationFrame(this.tick)
    this.onFrame?.(this.time, true)
  }
  play(from = 0) {
    if (!Number.isFinite(from) || from < 0 || from >= this.duration) throw RangeError('from')
    this.halt()
    this.time = this.base = from
    this.clock = performance.now()
    this.schedule()
    this.tick(this.clock)
  }
  private halt() {
    if (this.frame !== null) cancelAnimationFrame(this.frame)
    this.frame = null
    this.silence()
  }
  pause() {
    this.halt()
    this.onFrame?.(this.time, false)
  }
  seek(ms: number) {
    if (!Number.isFinite(ms)) throw RangeError('time')
    this.halt()
    this.time = Math.min(this.duration, Math.max(0, ms))
    this.render()
    this.onFrame?.(this.time, false)
  }
  stop() {
    this.halt()
    this.time = 0
    this.clear()
    this.onFrame?.(0, false)
  }
  dispose() {
    this.stop()
    if (this.audio) void this.audio.close()
    this.audio = undefined
  }
}
