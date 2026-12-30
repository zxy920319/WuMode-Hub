import { parsePack, maxBytes } from './pack'

export const maxMedia = 32 * 1024 * 1024
export const maxArchive = maxMedia + maxBytes + 32768
export const maxFrames = 180
export const audioTypes = ['wav', 'mp3', 'ogg'] as const
export type AudioType = (typeof audioTypes)[number]
export type Bytes = Uint8Array<ArrayBuffer>
export type Sources = {
  images: Bytes[]
  kind: 'png' | 'webp' | null
  fps: number
  sound?: { type: AudioType; bytes: Bytes }
  offset: number
}
export const emptySources = (): Sources => ({ images: [], kind: null, fps: 24, offset: 0 })
export function checkSize(media: Sources) {
  if (
    media.images.length > maxFrames ||
    media.images.reduce((n, b) => n + b.length, media.sound?.bytes.length ?? 0) > maxMedia
  )
    throw Error('每包最多 180 张图，素材合计最多 32 MiB')
}

// ZIP STORE only. Fixed paths and no extraction to disk. Comparing canonical headers
// also checks CRC, sizes, offsets, duplicate names and the entire central directory.
const encoder = new TextEncoder()
const decoder = new TextDecoder('utf-8', { fatal: true })
const table = Uint32Array.from({ length: 256 }, (_, c) => {
  for (let i = 0; i < 8; i++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1
  return c
})
function crc32(bytes: Bytes) {
  let c = -1
  for (const b of bytes) c = table[(c ^ b) & 255] ^ (c >>> 8)
  return (c ^ -1) >>> 0
}
function invalid(): never {
  throw Error('招式包已损坏或格式不受支持，请重新导出 .waza')
}
function header(length: number) {
  const bytes = new Uint8Array(length)
  const v = new DataView(bytes.buffer)
  return {
    bytes,
    short: (p: number, n: number) => v.setUint16(p, n, true),
    long: (p: number, n: number) => v.setUint32(p, n, true),
  }
}
function zip(entries: Map<string, Bytes>) {
  const locals: Bytes[] = [],
    directory: Bytes[] = []
  let pos = 0,
    dirSize = 0
  for (const [path, data] of entries) {
    const name = encoder.encode(path)
    const local = header(30 + name.length)
    local.long(0, 0x04034b50)
    local.short(4, 20)
    local.short(12, 33) // 1980-01-01
    local.long(14, crc32(data))
    local.long(18, data.length)
    local.long(22, data.length)
    local.short(26, name.length)
    local.bytes.set(name, 30)
    const central = header(46 + name.length)
    central.long(0, 0x02014b50)
    central.short(4, 20)
    central.bytes.set(local.bytes.subarray(4, 30), 6)
    central.long(42, pos)
    central.bytes.set(name, 46)
    locals.push(local.bytes, data)
    directory.push(central.bytes)
    pos += local.bytes.length + data.length
    dirSize += central.bytes.length
  }
  const end = header(22)
  end.long(0, 0x06054b50)
  end.short(8, entries.size)
  end.short(10, entries.size)
  end.long(12, dirSize)
  end.long(16, pos)
  return { locals, directory: [...directory, end.bytes], length: pos + dirSize + 22 }
}
function unzip(bytes: Bytes) {
  if (bytes.length > maxArchive || bytes.length < 22) invalid()
  const v = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength)
  const files = new Map<string, Bytes>()
  let p = 0
  while (p + 30 <= bytes.length && v.getUint32(p, true) === 0x04034b50) {
    const length = v.getUint32(p + 18, true),
      nameSize = v.getUint16(p + 26, true)
    const start = p + 30 + nameSize
    if (!length || nameSize > 32 || start + length > bytes.length || files.size >= maxFrames + 2)
      invalid()
    const name = decoder.decode(bytes.subarray(p + 30, start))
    if (
      files.has(name) ||
      !/^(manifest\.json|frames\/\d{3}\.png|image\.webp|sound\.(wav|mp3|ogg))$/.test(name)
    )
      invalid()
    files.set(name, bytes.subarray(start, start + length))
    p = start + length
  }
  const check = zip(files)
  if (check.length !== bytes.length) invalid()
  let offset = 0
  for (const item of [...check.locals, ...check.directory]) {
    if (item.buffer !== bytes.buffer && item.some((b, i) => bytes[offset + i] !== b)) invalid()
    offset += item.length
  }
  return files
}
const path = (kind: Sources['kind'], i: number) =>
  kind === 'webp' ? 'image.webp' : 'frames/' + String(i).padStart(3, '0') + '.png'

export function bundle(text: string, media: Sources) {
  checkSize(media)
  const { kind, images, fps, sound, offset } = media
  const pack = parsePack(text, !!kind)
  if (
    !(
      (kind === null && images.length === 0) ||
      (kind === 'png' && images.length > 0) ||
      (kind === 'webp' && images.length === 1)
    ) ||
    images.some((b) => !b.byteLength) ||
    (sound && (!audioTypes.includes(sound.type) || !sound.bytes.length))
  )
    invalid()
  if (
    !Number.isInteger(fps) ||
    fps < 1 ||
    fps > 60 ||
    !Number.isInteger(offset) ||
    offset < 0 ||
    offset >= pack.duration
  )
    invalid()
  const manifest = encoder.encode(
    JSON.stringify({
      version: 1,
      timeline: JSON.parse(text),
      kind,
      count: images.length,
      fps,
      sound: sound?.type ?? null,
      offset,
    }),
  )
  if (manifest.length > maxBytes) throw Error('配置过大，最多 64 KiB')
  const entries = new Map([['manifest.json', manifest]])
  images.forEach((bytes, i) => entries.set(path(kind, i), bytes))
  if (sound) entries.set('sound.' + sound.type, sound.bytes)
  const { locals, directory } = zip(entries)
  return new Blob([...locals, ...directory], { type: 'application/zip' })
}
export function unpack(bytes: Bytes) {
  const files = unzip(bytes)
  function take(name: string) {
    const data = files.get(name)
    if (!data) invalid()
    files.delete(name)
    return data
  }
  const manifest = take('manifest.json')
  if (manifest.length > maxBytes) invalid()
  let raw
  try {
    raw = JSON.parse(decoder.decode(manifest))
  } catch {
    invalid()
  }
  if (
    !raw ||
    raw.version !== 1 ||
    Object.keys(raw).some(
      (k) => !['version', 'timeline', 'kind', 'count', 'fps', 'sound', 'offset'].includes(k),
    )
  )
    invalid()
  const { kind, count, fps, sound, offset } = raw
  if (
    !Number.isInteger(count) ||
    count < 0 ||
    count > maxFrames ||
    !(
      (kind === null && count === 0) ||
      (kind === 'png' && count > 0) ||
      (kind === 'webp' && count === 1)
    ) ||
    !Number.isInteger(fps) ||
    fps < 1 ||
    fps > 60 ||
    (sound !== null && !audioTypes.includes(sound))
  )
    invalid()
  const text = JSON.stringify(raw.timeline)
  if (!text) invalid()
  const pack = parsePack(text, !!kind)
  if (!Number.isInteger(offset) || offset < 0 || offset >= pack.duration) invalid()
  const media: Sources = {
    kind,
    fps,
    offset,
    images: Array.from({ length: count }, (_, i) => take(path(kind, i))),
  }
  if (sound) media.sound = { type: sound, bytes: take('sound.' + sound) }
  if (files.size) invalid()
  checkSize(media)
  return { text, media }
}
