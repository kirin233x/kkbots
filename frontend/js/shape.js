// bot 的样子：一个平涂的形状加一双眼睛。动作就是状态，不另外放状态灯。
import { html, useLayoutEffect, useRef } from '../vendor/preact-htm.js'
import { store, bot } from './store.js'
import { calm } from './motion.js'

// 平涂的一组颜色，深浅模式下都清楚。最后一个是墨色，跟着深浅反转。
export const palette = ['#5b7bf0', '#2f9e80', '#ee8650', '#d9a032', '#3a9fcd', '#9277e0', '#e06d95', 'ink']
export const tint = c => c === 'ink' ? 'var(--text)' : legacy[c] ? legacy[c][0] : palette.includes(c) ? c : palette[0]
const eyes = c => c === 'ink' ? 'var(--eye)' : '#fff'
// 早先版本存下的颜色，换成新的颜色和形状，每次都一样。
const legacy = {
  '#8b7cf6': ['#5b7bf0', 'clover'], '#3fb68b': ['#2f9e80', 'square'], '#f0a04b': ['#ee8650', 'round'], '#4c9bf5': ['#3a9fcd', 'cookie'],
  '#e5677a': ['#e06d95', 'drop'], '#d96cc7': ['#9277e0', 'bloom'], '#35b8c4': ['#3a9fcd', 'bean'], '#9aa35a': ['#d9a032', 'gem'],
  '#d9734e': ['#ee8650', 'round'], '#cf9d3c': ['#d9a032', 'round'], '#7f9a4e': ['#2f9e80', 'round'], '#4f9479': ['#2f9e80', 'round'], '#5b87c7': ['#5b7bf0', 'round'], '#8f7cc4': ['#9277e0', 'round'], '#d07a94': ['#e06d95', 'round'],
}

const N = 64
const TAU = Math.PI * 2
const wave = (k, a, p = 0) => t => 1 + a * Math.cos(k * t + p)
const forms = {
  round: () => 1,
  square: t => (Math.abs(Math.cos(t)) ** 4.2 + Math.abs(Math.sin(t)) ** 4.2) ** (-1 / 4.2),
  clover: wave(4, 0.17, Math.PI),
  cookie: wave(8, 0.055),
  drop: t => 1 + 0.12 * Math.cos(3 * t + Math.PI / 2),
  bloom: wave(5, 0.1, Math.PI / 2),
  bean: t => 1 / Math.sqrt((Math.cos(t - 0.6) / 1.17) ** 2 + (Math.sin(t - 0.6) / 0.86) ** 2),
  gem: t => (Math.abs(Math.cos(t)) ** 1.5 + Math.abs(Math.sin(t)) ** 1.5) ** (-1 / 1.5),
}
export const shapes = Object.keys(forms)

// 半径表，面积统一，大小看起来一样。
const radii = Object.fromEntries(shapes.map(k => {
  const r = Array.from({ length: N }, (_, i) => forms[k](i / N * TAU))
  const s = 43 / Math.sqrt(r.reduce((a, x) => a + x * x, 0) / N)
  return [k, r.map(x => x * s)]
}))

function outline(r, rot = 0, scale = 1, cx = 0, cy = 0) {
  const p = []
  for (let i = 0; i < N; i++) {
    const t = i / N * TAU + rot
    p.push([cx + Math.cos(t) * r[i] * scale, cy + Math.sin(t) * r[i] * scale])
  }
  let d = ''
  for (let i = 0; i < N; i++) {
    const a = p[i], b = p[(i + 1) % N]
    const mx = ((a[0] + b[0]) / 2).toFixed(1), my = ((a[1] + b[1]) / 2).toFixed(1)
    d += i ? `Q${a[0].toFixed(1)} ${a[1].toFixed(1)} ${mx} ${my}` : `M${mx} ${my}`
  }
  const b = p[0]
  const e = p[1]
  return d + `Q${b[0].toFixed(1)} ${b[1].toFixed(1)} ${((b[0] + e[0]) / 2).toFixed(1)} ${((b[1] + e[1]) / 2).toFixed(1)}Z`
}

// 眼睛是一小段粗线：平时是竖的，高兴时弯成拱，困了压平。
function eye(x, y, open, smile, side) {
  const h = 5.2 * open * (1 - smile)
  const a = side * (5.5 * smile + 4 * (1 - open) * (1 - smile))
  return `M${(x - a).toFixed(1)} ${(y - h + 3 * smile).toFixed(1)}Q${x.toFixed(1)} ${(y - 7 * smile).toFixed(1)} ${(x + a).toFixed(1)} ${(y + h + 3 * smile).toFixed(1)}`
}

const active = new Set()
let last = 0
function frame(now) {
  const dt = Math.min((now - last) / 1000, 0.05)
  last = now
  for (const b of active) if (!b.step(dt, now)) active.delete(b)
  if (active.size) requestAnimationFrame(frame)
}
function wake(b) {
  if (!active.size) { last = performance.now(); requestAnimationFrame(frame) }
  active.add(b)
}

// 指针位置和正在打字，只影响大头像看向哪里。
const look = { x: 0, y: 0, typing: -Infinity }
const watchers = new Set()
window.addEventListener('pointermove', e => { look.x = e.clientX; look.y = e.clientY; look.moved = true; watchers.forEach(b => wake(b)) }, { passive: true })
export function noticeTyping(el) {
  look.typing = performance.now()
  const r = el.getBoundingClientRect()
  look.tx = r.left + r.width / 2
  look.ty = r.top + r.height / 2
  watchers.forEach(b => wake(b))
}

const cycle = ['cookie', 'clover', 'square', 'bloom', 'round', 'gem']

class Spring {
  constructor(v, k = 170, c = 17) { this.x = this.to = v; this.v = 0; this.k = k; this.c = c }
  step(dt) {
    this.v += ((this.to - this.x) * this.k - this.v * this.c) * dt
    this.x += this.v * dt
    return Math.abs(this.to - this.x) > 0.002 * (1 + Math.abs(this.to)) || Math.abs(this.v) > 0.01
  }
}

class Body {
  constructor(svg, form) {
    this.svg = svg
    this.path = svg.children[0]
    this.eyes = svg.children[1]
    this.form = form
    this.r = radii[form].slice()
    this.v = new Array(N).fill(0)
    this.to = radii[form]
    this.rot = new Spring(0, 90, 15)
    this.size = new Spring(1, 210, 14)
    this.y = new Spring(0, 210, 14)
    this.ex = new Spring(0, 130, 19)
    this.ey = new Spring(0, 130, 19)
    this.smile = new Spring(0, 170, 24)
    this.open = new Spring(1, 520, 42)
    this.mood = 'idle'
    this.beat = 0
    this.until = 0
    this.draw()
  }
  setForm(form) {
    if (form === this.form) return
    this.form = form
    if (this.mood !== 'work') this.to = radii[form]
    this.hop(0.5)
  }
  setMood(mood, now = performance.now()) {
    if (mood === this.mood) return
    const was = this.mood
    this.mood = mood
    this.beat = 0
    this.next = now
    this.open.to = mood === 'sleep' ? 0 : 1
    if (mood !== 'work') {
      this.to = radii[this.form]
      this.rot.to = Math.round(this.rot.x / TAU) * TAU
    }
    if (mood === 'idle') {
      this.ex.to = this.ey.to = 0
      if (was === 'work' || was === 'think') this.cheer()
    }
    if (mood === 'wait' || mood === 'think' && was === 'idle') this.hop(0.6)
    wake(this)
  }
  // pose 在减弱动态效果时直接摆出这个状态的样子，不动。
  pose(mood) {
    const at = { think: [7, -8, 1], work: [0, 6, 1], wait: [0, 0, 1], sleep: [0, 0, 0] }[mood] || [0, 0, 1]
    this.ex.x = this.ex.to = at[0]
    this.ey.x = this.ey.to = at[1]
    this.open.x = this.open.to = at[2]
    this.draw()
  }
  hop(power = 1) { this.size.v -= 2.4 * power; this.y.v -= 170 * power; wake(this) }
  cheer() {
    this.hop(1)
    this.smile.to = 1
    this.until = performance.now() + 1100
    wake(this)
  }
  blink() {
    if (this.mood === 'sleep') return
    this.open.to = 0
    this.reopen = performance.now() + 95
    wake(this)
  }
  gaze(now) {
    if (this.mood !== 'idle' || !this.watch) return false
    const typing = now - look.typing < 1400
    if (!typing && !look.moved) return false
    const r = this.svg.getBoundingClientRect()
    if (!r.width) return false
    const dx = (typing ? look.tx : look.x) - r.left - r.width / 2
    const dy = (typing ? look.ty : look.y) - r.top - r.height / 2
    const d = Math.hypot(dx, dy) || 1
    const m = Math.min(d / 160, 1) * 10
    this.ex.to = dx / d * m
    this.ey.to = dy / d * m * 0.8
    return typing
  }
  step(dt, now) {
    if (!this.svg.isConnected) return false
    let busy = this.gaze(now)
    if (this.mood === 'work') {
      busy = true
      if (now >= this.next) {
        this.next = now + 760
        this.to = radii[cycle[this.beat++ % cycle.length]]
        this.rot.to += Math.PI / 4
        this.ex.to = this.beat % 2 ? 7 : -7
        this.ey.to = this.beat % 3 ? 1 : 4
      }
    } else if (this.mood === 'think') {
      busy = true
      if (now >= this.next) {
        this.next = now + 1250
        this.beat++
        this.ex.to = this.beat % 2 ? 8 : -8
        this.ey.to = -7
        this.rot.to = this.beat % 2 ? 0.14 : -0.14
      }
    } else if (this.mood === 'oops') {
      busy = true
      if (now >= this.next) { this.next = now + 120; this.ex.to = this.beat++ % 2 ? 10 : -10; this.ey.to = 3 }
    } else if (this.mood === 'wait') {
      busy = true
      if (now >= this.next) { this.next = now + 2600; if (this.beat++) this.hop(0.8) }
    }
    if (this.until) {
      busy = true
      if (now > this.until) { this.until = 0; this.smile.to = 0 }
    }
    if (this.reopen) {
      busy = true
      if (now > this.reopen) { this.reopen = 0; this.open.to = 1 }
    }
    // 固定步长，掉帧时弹簧也不会炸。
    for (let left = dt; left > 0; left -= 1 / 120) {
      const h = Math.min(left, 1 / 120)
      for (const s of [this.rot, this.size, this.y, this.ex, this.ey, this.smile, this.open]) busy = s.step(h) || busy
      for (let i = 0; i < N; i++) {
        const gap = this.to[i] - this.r[i]
        this.v[i] += (gap * 150 - this.v[i] * 13) * h
        this.r[i] += this.v[i] * h
        if (Math.abs(gap) > 0.05 || Math.abs(this.v[i]) > 0.5) busy = true
      }
    }
    this.draw()
    return busy
  }
  draw() {
    const y = this.y.x
    this.path.setAttribute('d', outline(this.r, this.rot.x, this.size.x, 0, y))
    const ex = this.ex.x, ey = this.ey.x - 4 + y
    const open = Math.max(this.open.x, 0), smile = Math.min(Math.max(this.smile.x, 0), 1)
    this.eyes.setAttribute('d', eye(ex - 11, ey, open, smile, 1) + eye(ex + 11, ey, open, smile, -1))
  }
}

export function formOf(b) {
  const m = b?.avatar?.match(/^shape:(\w+)$/)
  if (m && forms[m[1]]) return m[1]
  return legacy[b?.color]?.[1] || 'round'
}
const emoji = b => b?.avatar && !b.avatar.startsWith('shape:') ? b.avatar : ''

// Avatar 画一个 bot。live 会眨眼，watch 会看着指针和输入框。
export function Avatar({ id, info, size = 24, mood = 'idle', live = false, watch = false }) {
  const b = info || bot(id)
  const svg = useRef()
  const body = useRef(null)
  const form = formOf(b)
  const face = emoji(b)
  useLayoutEffect(() => {
    if (!svg.current) return
    const me = body.current = new Body(svg.current, form)
    me.watch = watch
    if (watch) watchers.add(me)
    let timer
    const blink = () => { timer = setTimeout(() => { if (!document.hidden) me.blink(); blink() }, 2600 + Math.random() * 5200) }
    if (live && !calm()) blink()
    return () => { clearTimeout(timer); watchers.delete(me); active.delete(me); body.current = null }
  }, [face, live, watch])
  useLayoutEffect(() => { body.current?.setForm(form) }, [form])
  useLayoutEffect(() => { calm() ? body.current?.pose(mood) : body.current?.setMood(mood) }, [mood, face])
  if (face) return html`<span class=${'bot emoji ' + mood} style=${`--s:${size}px`}>${face}</span>`
  return html`<svg ref=${svg} class=${'bot ' + mood + (b ? '' : ' none')} style=${`--s:${size}px;--c:${tint(b?.color)};--e:${eyes(b?.color)}`} viewBox="-56 -56 112 112" aria-hidden="true"><path class="skin"/><path class="eyes"/>${calm() && (mood === 'work' || mood === 'wait') && html`<circle class="flag" cx="38" cy="38" r="15"/>`}</svg>`
}

// Cluster 是群的样子：成员缩成几个小形状。
const spots = [[[0, 0, 1]], [[-24, -14, .56], [22, 16, .56]], [[0, -25, .5], [-26, 19, .5], [26, 19, .5]], [[-24, -24, .46], [24, -24, .46], [-24, 24, .46], [24, 24, .46]]]
export function Cluster({ ids, size = 24, busy = false }) {
  const list = ids.map(bot).filter(Boolean).slice(0, 4)
  const at = spots[Math.max(list.length, 1) - 1]
  return html`<svg class=${'bot cluster' + (busy ? ' busy' : '')} style=${`--s:${size}px`} viewBox="-56 -56 112 112" aria-hidden="true"><g>
    ${list.map((b, i) => html`<path key=${b.id} style=${`fill:${tint(b.color)}`} d=${outline(radii[formOf(b)], 0, at[i][2], at[i][0], at[i][1])}/>`)}
  </g></svg>`
}

// moodOf 从当前状态推出 bot 的动作。chatId 不给时看它在所有地方的状态。
export function moodOf(id, chatId) {
  const mine = x => x.botId === id && (!chatId || x.chatId === chatId)
  const runs = store.state.runs.filter(r => mine(r) && r.status === 'running')
  if (runs.some(r => store.state.cards.some(k => k.runId === r.id && k.kind === 'permission'))) return 'wait'
  if (!runs.length) return 'idle'
  return runs.some(r => store.streams[r.id]?.activity || store.streams[r.id]?.text || r.activity) ? 'work' : 'think'
}
