// The window of the demo in a web page. The demo itself is Blood, compiled to WebAssembly: this file does for it what the
// system does for the app. It draws the lists of each picture on a canvas, measures letters and hands over events.
// The records are those of `ui_host_abi.h` in Blood. Nothing is stored and nothing is sent.

const FONT = 'system-ui, "Segoe UI", Roboto, "Noto Sans", sans-serif'
const MONO = 'ui-monospace, Menlo, Consolas, monospace'
const WEIGHTS = [400, 500, 600, 700, 400, 300, 400]
const KEYS = { Tab: 9, Enter: 13, Escape: 27, Backspace: 127, ArrowUp: 0xF700, ArrowDown: 0xF701, ArrowLeft: 0xF702, ArrowRight: 0xF703, Delete: 0xF728, Home: 0xF729, End: 0xF72B, PageUp: 0xF72C, PageDown: 0xF72D }
const ROLES = ['', 'grid', 'group', 'list', 'listitem', 'heading', '', 'button', 'textbox', 'switch', 'dialog', 'group', 'radio', 'img']
const TEXT = 6, FIELD = 8
const EV = { tick: 1, resize: 2, move: 3, down: 4, up: 5, scroll: 6, key: 7, blur: 12, focus: 13 }
const OVERLAY = 4, NONE = 0xffffffff
// A few systems have a letter without colour for an emoji. Where there is nothing but emoji, the coloured font goes first.
const EMOJI = '"Apple Color Emoji", "Segoe UI Emoji", "Noto Color Emoji", '
const PICTURE = /^[\p{Extended_Pictographic}\p{Emoji_Modifier}\p{Regional_Indicator}\u200d\ufe0f]+$/u
const utf8 = new TextEncoder()

const font = (size, weight, mono, text = '') => `${weight} ${size}px ${text > '\u2000' && PICTURE.test(text) ? EMOJI : ''}${mono ? MONO : FONT}`
const half = w => {
  const e = w >> 10 & 31, f = w & 1023, v = e ? (1024 + f) * 2 ** (e - 25) : f * 2 ** -24
  return e === 31 ? 0 : w & 0x8000 ? -v : v
}
const light = c => Math.round(255 * Math.min(1, c <= 0.0031308 ? 12.92 * Math.max(0, c) : 1.055 * c ** (1 / 2.4) - 0.055))

/** Fetches the program. Packed it is less than half as large, and not every server packs it on the way. */
export async function loadDemo(address) {
  const program = body => WebAssembly.compileStreaming(new Response(body, { headers: { 'content-type': 'application/wasm' } }))
  if (self.DecompressionStream) {
    // A server may unpack it on the way by itself. Then this fails, and the plain one is there.
    try {
      const packed = await fetch(`${address}.gz`)
      if (packed.ok) return await program(packed.body.pipeThrough(new DecompressionStream('gzip')))
    } catch {}
  }
  const plain = await fetch(address)
  if (!plain.ok) throw Error(`${address}: ${plain.status}`)
  return program(plain.body)
}

/** Starts the demo in `place`, an empty element with a size. `leave` is called when Escape has nothing more to close,
 *  `broke` when it stopped by itself. */
export async function openDemo(place, module, { calm = false, leave = () => {}, broke = () => {} } = {}) {
  const canvas = place.appendChild(document.createElement('canvas'))
  const field = place.appendChild(document.createElement('textarea'))
  const tree = place.appendChild(document.createElement('div'))
  const ctx = canvas.getContext('2d')
  place.tabIndex = 0
  canvas.style.cssText = 'position:absolute;inset:0;width:100%;height:100%;touch-action:none'
  // With a transform, what is in it is placed from its corner and not from that of the page.
  tree.style.cssText = 'position:absolute;inset:0;overflow:hidden;opacity:0;pointer-events:none;transform:translate(0)'
  // Only a keyboard: what is written is drawn by the demo. 16 px keep a phone from zooming in.
  field.style.cssText = 'position:absolute;border:0;padding:0;margin:0;opacity:0;resize:none;overflow:hidden;pointer-events:none;font-size:16px'
  field.setAttribute('autocapitalize', 'sentences')
  field.hidden = true

  // `place` and the page stay when the demo is closed, so what listens to them has to end.
  const off = new AbortController(), until = { signal: off.signal }
  let e, demo = 0n, size = [0, 0], scale = 1, drew = false, ended = false
  const events = [], images = new Map(), nodes = new Map(), widths = new Map(), colours = new Map(), metrics = new Map()
  // The names of the fields, and which one has the focus.
  const labels = new Map()
  let lastImage = 0, focused = 0n
  // Where the lines of the last picture stood. The same again after a turn of the wheel: nothing was left to scroll.
  let places = 0
  const mem = () => e.memory.buffer
  const read = (at, n) => new TextDecoder().decode(new Uint8Array(mem(), Number(at), Number(n)))
  const nowNs = () => BigInt(Math.round(performance.now() * 1e6))
  const send = (kind, mods = 0, a = 0, b = 0) => { events.push([kind, mods, Math.round(a), Math.round(b)]) }

  const width = (text, css) => {
    const key = css + text
    let w = widths.get(key)
    if (w === undefined) {
      if (widths.size > 20000) widths.clear()
      if (ctx.font !== css) ctx.font = css
      widths.set(key, w = ctx.measureText(text).width)
    }
    return w
  }
  /** As much of a line as fits, like the app cuts it. */
  const cut = (text, css, room) => {
    if (width(text, css) <= room + 0.5) return text
    const letters = [...text]
    let low = 0, high = letters.length
    while (low < high) { const at = low + high + 1 >> 1; if (width(letters.slice(0, at).join('') + '…', css) <= room) low = at; else high = at - 1 }
    return letters.slice(0, low).join('').trimEnd() + '…'
  }
  /** Each paragraph broken at its spaces, and inside a word only when it is longer than a line. */
  const lines = (text, css, room) => text.split(/\r?\n/).flatMap(part => {
    const out = []
    let line = ''
    for (const word of part.split(/(?<= )/)) {
      if (line && width((line + word).trimEnd(), css) > room) { out.push(line); line = '' }
      line += word
      while (width(line.trimEnd(), css) > room && [...line].length > 1) {
        const letters = [...line]
        let n = letters.length - 1
        while (n > 1 && width(letters.slice(0, n).join(''), css) > room) n--
        out.push(letters.slice(0, n).join('')); line = letters.slice(n).join('')
      }
    }
    return [...out, line]
  })
  const heights = css => {
    let m = metrics.get(css)
    if (!m) {
      ctx.font = css
      const t = ctx.measureText('H')
      metrics.set(css, m = [t.fontBoundingBoxAscent, t.fontBoundingBoxDescent, 0, t.actualBoundingBoxAscent])
    }
    return m
  }

  // ---- drawing ----
  const colour = (v, at) => {
    const key = v.getUint32(at, true) * 2 ** 21 + (v.getUint32(at + 4, true) >>> 0) % 2 ** 21 + '/' + v.getUint16(at + 6, true)
    let c = colours.get(key)
    if (!c) {
      const a = half(v.getUint16(at + 6, true)), part = k => a > 0 ? light(half(v.getUint16(at + k, true)) / a) : 0
      if (colours.size > 5000) colours.clear()
      colours.set(key, c = `rgba(${part(0)},${part(2)},${part(4)},${Math.min(1, Math.max(0, a))})`)
    }
    return c
  }

  function paint(v, lists, text) {
    const { quads, tris, icons, runs, strokes, pictures, clips } = lists
    const f = at => v.getFloat32(at, true), u = at => v.getUint32(at, true), h = at => half(v.getUint16(at, true))
    const order = []
    const add = (list, kind, step, flags) => {
      for (let i = 0; i < list.n; i++) {
        const at = list.at + i * step, [over, band] = flags(at)
        order.push([(over ? 4096 : 0) + band * 8 + kind, kind, at])
      }
    }
    const usual = word => at => { const x = u(at + word); return [x & OVERLAY, x >> 8 & 255] }
    add(quads, 0, 80, usual(36))
    add(tris, 1, 64, usual(52))
    add(pictures, 2, 64, usual(60))
    add(strokes, 3, 64, usual(56))
    add(icons, 4, 48, at => [v.getUint8(at + 42) & 128, v.getUint8(at + 43) & 0xf0 | v.getUint8(at + 42) >> 2 & 15])
    add(runs, 5, 64, at => { const a = v.getUint8(at + 43); return [a & 128, (a & 72) === 72 ? u(at + 20) & 255 : 0] })
    order.sort((a, b) => a[0] - b[0])

    ctx.setTransform(scale, 0, 0, scale, 0, 0)
    ctx.clearRect(0, 0, size[0], size[1])
    ctx.textBaseline = 'alphabetic'
    let held = ''
    ctx.save()
    const clip = (x, y, w, h, radii) => {
      const none = !x && !y && !w && !h, key = none ? '' : `${x},${y},${w},${h},${radii || ''}`
      if (key === held) return
      ctx.restore(); ctx.save(); held = key
      if (none) return
      ctx.beginPath()
      if (radii?.some(r => r > 0.01)) ctx.roundRect(x, y, Math.max(0, w), Math.max(0, h), radii)
      else ctx.rect(x, y, Math.max(0, w), Math.max(0, h))
      ctx.clip()
    }
    // A record names a slot of the table or has the rectangle itself. What names a missing slot is not drawn.
    const slot = i => {
      if (i === NONE) { clip(0, 0, 0, 0); return true }
      if (i >= clips.n) return false
      const at = clips.at + i * 32
      clip(f(at), f(at + 4), f(at + 8), f(at + 12), [f(at + 16), f(at + 20), f(at + 24), f(at + 28)])
      return true
    }
    const box = at => { clip(f(at), f(at + 4), f(at + 8), f(at + 12)); return true }
    const flagged = (at, flags) => flags & 32 ? slot(flags >>> 16) : box(at + 16)

    const draw = [
      at => {
        const x = f(at), y = f(at + 4), w = f(at + 8), t = f(at + 12), kind = u(at + 32)
        if (!(w > 0 && t > 0) || !flagged(at, u(at + 36))) return
        const border = h(at + 48)
        ctx.beginPath()
        ctx.roundRect(x, y, w, t, [h(at + 40), h(at + 42), h(at + 44), h(at + 46)].map(r => Math.max(0, r)))
        if (kind === 5) {
          const g = h(at + 72) > 0.5 ? ctx.createLinearGradient(x, y, x, y + t) : ctx.createLinearGradient(x, y, x + w, y)
          g.addColorStop(0, colour(v, at + 56)); g.addColorStop(1, colour(v, at + 64))
          ctx.fillStyle = g; ctx.fill()
          return
        }
        ctx.fillStyle = colour(v, at + 56)
        const blur = h(at + 72), dark = h(at + 78)
        if (kind === 0 && blur > 0.01 && dark > 0.001) {
          ctx.shadowColor = `rgba(0,0,0,${Math.min(1, dark)})`; ctx.shadowBlur = blur * scale; ctx.shadowOffsetY = h(at + 74) * scale
          ctx.fill()
          ctx.shadowColor = 'transparent'
        } else ctx.fill()
        if (border > 0 && kind < 4 && kind !== 1) {
          ctx.save(); ctx.clip()
          ctx.lineWidth = 2 * border; ctx.strokeStyle = colour(v, at + 64); ctx.stroke()
          ctx.restore()
        }
      },
      at => {
        if (!slot(u(at + 48))) return
        ctx.beginPath(); ctx.moveTo(f(at), f(at + 4)); ctx.lineTo(f(at + 8), f(at + 12)); ctx.lineTo(f(at + 16), f(at + 20)); ctx.closePath()
        ctx.fillStyle = colour(v, at + 24); ctx.fill()
      },
      at => {
        const p = images.get(u(at + 56))
        if (!p || !flagged(at, u(at + 60))) return
        const [u0, v0, u1, v1] = [f(at + 32), f(at + 36), f(at + 40), f(at + 44)]
        ctx.globalAlpha = Math.min(1, Math.max(0, h(at + 54))); ctx.imageSmoothingQuality = 'high'
        ctx.drawImage(p, u0 * p.width, v0 * p.height, (u1 - u0) * p.width, (v1 - v0) * p.height, f(at), f(at + 4), f(at + 8), f(at + 12))
        ctx.globalAlpha = 1
      },
      at => {
        const from = Math.max(0, h(at + 32)), to = Math.min(1, h(at + 34)), wide = f(at + 24), long = f(at + 28)
        if (!(to > from && wide > 0) || !slot(u(at + 48))) return
        const [x, y, cx, cy, x2, y2] = [f(at), f(at + 4), f(at + 8), f(at + 12), f(at + 16), f(at + 20)]
        const caps = u(at + 56), kind = u(at + 60), period = h(at + 38), duty = Math.min(1, u(at + 52) / 255)
        ctx.strokeStyle = ctx.fillStyle = colour(v, at + 40)
        ctx.beginPath()
        if (kind !== 2 && x === x2 && y === y2 && cx === x && cy === y) { ctx.arc(x, y, wide, 0, 7); ctx.fill(); return }
        if (kind === 2) ctx.arc(x, y, x2, cx + (cy - cx) * from, cx + (cy - cx) * to, cy < cx)
        else { ctx.moveTo(x, y); if (kind === 1) ctx.quadraticCurveTo(cx, cy, x2, y2); else ctx.lineTo(x2, y2) }
        const dashed = caps & 16 && period > 0.01
        ctx.lineWidth = 2 * wide; ctx.lineCap = caps & 1 ? 'round' : 'butt'; ctx.lineJoin = 'round'
        if (dashed) ctx.setLineDash([period * duty, period * (1 - duty)])
        else if (kind !== 2 && (from > 0 || to < 1)) { ctx.setLineDash([long * (to - from), long * 2]); ctx.lineDashOffset = -long * from }
        ctx.stroke()
        ctx.setLineDash([]); ctx.lineDashOffset = 0
      },
      at => {
        const kind = v.getUint8(at + 42), w = f(at + 8), t = f(at + 12)
        if ((kind & 3) !== 2 || !(kind & 64 ? slot(u(at + 16)) : box(at + 16))) return
        const sign = text(u(at + 32), u(at + 36))
        ctx.font = font(v.getUint16(at + 40, true) / 64 || t * 0.8, 400, false, sign); ctx.textAlign = 'center'; ctx.textBaseline = 'middle'; ctx.fillStyle = '#fff'
        ctx.fillText(sign, f(at) + w / 2, f(at + 4) + t / 2)
        ctx.textBaseline = 'alphabetic'
      },
      at => {
        const flags = v.getUint8(at + 43), banded = (flags & 72) === 72, face = v.getUint8(at + 42)
        const grow = banded && f(at + 24) > 0 ? f(at + 24) : 1, px = v.getUint16(at + 40, true) / 64 * grow
        if (!px || !(flags & 64 ? slot(u(at + 16)) : box(at + 16))) return
        const words = text(u(at + 32), u(at + 36)), css = font(px, WEIGHTS[face] ?? 400, face === 4, words), [up, down] = heights(css), align = flags & 3
        const x = f(at) + f(at + 48), y = f(at + 4) + f(at + 52), w = f(at + 8), t = f(at + 12)
        ctx.fillStyle = `rgba(${v.getUint8(at + 44)},${v.getUint8(at + 45)},${v.getUint8(at + 46)},${v.getUint8(at + 47) / 255})`
        ctx.textAlign = align === 1 ? 'center' : align === 2 ? 'right' : 'left'
        // What is taller than two lines is a text of several. The demo has counted them in the same way.
        if (!(flags & 4) && t > px * 2.2) {
          const given = banded ? (u(at + 20) >>> 19 & 0xfff) / 16 : 0, pitch = given || up + down, top = y + (pitch - up - down) / 2 + up
          lines(words, css, w).forEach((line, i) => {
            if (i * pitch + up + down > t + 1) return
            if (ctx.font !== css) ctx.font = css
            ctx.fillText(line, x + align * w / 2, Math.round((top + i * pitch) * scale) / scale)
          })
          return
        }
        const line = cut(words, css, w)
        if (ctx.font !== css) ctx.font = css
        ctx.fillText(line, x + align * w / 2, Math.round((y + (t - up - down) / 2 + up) * scale) / scale)
      },
    ]
    let sum = 0
    for (const [, kind, at] of order) {
      draw[kind](at)
      if (kind === 5) sum = (sum * 31 + f(at) * 8 + f(at + 4) * 64 + u(at + 32)) % 4294967291
    }
    places = sum
    ctx.restore()
  }

  // ---- for screen readers ----
  function describe(at, n, gone, goneN, names) {
    const v = new DataView(mem())
    for (let i = 0; i < goneN; i++) {
      const id = v.getBigUint64(gone + i * 8, true)
      nodes.get(id)?.remove(); nodes.delete(id)
    }
    const moved = new Set()
    for (let i = 0; i < n; i++) {
      const p = at + i * 64, id = v.getBigUint64(p, true), role = v.getUint8(p + 56), flags = v.getUint8(p + 57)
      let el = nodes.get(id)
      if (!el) {
        el = document.createElement('div')
        el.id = `${place.id || 'demo'}-${id}`
        el.onclick = ev => {
          // From a screen reader.
          ev.stopPropagation()
          const a = el.getBoundingClientRect(), b = place.getBoundingClientRect()
          press([a.x - b.x + a.width / 2, a.y - b.y + a.height / 2])
        }
        nodes.set(id, el)
      }
      const [x, y, w, t] = [16, 20, 24, 28].map(k => v.getFloat32(p + k, true))
      const label = read(names + v.getUint32(p + 32, true), v.getUint32(p + 36, true))
      const value = read(names + v.getUint32(p + 40, true), v.getUint32(p + 44, true))
      el.where = [x + w / 2, y + t / 2]
      el.style.cssText = `position:fixed;transform:translate(${x}px,${y}px);width:${w}px;height:${t}px`
      // Words are words. What has neither a role nor a name only holds others.
      const name = value && role !== FIELD ? `${label} ${value}` : label
      if (role === FIELD) labels.set(id, label)
      if (role === TEXT && !el.firstElementChild) { if (el.textContent !== name) el.textContent = name }
      else {
        const says = name && !ROLES[role] ? 'group' : ROLES[role]
        if (says) el.setAttribute('role', says); else el.removeAttribute('role')
        if (name) el.setAttribute('aria-label', name); else el.removeAttribute('aria-label')
      }
      for (const [name, on, bit] of [['aria-checked', role === 9 || role === 12, 1], ['aria-expanded', flags & 2, 2], ['aria-disabled', flags & 8, 8]]) {
        if (on) el.setAttribute(name, String(!!(flags & bit))); else el.removeAttribute(name)
      }
      if (flags & 4) el.setAttribute('aria-current', 'true'); else el.removeAttribute('aria-current')
      const parent = nodes.get(v.getBigUint64(p + 8, true)) ?? tree
      if (el.parentNode !== parent && !el.contains(parent)) parent.append(el)
      moved.add(el.parentNode)
    }
    for (const parent of moved) {
      const row = [...parent?.children ?? []], sorted = row.slice().sort((a, b) => a.where[1] - b.where[1] || a.where[0] - b.where[0])
      if (row.some((x, i) => x !== sorted[i])) parent.append(...sorted)
    }
  }

  // ---- what the library asks its window for ----
  const list = (at, n) => ({ at: Number(at), n: Number(n) })
  const asked = {
    blood_ui_open: () => 1n,
    // Triangles, icons, and a tree for screen readers.
    blood_ui_capabilities: () => 1n | 2n | 8192n,
    blood_ui_now_ns: nowNs,
    blood_ui_poll(_host, _wait, out, room) {
      const v = new DataView(mem()), n = Math.min(Number(room), events.length)
      events.splice(0, n).forEach(([kind, mods, a, b], i) => {
        const at = Number(out) + i * 24
        v.setUint32(at, kind, true); v.setUint32(at + 4, mods, true); v.setInt32(at + 8, a, true); v.setInt32(at + 12, b, true)
        v.setBigUint64(at + 16, nowNs(), true)
      })
      return BigInt(n)
    },
    blood_ui_measure_text: (_host, at, n, px, face) => { const words = read(at, n); return width(words, font(px, WEIGHTS[Number(face)] ?? 400, Number(face) === 4, words)) },
    blood_ui_font_metrics(_host, px, face, out, room) {
      if (room < 4) return 0n
      new Float32Array(mem(), Number(out), 4).set(heights(font(px, WEIGHTS[Number(face)] ?? 400, Number(face) === 4)))
      return 4n
    },
    blood_ui_image(_host, id, at, _n, w, h) {
      const p = document.createElement('canvas'), key = Number(id) || ++lastImage
      p.width = Number(w); p.height = Number(h)
      p.getContext('2d').putImageData(new ImageData(new Uint8ClampedArray(mem(), Number(at), p.width * p.height * 4).slice(), p.width), 0, 0)
      images.set(key, p)
      return BigInt(key)
    },
    blood_ui_image_release: (_host, id) => images.delete(Number(id)) ? 1n : 0n,
    blood_ui_read_pixels: () => BigInt(canvas.width) << 32n | BigInt(canvas.height),
    blood_ui_clipboard_write(_host, at, n) { navigator.clipboard?.writeText(read(at, n)).catch(() => {}); return 1n },
    blood_ui_a11y_update(_host, at, n, gone, goneN, names, _n, focus, changed) {
      describe(Number(at), Number(n), Number(gone), Number(goneN), Number(names))
      if (changed) {
        // The field with the focus is the real one, so its place in the tree is empty so long.
        if (nodes.get(focused)) nodes.get(focused).hidden = false
        focused = focus
        const el = nodes.get(focused), field = el?.getAttribute('role') === 'textbox'
        if (el) el.hidden = field
        if (el && !field) place.setAttribute('aria-activedescendant', el.id); else place.removeAttribute('aria-activedescendant')
      }
      return 1n
    },
    blood_ui_present_frame(_host, q, qn, t, tn, i, iN, r, rn, words, wn, s, sn, p, pn, c, cn) {
      const from = Number(words), end = Number(wn)
      paint(new DataView(mem()), { quads: list(q, qn), tris: list(t, tn), icons: list(i, iN), runs: list(r, rn), strokes: list(s, sn), pictures: list(p, pn), clips: list(c, cn) },
        (at, n) => at + n <= end ? read(from + at, n) : '')
      drew = true
      return 1n
    },
  }
  const host = {}
  // What only a window of the system has. Anything else that is asked for is a mistake, and is said at once.
  for (const name of ['clipboard_read', 'ime_commit', 'ime_preedit', 'gpu_fence', 'set_overlay_hits', 'toggle_fullscreen', 'poll_live', 'field_offsets', 'set_ime_cursor']) host[`blood_ui_${name}`] = () => 0n
  Object.assign(host, asked)
  e = (await WebAssembly.instantiate(module, { env: host })).exports

  // ---- the clock ----
  let timer = 0, frame = 0, seen = true
  const rest = () => { clearTimeout(timer); cancelAnimationFrame(frame); timer = frame = 0 }
  /** Takes in the events and draws. True when the picture changed. */
  function turn() {
    if (ended) return false
    rest(); drew = false
    let wait = 0
    try {
      do { events.unshift([EV.tick, 0, 0, 0]); wait = e.turn_demo(demo, Date.now()) } while (events.length)
      follow()
    } catch (x) { close(); broke(); throw x }
    if (seen && !document.hidden) {
      if (wait <= 16) frame = requestAnimationFrame(turn); else timer = setTimeout(turn, wait)
    }
    return drew
  }

  // ---- writing ----
  const room = (n, use) => {
    const at = e.blood_alloc(Math.max(8, n), 8)
    try { return use(at) } finally { e.blood_free(at, Math.max(8, n)) }
  }
  let bound = null, writing = false, byTouch = false, wants = false
  const bytesTo = (text, i) => utf8.encode(text.slice(0, i)).length
  const lettersTo = (bytes, n) => new TextDecoder().decode(bytes.subarray(0, n)).length

  /** Brings the field of the page to where the demo has its own, with the same words in it. */
  /** The text in the field, as the demo has it. */
  const held = n => room(n, at => e.text_of_demo(demo, at, n) ? new Uint8Array(mem(), at, n).slice() : new Uint8Array())
  function follow() {
    bound = room(32, at => e.field_of_demo(demo, at, 8) ? [...new Float32Array(mem(), at, 8)] : null)
    const here = place.contains(document.activeElement)
    if (!bound) {
      if (document.activeElement === field) place.focus({ preventScroll: true })
      field.hidden = true
      return
    }
    const [, anchor, caret, n, x, y, w, t] = bound
    const bytes = held(n)
    const text = new TextDecoder().decode(bytes)
    field.hidden = false
    Object.assign(field.style, { left: x + 'px', top: y + 'px', width: w + 'px', height: t + 'px' })
    field.setAttribute('aria-label', labels.get(focused) || (bound[0] === 2 ? 'Message' : 'Search'))
    // In the middle of a word of an input method the field belongs to the keyboard.
    if (!writing) {
      if (field.value !== text) field.value = text
      const a = lettersTo(bytes, anchor), c = lettersTo(bytes, caret), [from, to] = a < c ? [a, c] : [c, a]
      if (field.selectionStart !== from || field.selectionEnd !== to) field.setSelectionRange(from, to, c < a ? 'backward' : 'forward')
    }
    // A phone shows its keyboard for a field, so there it takes a tap on it.
    if (here && document.activeElement !== field && (!byTouch || wants)) field.focus({ preventScroll: true })
    wants = false
  }

  const write = (from, to, text, keep) => {
    const b = utf8.encode(text)
    room(b.length, at => { new Uint8Array(mem(), at, b.length).set(b); e.write_demo(demo, from, to, at, b.length, keep, nowNs()) })
  }
  field.addEventListener('compositionstart', () => { writing = true })
  field.addEventListener('compositionend', () => { writing = false; take() })
  field.addEventListener('input', () => take())
  /** Whatever way the text changed, the demo gets the part that is different. */
  function take() {
    if (!bound) return
    const bytes = held(bound[3]), was = new TextDecoder().decode(bytes)
    if (bytes.length !== bound[3]) return
    const is = field.value
    let a = 0, z = 0
    while (a < was.length && a < is.length && was[a] === is[a]) a++
    while (z < was.length - a && z < is.length - a && was.at(-1 - z) === is.at(-1 - z)) z++
    // Never between the two halves of one letter.
    if (a && /[\ud800-\udbff]/.test(is[a - 1] ?? '')) a--
    if (z && /[\udc00-\udfff]/.test(is.at(-z))) z--
    if (was !== is) write(bytesTo(was, a), bytesTo(was, was.length - z), is.slice(a, is.length - z), false)
    turn()
  }
  document.addEventListener('selectionchange', chosen, until)
  function chosen() {
    if (ended || !bound || writing || document.activeElement !== field) return
    const back = field.selectionDirection === 'backward', from = bytesTo(field.value, field.selectionStart), to = bytesTo(field.value, field.selectionEnd)
    const [anchor, caret] = back ? [to, from] : [from, to]
    if (anchor === bound[1] && caret === bound[2] || bytesTo(field.value) !== bound[3]) return
    write(anchor, caret, '', true)
    turn()
  }

  place.addEventListener('keydown', ev => {
    if (ev.isComposing || ev.keyCode === 229 || ev.altKey && !ev.ctrlKey) return
    const cmd = ev.ctrlKey || ev.metaKey, mods = (cmd ? 1 : 0) | (ev.shiftKey ? 2 : 0) | (ev.altKey ? 4 : 0) | (ev.repeat ? 16 : 0)
    const letter = ev.key.length === 1
    // Writing, and what belongs to the browser.
    if (letter && !cmd && bound && document.activeElement === field) return
    if (letter && cmd && !'kfeiKFEI,123'.includes(ev.key) && !(ev.key.toLowerCase() === 'c' && field.selectionStart === field.selectionEnd)) return
    const code = KEYS[ev.key] ?? (letter ? ev.key.toLowerCase().codePointAt(0) : 0)
    if (!code) return
    ev.preventDefault()
    const over = ev.key === 'Escape' && e.rests_demo(demo)
    send(EV.key, mods, code); turn()
    if (over) leave()
  }, until)
  // The keyboard of a phone does not always say which key it was.
  field.addEventListener('beforeinput', ev => {
    if (writing || !['insertLineBreak', 'insertParagraph'].includes(ev.inputType)) return
    ev.preventDefault(); send(EV.key, 0, 13); turn()
  })
  place.addEventListener('focusin', () => { send(EV.focus); turn() }, until)
  place.addEventListener('focusout', ev => { if (!place.contains(ev.relatedTarget)) { send(EV.blur); turn() } }, until)

  // ---- mouse and finger ----
  const spot = ev => { const r = canvas.getBoundingClientRect(); return [(ev.clientX - r.left) * 16, (ev.clientY - r.top) * 16] }
  const press = ([x, y], button = 0) => {
    send(EV.move, 0, x * 16, y * 16); send(EV.down, button << 16, x * 16, y * 16); send(EV.up, button << 16, x * 16, y * 16); turn()
  }
  const scroll = (p, dx, dy) => {
    send(EV.move, 0, ...p); turn()
    const before = places
    send(EV.scroll, 0, dx * 16, dy * 16); turn()
    return places !== before
  }
  let finger = null, slide = 0
  canvas.addEventListener('pointerdown', ev => {
    // Otherwise a click made up by the browser follows a tap and takes the focus from the field.
    ev.preventDefault()
    cancelAnimationFrame(slide)
    byTouch = ev.pointerType === 'touch'
    canvas.setPointerCapture(ev.pointerId)
    const p = spot(ev)
    if (byTouch) {
      finger = { p, x: ev.clientX, y: ev.clientY, at: ev.timeStamp, speed: 0, moved: false, long: setTimeout(() => { finger.moved = true; press([p[0] / 16, p[1] / 16], 1) }, 500) }
      return
    }
    place.focus({ preventScroll: true })
    const button = ev.button === 2 ? 1 : ev.button === 1 ? 2 : 0
    send(EV.move, 0, ...p); send(EV.down, button << 16 | (ev.shiftKey ? 2 : 0), ...p); turn()
  })
  canvas.addEventListener('pointermove', ev => {
    if (!finger) { if (ev.pointerType !== 'touch') { send(EV.move, 0, ...spot(ev)); turn() } return }
    const dx = ev.clientX - finger.x, dy = ev.clientY - finger.y
    if (!finger.moved && Math.hypot(dx, dy) < 8) return
    clearTimeout(finger.long); finger.moved = true
    finger.speed = dy / Math.max(1, ev.timeStamp - finger.at)
    Object.assign(finger, { x: ev.clientX, y: ev.clientY, at: ev.timeStamp })
    // Where the demo has nothing more to scroll, the page goes on.
    if (!scroll(finger.p, dx, dy)) scrollBy(0, -dy)
  })
  const lift = ev => {
    if (!finger) {
      if (ev.type === 'pointerup') { send(EV.up, (ev.button === 2 ? 1 : ev.button === 1 ? 2 : 0) << 16, ...spot(ev)); turn() }
      return
    }
    const { moved, p, long } = finger
    let { speed, at } = finger
    clearTimeout(long); finger = null
    if (ev.type === 'pointercancel') return
    if (!moved) {
      place.focus({ preventScroll: true })
      const [x, y] = [p[0] / 16, p[1] / 16]
      wants = !!bound && x >= bound[4] && y >= bound[5] - 10 && x <= bound[4] + bound[6] && y <= bound[5] + bound[7] + 10
      press([x, y])
      return
    }
    if (calm || ev.timeStamp - at > 60) return
    const on = t => { const gone = Math.min(40, t - at); at = t; speed *= 0.998 ** gone; if (Math.abs(speed) > 0.03 && scroll(p, 0, speed * gone)) slide = requestAnimationFrame(on) }
    at = performance.now(); slide = requestAnimationFrame(on)
  }
  canvas.addEventListener('pointerup', lift)
  canvas.addEventListener('pointercancel', lift)
  canvas.addEventListener('pointerleave', () => { if (!finger) { send(EV.move, 0, -16, -16); turn() } })
  canvas.addEventListener('contextmenu', ev => ev.preventDefault())
  canvas.addEventListener('wheel', ev => {
    if (ev.ctrlKey) return
    const by = ev.deltaMode === 1 ? 24 : ev.deltaMode === 2 ? size[1] : 1
    if (scroll(spot(ev), -ev.deltaX * by, -ev.deltaY * by)) ev.preventDefault()
  }, { passive: false })

  // ---- size, and when nobody looks ----
  function fit() {
    size = [place.clientWidth, place.clientHeight]; scale = Math.min(3, devicePixelRatio || 1)
    canvas.width = Math.round(size[0] * scale); canvas.height = Math.round(size[1] * scale)
    send(EV.resize, 0, size[0] * 16, size[1] * 16)
  }
  const sizes = new ResizeObserver(() => { if (place.clientWidth && demo) { fit(); e && turn() } })
  const watch = new IntersectionObserver(([x]) => { seen = x.isIntersecting; if (seen) turn(); else rest() })
  const wake = () => { if (document.hidden) rest(); else turn() }
  function close() {
    if (ended) return
    ended = true; rest(); cancelAnimationFrame(slide); sizes.disconnect(); watch.disconnect()
    off.abort()
    // Only what is its own: another demo may stand here already.
    for (const part of [canvas, field, tree]) part.remove()
    if (!place.firstChild) { place.removeAttribute('tabindex'); place.removeAttribute('aria-activedescendant') }
  }

  try {
    e.__wasm_call_ctors?.()
    size = [place.clientWidth, place.clientHeight]
    demo = e.open_demo(size[0], size[1], Date.now(), calm)
    if (!demo) throw Error('The demo does not open')
    fit(); turn()
  } catch (x) { close(); throw x }
  sizes.observe(place); watch.observe(place); document.addEventListener('visibilitychange', wake, until)
  return { close, turn, events: () => events.length }
}
