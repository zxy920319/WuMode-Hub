import {
  audioTypes,
  checkSize,
  maxFrames,
  maxMedia,
  type AudioType,
  type Bytes,
  type Sources,
} from './archive'

export type Frames = { bitmaps: ImageBitmap[]; ends: number[]; fps: number }
export type Playback = { frames?: Frames; audio?: AudioBuffer; offset: number }
export function frameIndex(frames: Frames, time: number) {
  const n = frames.bitmaps.length
  if (n <= 1) return 0
  if (!frames.ends.length) return Math.floor((time * frames.fps) / 1000) % n
  const ms = time % frames.ends[n - 1]
  return frames.ends.findIndex((end) => ms < end)
}
export function release(frames?: Frames) {
  frames?.bitmaps.forEach((f) => f.close())
}

const ext = (name: string) => name.split('.').pop()?.toLowerCase()
export function sortImages(files: File[]) {
  return files
    .slice()
    .sort(
      (a, b) =>
        a.name.localeCompare(b.name, 'en', { numeric: true }) || a.name.localeCompare(b.name, 'en'),
    )
}
export async function readAssets(files: File[], current: Sources) {
  const images = sortImages(files.filter((f) => ['png', 'webp'].includes(ext(f.name) ?? '')))
  const audio = files.filter((f) => audioTypes.includes(ext(f.name) as AudioType))
  if (
    audio.length > 1 ||
    files.length !== images.length + audio.length ||
    !files.length ||
    (images.length > 1 && images.some((f) => ext(f.name) !== 'png'))
  )
    throw Error('请选择单张 PNG、一组 PNG 序列帧或一个 WebP，可附带一个 WAV、MP3 或 OGG 音效')
  if (images.length > maxFrames || files.reduce((n, f) => n + f.size, 0) > maxMedia)
    throw Error('请控制在 180 张图和 32 MiB 以内')
  const sources = { ...current }
  if (images.length) {
    sources.kind = ext(images[0].name) === 'png' ? 'png' : 'webp'
    sources.images = await Promise.all(images.map(async (f) => new Uint8Array(await f.arrayBuffer())))
  }
  if (audio.length) {
    const file = audio[0]
    sources.sound = {
      type: ext(file.name) as AudioType,
      bytes: new Uint8Array(await file.arrayBuffer()),
    }
  }
  checkSize(sources)
  return sources
}
function ascii(b: Bytes, start: number, n = 4) {
  return String.fromCharCode(...b.subarray(start, start + n))
}
function imageSize(bytes: Bytes, kind: Sources['kind']) {
  if (bytes.length < 24) throw Error('图片数据不完整')
  const v = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength)
  if (kind === 'png') {
    if (v.getUint32(0) !== 0x89504e47 || v.getUint32(4) !== 0x0d0a1a0a || ascii(bytes, 12) !== 'IHDR')
      throw Error('文件内容不是 PNG')
    return [v.getUint32(16), v.getUint32(20)]
  }
  if (ascii(bytes, 0) === 'RIFF' && ascii(bytes, 8) === 'WEBP' && bytes.length >= 30) {
    switch (ascii(bytes, 12)) {
      case 'VP8X':
        return [1 + (v.getUint32(24, true) & 0xffffff), 1 + (v.getUint32(26, true) >>> 8)]
      case 'VP8 ':
        return [v.getUint16(26, true) & 16383, v.getUint16(28, true) & 16383]
      case 'VP8L':
        return [1 + (v.getUint32(21, true) & 16383), 1 + ((v.getUint32(21, true) >>> 14) & 16383)]
    }
  }
  throw Error('文件内容不是有效的 WebP')
}

export async function decodeFrames(media: Sources): Promise<Frames | undefined> {
  if (!media.kind) return
  const frames: Frames = { bitmaps: [], ends: [], fps: media.fps }
  let pixels = 0
  function reserve(bytes: Bytes, count: number) {
    const [w, h] = imageSize(bytes, media.kind)
    pixels += w * h * count
    if (!w || !h || w > 4096 || h > 4096 || pixels > 48_000_000 || count > maxFrames || !count)
      throw Error('图片最多 4096 × 4096，全部帧合计最多 4800 万像素、180 帧')
  }
  try {
    if (media.kind === 'png') {
      for (const b of media.images) reserve(b, 1)
      for (const b of media.images)
        frames.bitmaps.push(await createImageBitmap(new Blob([b], { type: 'image/png' })))
    } else {
      const data = media.images[0]
      if (typeof ImageDecoder === 'undefined')
        throw Error('当前浏览器缺少 WebP 帧解码，请使用新版 Chrome 或 Edge')
      reserve(data, 1)
      pixels = 0
      const decoder = new ImageDecoder({ type: 'image/webp', data, preferAnimation: true })
      try {
        await Promise.all([decoder.tracks.ready, decoder.completed])
        const n = decoder.tracks.selectedTrack?.frameCount ?? 0
        reserve(data, n)
        let end = 0
        for (let i = 0; i < n; i++) {
          const { image } = await decoder.decode({ frameIndex: i })
          try {
            frames.bitmaps.push(await createImageBitmap(image))
            end += image.duration && image.duration > 0 ? image.duration / 1000 : 100
            frames.ends.push(end)
          } finally {
            image.close()
          }
        }
      } finally {
        decoder.close()
      }
    }
    return frames
  } catch (e) {
    release(frames)
    if (e instanceof DOMException) throw Error('图片解码失败，请检查图片是否完整')
    throw e
  }
}

export async function decodeAudio(source: Sources['sound']) {
  if (!source) return
  const { type, bytes } = source
  if (bytes.length > 8 * 1024 * 1024) throw Error('音效文件最多 8 MiB')
  if (!(
    (type === 'wav' && ascii(bytes, 0) === 'RIFF' && ascii(bytes, 8) === 'WAVE') ||
    (type === 'ogg' && ascii(bytes, 0) === 'OggS') ||
    (type === 'mp3' && (ascii(bytes, 0, 3) === 'ID3' || (bytes[0] === 255 && (bytes[1] & 224) === 224)))
  ))
    throw Error('音效格式与文件内容不符')
  const buffer = await new OfflineAudioContext(2, 1, 44100)
    .decodeAudioData(bytes.slice().buffer)
    .catch(() => {
      throw Error('无法解码音效，请换用 WAV、MP3 或 OGG')
    })
  if (buffer.duration > 30 || !buffer.length) throw Error('音效必须有效且不超过 30 秒')
  return buffer
}
