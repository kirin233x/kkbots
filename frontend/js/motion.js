// 动效底座：弹簧曲线、进出场、滑动高亮、高度过渡、位置飞行。
import { html, useState, useEffect, useLayoutEffect, useRef } from '../vendor/preact-htm.js'

const reduced = matchMedia('(prefers-reduced-motion: reduce)')
export const calm = () => reduced.matches

// 把阻尼弹簧采样成 linear() 曲线。z 越小回弹越明显。旧浏览器退回贝塞尔。
function spring(z, w) {
  const d = w * Math.sqrt(1 - z * z)
  const out = []
  for (let i = 0; i <= 36; i++) {
    const t = i / 36
    out.push(+(1 - Math.exp(-z * w * t) * (Math.cos(d * t) + (z * w / d) * Math.sin(d * t))).toFixed(4))
  }
  out[36] = 1
  return `linear(${out.join(',')})`
}
const modern = CSS.supports('transition-timing-function', 'linear(0, 1)')
export const ease = {
  glide: modern ? spring(0.98, 8.2) : 'cubic-bezier(.22, 1, .36, 1)',
  spring: modern ? spring(0.78, 9.4) : 'cubic-bezier(.24, 1.2, .4, 1)',
  bounce: modern ? spring(0.52, 13) : 'cubic-bezier(.3, 1.5, .5, 1)',
}
for (const [k, v] of Object.entries(ease)) document.documentElement.style.setProperty('--' + k, v)

// plain 换成普通曲线。WebKit 遇到 linear() 会把动画放回主线程，手机上一忙就顿。
export function plain() {
  Object.assign(ease, { glide: 'cubic-bezier(.22, 1, .36, 1)', spring: 'cubic-bezier(.24, 1.2, .4, 1)', bounce: 'cubic-bezier(.3, 1.5, .5, 1)' })
  for (const [k, v] of Object.entries(ease)) document.documentElement.style.setProperty('--' + k, v)
  light = true
}
// 手机上不播会牵动排版的高度动画。
export let light = false

export function animate(el, frames, ms = 480, easing = ease.glide) {
  if (!el?.animate || calm()) return null
  return el.animate(frames, { duration: ms, easing })
}

// 最近一次按下的位置，弹窗从那里展开。
let press = null
window.addEventListener('pointerdown', e => { press = { x: e.clientX, y: e.clientY, at: performance.now() } }, true)
export const lastPress = () => press && performance.now() - press.at < 700 ? press : null

// Presence 让内容离开时先播完退场（祖先带 .leaving）再卸载。
export function Presence({ children, ms = 240 }) {
  const kept = useRef(null)
  const timer = useRef(null)
  const [, tick] = useState(0)
  if (children) {
    kept.current = children
    clearTimeout(timer.current)
    timer.current = null
  }
  useEffect(() => {
    if (children || !kept.current || timer.current) return
    timer.current = setTimeout(() => { kept.current = timer.current = null; tick(n => n + 1) }, calm() ? 0 : ms)
  })
  if (!kept.current) return null
  return html`<div class=${'presence' + (children ? '' : ' leaving')}>${kept.current}</div>`
}

// Items 是带进出场的列表。首次出现的那批不播进场。
export function Items({ items, render, ms = 320, id = x => x.id }) {
  const kept = useRef(null)
  const [, tick] = useState(0)
  const first = !kept.current
  const old = kept.current || []
  const now = new Set(items.map(id))
  const next = items.map(item => {
    const key = id(item)
    return { key, item, fresh: old.find(o => o.key === key && !o.gone)?.fresh ?? !first }
  })
  old.forEach((o, i) => {
    if (now.has(o.key)) return
    if (!o.gone) {
      o.gone = true
      setTimeout(() => { kept.current = kept.current.filter(x => x !== o); tick(n => n + 1) }, calm() ? 0 : ms)
    }
    next.splice(Math.min(i, next.length), 0, o)
  })
  kept.current = next
  return next.map(o => html`<div key=${o.key} class=${'item' + (o.gone ? ' gone' : o.fresh ? ' fresh' : '')} inert=${o.gone}><div>${render(o.item)}</div></div>`)
}

// Glide 是会滑到当前项下面的底色。放在有定位的容器里，当前项带 data-on="true"。
export function Glide() {
  const el = useRef()
  const seen = useRef({})
  const place = () => {
    const me = el.current
    if (!me) return
    const box = me.parentNode
    const on = box.querySelector('[data-on="true"]')
    if (!on) { me.style.opacity = 0; seen.current.on = null; return }
    // 正在播动画的祖先会变成 offsetParent，所以一层层加上去。
    let x = 0, y = 0
    for (let n = on; n && n !== box; n = n.offsetParent) { x += n.offsetLeft; y += n.offsetTop }
    const at = `translate(${x}px, ${y}px)`
    const size = [on.offsetWidth, on.offsetHeight].join()
    if (seen.current.on === on && seen.current.at === at && seen.current.size === size) return
    // 还是同一项，只是被别的项挤动了：贴着走，不滑。
    const jump = !seen.current.on || seen.current.on === on
    seen.current = { on, at, size }
    if (jump) me.style.transition = 'opacity .2s'
    me.style.opacity = 1
    me.style.width = on.offsetWidth + 'px'
    me.style.height = on.offsetHeight + 'px'
    me.style.transform = at
    if (jump) { me.offsetWidth; me.style.transition = '' }
  }
  const watch = useRef(null)
  useLayoutEffect(() => {
    watch.current ||= new ResizeObserver(place)
    watch.current.observe(el.current.parentNode)
    for (const n of el.current.parentNode.children) if (n !== el.current) watch.current.observe(n)
    place()
  })
  useEffect(() => () => watch.current.disconnect(), [])
  return html`<i class="glide" ref=${el}></i>`
}

// useFocus 让刚出现的输入框马上拿到焦点。
export function useFocus(on = true) {
  const ref = useRef()
  useLayoutEffect(() => { if (on) ref.current?.focus({ preventScroll: true }) }, [])
  return ref
}

// useAutoHeight 让元素内容变化时高度平滑过去。
export function useAutoHeight(ref) {
  const last = useRef(0)
  const run = useRef(null)
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const from = run.current ? el.offsetHeight : last.current
    run.current?.cancel()
    run.current = null
    const to = el.offsetHeight
    last.current = to
    if (light || !from || Math.abs(from - to) < 2) return
    const a = animate(el, [{ height: from + 'px' }, { height: to + 'px' }], 420)
    if (!a) return
    el.classList.add('sizing')
    run.current = a
    a.onfinish = () => { el.classList.remove('sizing'); if (run.current === a) run.current = null }
  })
}

// Roll 换字时旧的往上走、新的从下面来。
export function Roll({ text, cls = '' }) {
  const now = useRef(text)
  const n = useRef(0)
  const old = useRef(null)
  if (now.current !== text) {
    old.current = { text: now.current, key: n.current }
    now.current = text
    n.current++
  }
  return html`<span class=${'roll ' + cls}>
    ${old.current && html`<span class="out" key=${old.current.key} aria-hidden="true">${old.current.text}</span>`}
    <span class=${n.current ? 'in' : ''} key=${n.current}>${text}</span>
  </span>`
}
