import { position, sample, type Pack, type Anchors, type Point } from './pack'
import { frameIndex, type Frames } from './media'
type Ctx = CanvasRenderingContext2D
const TAU = Math.PI * 2
const rand = (i: number) => {
  const r = Math.sin(i * 47.13 + 1) * 7865.5
  return r - Math.floor(r)
}
function glow(c: Ctx, p: Point, r: number, color: string) {
  if (r <= 0) return
  const g = c.createRadialGradient(p.x, p.y, 0, p.x, p.y, r)
  g.addColorStop(0, color)
  g.addColorStop(0.28, color + '66')
  g.addColorStop(1, color + '00')
  c.fillStyle = g
  c.fillRect(p.x - r, p.y - r, 2 * r, 2 * r)
}
function line(c: Ctx, ps: Point[], width: number, color: string) {
  c.beginPath()
  for (const p of ps) c.lineTo(p.x, p.y)
  c.strokeStyle = color
  c.lineWidth = width
  c.stroke()
}
function burst(c: Ctx, p: Point, r: number, color: string, t: number) {
  for (let i = 0; i < 54; i++) {
    const a = rand(i) * TAU,
      dx = Math.cos(a) * r,
      dy = Math.sin(a) * r
    const u = (1 - (1 - t) ** 3) * (0.15 + rand(i + 90)),
      v = u - t * (1 - t) * rand(i + 50)
    line(
      c,
      [
        { x: p.x + dx * u, y: p.y + dy * u },
        { x: p.x + dx * v, y: p.y + dy * v },
      ],
      0.6 + rand(i) * 2,
      i % 4 ? color : '#fff8cb',
    )
  }
}

// Original profile drawn in local coordinates. The mane follows the same clock as the spine.
function dragon(c: Ctx, color: string, t: number) {
  function draw(d: string, fill: string, stroke?: string, width = 1) {
    const path = new Path2D(d)
    if (fill) {
      c.fillStyle = fill
      c.fill(path)
    }
    if (stroke) {
      c.strokeStyle = stroke
      c.lineWidth = width
      c.stroke(path)
    }
  }
  const ivory = '#ffffdf',
    dark = '#052033',
    gold = '#ffd589'
  for (let i = 0; i < 22; i++) {
    const y = (rand(i) - 0.6) * 74,
      dx = 55 + rand(i + 10) * 100,
      dy = y * 1.7 + Math.sin(t * 18 + i) * 14
    draw(
      'M 9 2 Q -38 ' + y + ' -' + dx + ' ' + dy + ' Q -61 ' + y * 0.4 + ' -9 12',
      i % 3 ? color + '44' : color + '99',
      i % 5 ? color + '77' : ivory,
      0.75,
    )
  }
  // Two branching antlers.
  draw(
    'M -4 -14 Q -35 -48 -59 -50 L -40 -39 Q -80 -53 -99 -87 Q -93 -62 -74 -50 Q -100 -51 -125 -74 Q -107 -41 -60 -40 Q -31 -35 -19 -9 Z',
    gold,
  )
  draw(
    'M 7 -14 Q -18 -47 -20 -67 L -22 -49 Q -45 -71 -44 -92 Q -51 -72 -39 -57 Q -57 -67 -72 -88 Q -65 -61 -33 -48 L -10 -10 Z',
    ivory,
  )
  draw(
    'M -37 -5 L -78 -31 Q -55 -8 -57 0 L -32 11 L -54 27 L -27 26 L -42 50 L -12 32 L -20 56 Q 2 44 14 29 L 32 41 L 48 36 L 56 24 L 29 30 L 9 13 L 44 15 L 53 19 L 68 8 L 64 -6 L 48 -8 L 39 -4 L 18 -15 L 24 -24 L 0 -21 L -26 -35 L -19 -22 L -64 -38 Z',
    dark,
    color,
    2,
  )
  draw(
    'M -52 -33 L -12 -16 L -18 -28 L 1 -18 L 17 -20 L 11 -14 L 38 -1 L 48 -5 L 62 -3 L 63 6 L 54 11 L 46 7 Q 14 8 -4 0 L -21 3 L -13 -6 Z',
    color,
  )
  draw('M -40 -18 L 0 -11 L 15 -14 L 3 -8 L 19 -3 L 0 0 L -9 -6 Z', dark)
  draw('M -11 -9 L 9 -5 L -1 -3 Z', ivory, gold, 2)
  draw('M 48 0 L 58 -1 L 54 4 Z', dark)
  draw(
    'M 1 4 L 41 11 L 39 15 L 18 12 L 25 19 L 3 12 L 15 26 L -13 14 L -23 21 L -20 10 L -40 7 L -17 4 L -27 -1 Z',
    color + 'cc',
  )
  draw('M 46 13 L 50 26 L 56 14 M 32 13 L 35 19 L 39 14 M 40 30 L 43 23 L 46 29', ivory)
  draw('M -27 45 L 2 18 L -8 34 L 8 26 L 30 36 L 46 32 L 33 39 L 12 33 L -8 48 L -3 37 Z', color)
  draw(
    'M 59 7 C 111 -11 104 -66 62 -56 S 2 -45 -19 -70 M 52 9 C 85 10 101 66 44 70 S -31 40 -83 83',
    '',
    gold,
    1.6,
  )
  draw('M 62 8 Q 83 21 112 8 M 61 2 Q 85 -11 92 -31 M -3 33 Q -31 74 -85 61', '', ivory, 1.2)
}

export function paint(ctx: Ctx, pack: Pack, a: Anchors, time: number, scale = 1, frames?: Frames) {
  const c = ctx
  c.save()
  c.lineCap = 'round'
  c.lineJoin = 'round'
  const at = (u: number) => position(a, pack.curve, u)
  for (const layer of pack.layers) {
    const frame = sample(layer, time)
    if (!frame) continue
    const { t, distance: d, opacity, angle } = frame,
      { color, shape } = layer
    const p = at(d),
      r = frame.size * scale
    c.save()
    c.globalAlpha = opacity
    if (shape === 'image' && frames) {
      const bitmap = frames.bitmaps[frameIndex(frames, time - layer.start)]
      const fit = (2 * r) / Math.max(bitmap.width, bitmap.height)
      c.translate(p.x, p.y)
      c.rotate(angle)
      c.drawImage(
        bitmap,
        (-bitmap.width * fit) / 2,
        (-bitmap.height * fit) / 2,
        bitmap.width * fit,
        bitmap.height * fit,
      )
    } else if (shape === 'ring') {
      c.strokeStyle = color
      c.lineWidth = 1.6
      c.beginPath()
      c.arc(p.x, p.y, r, 0, TAU)
      c.stroke()
      c.globalAlpha *= 0.25
      glow(c, p, r * 1.4, color)
    } else if (shape === 'sparks') {
      burst(c, p, r, color, t)
    } else if (shape === 'lightning') {
      const path = Array.from({ length: 60 }, (_, i) => {
        const q = at((d * i) / 59)
        q.y += i === 0 || i === 59 ? 0 : (rand(i + Math.floor(t * 22) * 60) - 0.5) * r
        return q
      })
      for (let j = 7; j < 54; j += 8) {
        const q = path[j],
          dir = j % 3 ? 1 : -1
        line(
          c,
          Array.from({ length: 10 }, (_, i) => ({
            x: q.x + (i + rand(i) * 3) * r * 0.23,
            y: q.y + dir * i * r * 0.24,
          })),
          1.3,
          color,
        )
      }
      for (const w of [22, 10, 5, 2])
        line(c, path, w * scale, w === 2 ? '#ffffff' : color + (w > 10 ? '22' : w > 5 ? '66' : 'ee'))
      glow(c, p, r * 1.6, color)
    } else if (shape === 'trail') {
      c.globalCompositeOperation = 'lighter'
      for (let i = 0; i < 32; i++) {
        const f = i / 31,
          q = at(d - Math.min(d, 0.63) * (1 - f))
        c.globalAlpha = opacity * (0.04 + f * 0.12)
        glow(c, q, r * (0.45 + f), color)
      }
      c.globalAlpha = opacity
      for (let i = 0; i < 24; i++) {
        const width = rand(i),
          phase = i * 12 + t * 8
        const pts = Array.from({ length: 75 }, (_, j) => {
          const f = j / 74,
            q = at(d - Math.min(d, 0.5 + width * 0.28) * (1 - f))
          const bias = r * (1 - f) * Math.sin(f * Math.PI) * Math.min(d * 4, 1)
          q.y += bias * (Math.cos(phase + f * 7) + Math.sin(f * 11 + phase) * 0.72)
          q.x += bias * Math.sin(phase - f * 5) * 0.28
          return q
        })
        line(
          c,
          pts,
          scale * (0.4 + width * 2),
          i % 7 === 0 ? '#ffe5a799' : color + (i % 3 ? '55' : '99'),
        )
      }
      for (let i = 0; i < 155; i++) {
        const u = (rand(i) + t * 0.7) % 1,
          q = at(Math.max(0, d - u * 0.7))
        q.y += (rand(i + 188) - 0.5) * r * 3.4 * Math.sqrt(u)
        q.x += (rand(i + 343) - 0.5) * r
        c.globalAlpha = opacity * (1 - u) * rand(i + 44)
        line(
          c,
          [q, { x: q.x + rand(i + 95) * 10 * scale, y: q.y + Math.cos(i) * 3 }],
          scale * (0.6 + rand(i) * 2.5),
          i % 3 ? color : '#ffe5a7',
        )
      }
    } else {
      c.translate(p.x, p.y)
      const before = at(d - 0.001),
        dir = Math.atan2(p.y - before.y, p.x - before.x)
      if (shape === 'dragon' || shape === 'comet') c.rotate(dir)
      if (shape === 'dragon' && Math.cos(dir) < 0) c.scale(1, -1)
      c.rotate(angle)
      c.scale(r / 100, r / 100)
      if (shape === 'dragon') dragon(c, color, t)
      if (shape === 'comet') {
        glow(c, { x: 0, y: 0 }, 120, color)
        for (let i = 0; i < 32; i++) {
          const a0 = (i * TAU) / 32 + t * 5
          line(
            c,
            [
              { x: 0, y: 0 },
              { x: Math.cos(a0) * 95, y: Math.sin(a0) * 63 },
            ],
            2,
            color,
          )
        }
        glow(c, { x: 0, y: 0 }, 57, '#fffada')
      }
      if (shape === 'sprite') {
        c.fillStyle = color
        c.fill(new Path2D(pack.assets[layer.asset!]))
      }
    }
    c.restore()
  }
  c.restore()
}
