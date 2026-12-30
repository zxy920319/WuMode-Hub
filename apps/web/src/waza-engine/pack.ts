export type Point = { x: number; y: number }
export type Anchors = { source: Point; target: Point }
const shapes = ['ring', 'sparks', 'trail', 'dragon', 'comet', 'lightning', 'sprite', 'image'] as const
const easings = ['linear', 'in', 'out', 'smooth'] as const
export type Layer = {
  shape: (typeof shapes)[number]
  start: number
  end: number
  from: number
  to: number
  size: number
  color: string
  ease: (typeof easings)[number]
  asset?: string
  rotation: number
  scaleTo: number
  opacity: number
}
export type Cue = { at: number; ms: number; hz: number; toHz: number }
export type Pack = {
  version: 1
  name: string
  duration: number
  curve: [number, number]
  layers: Layer[]
  sounds: Cue[]
  assets: Record<string, string>
}
export const maxBytes = 65536
function fail(field: string): never {
  throw Error('请检查 ' + field)
}
function record(value: unknown, keys: string[], path: string): Record<string, unknown> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) fail(path)
  for (const key of Object.keys(value)) if (!keys.includes(key)) fail(path + '.' + key)
  return value as Record<string, unknown>
}
function number(v: unknown, min: number, max: number, path: string) {
  if (typeof v !== 'number' || !Number.isFinite(v) || v < min || v > max)
    fail(path + ' (' + min + ' – ' + max + ')')
  return v
}
function choice<T extends string>(value: unknown, list: readonly T[], path: string): T {
  return list.find((item) => item === value) ?? fail(path)
}
function list(value: unknown, max: number, path: string): unknown[] {
  if (!Array.isArray(value) || value.length > max) fail(path)
  return value
}
export function parsePack(text: string, hasImage = false): Pack {
  if (new TextEncoder().encode(text).length > maxBytes) fail('文件大小，最多 64 KiB')
  let data: unknown
  try {
    data = JSON.parse(text)
  } catch {
    fail('JSON 语法')
  }
  const p = record(data, ['version', 'name', 'duration', 'curve', 'layers', 'sounds', 'assets'], 'pack')
  if (p.version !== 1) fail('version，当前仅支持 1')
  if (typeof p.name !== 'string' || !p.name.trim() || p.name.length > 32) fail('name')
  const duration = number(p.duration, 200, 10000, 'duration')
  const curve = list(p.curve, 2, 'curve')
  // Only short, numeric polygons. No SVG markup, external URLs, scripts or file access.
  const assets: Record<string, string> = Object.create(null)
  const raw = p.assets === undefined ? {} : p.assets
  if (!raw || typeof raw !== 'object' || Array.isArray(raw) || Object.keys(raw).length > 12)
    fail('assets')
  for (const [id, path] of Object.entries(raw)) {
    if (
      !/^[a-z][a-z0-9-]{0,30}$/.test(id) ||
      typeof path !== 'string' ||
      path.length > 1200 ||
      !/^M -?\d{1,3} -?\d{1,3}( L -?\d{1,3} -?\d{1,3}){2,64} Z$/.test(path)
    )
      fail('assets.' + id)
    assets[id] = path
  }
  const layers = list(p.layers, 16, 'layers').map((raw, i): Layer => {
    const f = 'layers[' + i + '].'
    const l = record(
      raw,
      [
        'shape',
        'start',
        'end',
        'from',
        'to',
        'size',
        'color',
        'ease',
        'asset',
        'rotation',
        'scaleTo',
        'opacity',
      ],
      f.slice(0, -1),
    )
    const shape = choice(l.shape, shapes, f + 'shape')
    if (shape === 'image' && !hasImage) fail('图片图层，需要先导入素材或完整 .waza 包')
    if (typeof l.color !== 'string' || !/^#[0-9a-f]{6}$/i.test(l.color)) fail(f + 'color')
    const start = number(l.start, 0, duration - 1, f + 'start')
    const from = number(l.from, 0, 1, f + 'from')
    if (
      shape === 'sprite'
        ? typeof l.asset !== 'string' || !Object.hasOwn(assets, l.asset)
        : l.asset !== undefined
    )
      fail(f + 'asset')
    return {
      shape,
      start,
      end: number(l.end, start + 1, duration, f + 'end'),
      from,
      to: number(l.to === undefined ? from : l.to, 0, 1, f + 'to'),
      color: l.color,
      size: number(l.size, 1, 160, f + 'size'),
      ease: choice(l.ease === undefined ? 'linear' : l.ease, easings, f + 'ease'),
      rotation: number(l.rotation === undefined ? 0 : l.rotation, -1440, 1440, f + 'rotation'),
      scaleTo: number(l.scaleTo === undefined ? 1 : l.scaleTo, 0, 4, f + 'scaleTo'),
      opacity: number(l.opacity === undefined ? 1 : l.opacity, 0, 1, f + 'opacity'),
      asset: l.asset as string | undefined,
    }
  })
  if (!layers.length) fail('layers 至少需要一层')
  if (hasImage && !layers.some((l) => l.shape === 'image')) fail('素材包中需要 image 图层')
  const sounds = list(p.sounds === undefined ? [] : p.sounds, 8, 'sounds').map((raw, i) => {
    const f = 'sounds[' + i + ']'
    const s = record(raw, ['at', 'ms', 'hz', 'toHz'], f)
    const at = number(s.at, 0, duration - 10, f + '.at')
    return {
      at,
      ms: number(s.ms, 10, Math.min(1500, duration - at), f + '.ms'),
      hz: number(s.hz, 40, 4000, f + '.hz'),
      toHz: number(s.toHz, 40, 4000, f + '.toHz'),
    }
  })
  return {
    version: 1,
    name: p.name.trim(),
    duration,
    layers,
    sounds,
    assets,
    curve: [number(curve[0], -1, 1, 'curve[0]'), number(curve[1], -1, 1, 'curve[1]')],
  }
}

// Cubic Bézier. Handles are displaced along the path normal in units of path length.
export function position(a: Anchors, curve: Pack['curve'], u: number): Point {
  const { source: s, target: t } = a,
    dx = t.x - s.x,
    dy = t.y - s.y
  const offset = 3 * u * (1 - u) * ((1 - u) * curve[0] + u * curve[1])
  return { x: s.x + dx * u - dy * offset, y: s.y + dy * u + dx * offset }
}
export function sample(layer: Layer, time: number) {
  const t = (time - layer.start) / (layer.end - layer.start)
  if (t < 0 || t >= 1) return
  const u = { linear: t, in: t * t, out: t * (2 - t), smooth: t * t * (3 - 2 * t) }[layer.ease]
  return {
    t,
    u,
    distance: layer.from + (layer.to - layer.from) * u,
    size: layer.size * (1 + (layer.scaleTo - 1) * u),
    angle: (layer.rotation * u * Math.PI) / 180,
    opacity: layer.opacity * Math.min(1, t * 12, (1 - t) * 9),
  }
}
