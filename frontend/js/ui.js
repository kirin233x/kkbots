// 通用小部件。
import { html, useLayoutEffect, useEffect, useRef, useState } from '../vendor/preact-htm.js'
import { copy } from './api.js'
import { store, set, toast } from './store.js'
import { Glide, Items, Presence, lastPress, useAutoHeight } from './motion.js'

export function CopyButton({ text, label = '复制' }) {
  const [done, setDone] = useState(false)
  const timer = useRef()
  useEffect(() => () => clearTimeout(timer.current), [])
  const click = async () => {
    try {
      await copy(text)
      clearTimeout(timer.current)
      setDone(true)
      timer.current = setTimeout(() => setDone(false), 1500)
    } catch {
      setDone(false)
      toast('复制失败，请选中文字后手动复制')
    }
  }
  if (!store.display.copy) return null
  const hint = done ? '已复制' : label
  return html`<button type="button" class=${done ? 'copy-icon copied' : 'copy-icon'} onClick=${click} aria-label=${hint} data-tip=${hint}>
    <${Icon} name=${done ? 'check' : 'copy'} size=${16}/>
  </button>`
}

const paths = {
  pulse: 'M2.5 12h5l3-9 4.5 18 2.5-9h4',
  bell: 'M4 17c2.5-3 2-5.5 2-7.5a6 6 0 0 1 12 0c0 2-.5 4.5 2 7.5zM9.5 19a2.7 2.7 0 0 0 5 0',
  steps: 'M6 7v3m0 4v3M4 5a2 2 0 1 0 4 0 2 2 0 1 0-4 0M4 12a2 2 0 1 0 4 0 2 2 0 1 0-4 0M4 19a2 2 0 1 0 4 0 2 2 0 1 0-4 0M12 5h8M12 12h6M12 19h8',
  copy: 'M10 8h9a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2h-9a2 2 0 0 1-2-2v-9a2 2 0 0 1 2-2zM5 16a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2',
  clip: 'M17.500 11.200l-6 6a3.700 3.700 0 01-5.200-5.200l7-7a2.500 2.500 0 013.500 3.500l-6.800 6.800a1.200 1.200 0 01-1.700-1.700l6-6',
  file: 'M7 4.500h6.500L18 9v9.500a1.500 1.500 0 01-1.500 1.500h-9A1.500 1.500 0 016 18.500v-12.500A1.500 1.500 0 017 4.500zM13.500 4.500V9H18',
  clock: 'M12 20a8 8 0 100-16 8 8 0 000 16zM12 7.500V12l3 2',
  phone: 'M8.500 3.500h7A1.500 1.500 0 0117 5v14a1.500 1.500 0 01-1.500 1.500h-7A1.500 1.500 0 017 19V5a1.500 1.500 0 011.500-1.500zM11 17.800h2',
  globe: 'M12 4.500a7.500 7.500 0 100 15 7.500 7.500 0 000-15zM4.500 12h15M12 4.500c2.500 2 3.300 4.700 3.300 7.500s-.800 5.500-3.300 7.500c-2.500-2-3.300-4.700-3.300-7.500s.800-5.500 3.300-7.500z',
  image: 'M6 5h12a1.500 1.500 0 011.500 1.500v11A1.500 1.500 0 0118 19H6a1.500 1.500 0 01-1.500-1.500v-11A1.500 1.500 0 016 5zM9 10.500v.01M4.500 16l4-3.500 3 2.500 3.500-3.500 4.500 4',
  table: 'M5.500 5h13A1.500 1.500 0 0120 6.500v11a1.500 1.500 0 01-1.500 1.500h-13A1.500 1.500 0 014 17.500v-11A1.500 1.500 0 015.500 5zM4 9.700h16M4 14.300h16M10 9.700V19',
  pencil: 'M4 20l4.4-1.1L20 7.3a2 2 0 000-2.8l-.5-.5a2 2 0 00-2.8 0L5.1 15.6 4 20zM14.8 5.9l3.3 3.3',
  replyBubble: 'M5 4h14q2 0 2 2v8q0 2-2 2H11l-6 5v-5q-2 0-2-2V6q0-2 2-2ZM8 10h8m-3-3 3 3-3 3',
  reply: 'M5 5.5h3a2 2 0 0 1 2 2V11c0 4-2 6.5-5.5 7.5v-2.8Q6.7 14.7 7 12.5H5a2 2 0 0 1-2-2v-3a2 2 0 0 1 2-2ZM16 5.5h3a2 2 0 0 1 2 2V11c0 4-2 6.5-5.5 7.5v-2.8Q17.7 14.7 18 12.5h-2a2 2 0 0 1-2-2v-3a2 2 0 0 1 2-2Z',
  mic: 'M12 4a2.800 2.800 0 0 1 2.800 2.800v4.400a2.800 2.800 0 0 1-5.600 0V6.800A2.800 2.800 0 0 1 12 4zM6.500 11.500a5.500 5.500 0 0 0 11 0M12 17v3',
  meter: 'M4.500 17a8 8 0 1 1 15 0M12 15l3.500-4.500',
  more: 'M6.500 12v.01M12 12v.01M17.500 12v.01',
  topic: 'M5 6.500h14v9h-8l-4 3.500v-3.500H5zM12 8.700v4.600M9.700 11h4.600',
  plus: 'M12 5.5v13M5.500 12h13',
  close: 'M7 7l10 10M17 7L7 17',
  up: 'M12 19V5.500M6 11.500l6-6 6 6',
  check: 'M5.500 12.500l4.300 4.300L18.500 7.500',
  search: 'M11 17.500a6.500 6.500 0 100-13 6.500 6.500 0 000 13zM19.500 19.500l-3.900-3.900',
  tasks: 'M4.500 7l1.500 1.500L8.500 5.500M4.500 16l1.500 1.500 2.500-3M12.500 7h7.500M12.500 16h7.500',
  side: 'M6 5h12a2 2 0 012 2v10a2 2 0 01-2 2H6a2 2 0 01-2-2V7a2 2 0 012-2zM9.500 5v14',
  info: 'M12 11.500V16M12 8.200v.01M12 20a8 8 0 100-16 8 8 0 000 16z',
  fresh: 'M19 12a7 7 0 11-2.200-5.100M19 4.500v3.800h-3.800',
  down: 'M12 5.500v13M6.500 13l5.500 5.500 5.500-5.500',
  right: 'M9.500 6l6 6-6 6',
  back: 'M14.500 6l-6 6 6 6',
  minus: 'M6 12h12',
  group: 'M9 11.500a3 3 0 100-6 3 3 0 000 6zM3.500 18.500c.5-2.800 2.600-4.500 5.500-4.500s5 1.700 5.500 4.500M16 6a2.800 2.800 0 010 5.300M17.500 14.300c1.700.6 2.700 2 3 4.200',
  gear: 'M4.500 8h8M17.500 8h2M4.500 16h2M11.500 16h8M15 10.300a2.300 2.300 0 100-4.600 2.300 2.300 0 000 4.600zM9 18.300a2.300 2.300 0 100-4.600 2.300 2.300 0 000 4.600z',
  inbox: 'M4.500 13.500L6.800 6h10.400l2.300 7.500V18h-15v-4.500zM4.500 13.500h4.600l1 2h3.800l1-2h4.600',
  moon: 'M19 14.500A7.500 7.500 0 019.500 5a7.500 7.500 0 109.500 9.500z',
  book: 'M6 4.500h12v15H8a2 2 0 01-2-2v-13zM6 17.500a2 2 0 012-2h10',
}

export const Icon = ({ name, size = 18, draw = false }) => html`<svg class=${'icon' + (draw ? ' draw' : '')} width=${size} height=${size} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d=${paths[name]} pathLength=${draw ? 1 : undefined}/></svg>`

export function Modal({ title, onClose, children, footer, size = '', bare = false, head }) {
  const box = useRef()
  const body = useRef()
  useAutoHeight(body)
  // 同步聚焦，弹出后马上打的字不会丢。
  useLayoutEffect(() => {
    const el = box.current
    const p = lastPress()
    if (p) {
      const r = el.getBoundingClientRect()
      el.style.transformOrigin = `${p.x - r.left}px ${p.y - r.top}px`
    }
    const before = document.activeElement
    ;(el.querySelector('[autofocus]') || el.querySelector('input:not([type=checkbox]), textarea') || el).focus({ preventScroll: true })
    return () => before?.isConnected && before.focus?.({ preventScroll: true })
  }, [])
  // 在框里按下、框外松开不算关闭。
  const down = useRef(false)
  return html`<div class="backdrop" onMouseDown=${e => { down.current = e.target === e.currentTarget }}
      onClick=${e => { if (down.current && e.target === e.currentTarget) onClose() }}>
    <div class=${'modal ' + size} role="dialog" aria-modal="true" aria-label=${title} tabindex="-1" ref=${box}>
      ${!bare && html`<header>${head || html`<h2>${title}</h2>`}<button class="tool" onClick=${onClose} aria-label="关闭"><${Icon} name="close"/></button></header>`}
      <div class="body" ref=${body}>${children}</div>
      ${footer && html`<footer>${footer}</footer>`}
    </div>
  </div>`
}

// confirm 弹应用自己的确认框（macOS 的网页视图不支持 window.confirm）。
export const confirm = (title, text, action, danger) => new Promise(resolve => {
  set({ confirm: { title, text, action, danger, resolve } })
})

// ask 问一句话，取消返回空。
export const ask = (title, placeholder, value = '') => new Promise(resolve => {
  set({ confirm: { title, placeholder, value, resolve } })
})

function AskBox({ c, done }) {
  const [text, setText] = useState(c.value)
  const ok = e => { e?.preventDefault(); if (text.trim()) done(text.trim()) }
  return html`<${Modal} title=${c.title} size="small" bare=${true} onClose=${() => done('')} footer=${html`
      <button onClick=${() => done('')}>取消</button><button class="primary" disabled=${!text.trim()} onClick=${ok}>确定</button>`}>
    <h2>${c.title}</h2><form onSubmit=${ok}><input class="asked" maxlength="40" placeholder=${c.placeholder} aria-label=${c.placeholder} value=${text} onInput=${e => setText(e.target.value)} onFocus=${e => e.target.select()}/></form>
  </${Modal}>`
}

export function ConfirmHost() {
  const c = store.confirm
  const done = v => { c.resolve(v); set({ confirm: null }) }
  return html`<${Presence}>${c && (c.placeholder ? html`<${AskBox} key=${c.title} c=${c} done=${done}/>` : html`<${Modal} title=${c.title} size="small" bare=${true} onClose=${() => done(false)} footer=${html`
      <button onClick=${() => done(false)}>取消</button>
      <button class=${c.danger ? 'danger' : 'primary'} autofocus onClick=${() => done(true)}>${c.action || '确定'}</button>`}>
    <h2>${c.title}</h2><p class="muted">${c.text}</p>
  </${Modal}>`)}</${Presence}>`
}

export const Toasts = () => html`<div class="toasts" aria-live="polite">
  <${Items} items=${store.toasts} render=${t => html`<div class=${'toast ' + t.kind}>${t.kind === 'ok' && html`<${Icon} name="check" size=${15} draw=${true}/>`}${t.text}</div>`}/>
</div>`

export function time(t) {
  const d = new Date(t)
  const now = new Date()
  const hm = d.toTimeString().slice(0, 5)
  if (d.toDateString() === now.toDateString()) return hm
  if (d.getFullYear() === now.getFullYear()) return `${d.getMonth() + 1}月${d.getDate()}日 ${hm}`
  return `${d.getFullYear()}-${d.getMonth() + 1}-${d.getDate()}`
}

// Segments 是一排互斥选项，底色会滑过去。
export const Segments = ({ value, options, onChange, label }) => html`<div class="segments" role="radiogroup" aria-label=${label}>
  <${Glide}/>${options.map(([v, text]) => html`<button type="button" role="radio" aria-checked=${v === value} data-on=${v === value} onClick=${() => onChange(v)}>${text}</button>`)}
</div>`

export const Toggle = ({ on, onChange, label }) => html`<button type="button" class="toggle" role="switch" aria-checked=${!!on} aria-label=${label} onClick=${() => onChange(!on)}><i></i></button>`

export function Stepper({ value, min = 1, max = 999, step = 1, onChange, label }) {
  const [text, setText] = useState(String(value))
  useEffect(() => setText(String(value)), [value])
  const commit = v => {
    const n = Math.min(Math.max(Math.round(+v) || min, min), max)
    setText(String(n))
    if (n !== value) onChange(n)
  }
  return html`<span class="stepper">
    <button type="button" aria-label=${label + '减少'} disabled=${value <= min} onClick=${() => commit(value - step)}><${Icon} name="minus" size=${14}/></button>
    <input inputmode="numeric" aria-label=${label} value=${text} onInput=${e => setText(e.target.value)} onBlur=${() => commit(text)} onKeyDown=${e => e.key === 'Enter' && commit(text)}/>
    <button type="button" aria-label=${label + '增加'} disabled=${value >= max} onClick=${() => commit(value + step)}><${Icon} name="plus" size=${14}/></button>
  </span>`
}

// useForm 给表单用：受控输入加一个提交中状态。
export function useForm(initial) {
  const [form, setForm] = useState(initial)
  const [busy, setBusy] = useState(false)
  const bind = key => ({ value: form[key] ?? '', onInput: e => { const v = e.target.value; setForm(f => ({ ...f, [key]: v })) } })
  return { form, setForm, bind, busy, setBusy }
}
