// 通用小部件。
import { html, useLayoutEffect, useRef, useState } from '../vendor/preact-htm.js'
import { store, set, bot } from './store.js'

const paths = {
  plus: 'M12 5v14M5 12h14',
  close: 'M6 6l12 12M18 6L6 18',
  send: 'M12 19V5M6 11l6-6 6 6',
  stop: 'M7 7h10v10H7z',
  tasks: 'M9 6h11M9 12h11M9 18h11M4 6l1 1 2-2M4 12l1 1 2-2M4 18l1 1 2-2',
  compose: 'M12 5H6a2 2 0 00-2 2v11a2 2 0 002 2h11a2 2 0 002-2v-6M18 4l2 2-8 8H10v-2l8-8z',
  check: 'M5 12.500l4.500 4.500L19 7',
  arrow: 'M5 12h14M13 6l6 6-6 6',
  panel: 'M5 5h14a1 1 0 011 1v12a1 1 0 01-1 1H5a1 1 0 01-1-1V6a1 1 0 011-1zM15 5v14',
  book: 'M5 4h10a3 3 0 013 3v13H8a3 3 0 01-3-3V4zM5 17a3 3 0 013-3h10',
  gear: 'M4 7h9M17 7h3M4 17h3M11 17h9M15 4.5v5M9 14.5v5',
  inbox: 'M4 13l2.500-8h11L20 13v6H4v-6zM4 13h5l1 2h4l1-2h5',
  refresh: 'M20 11a8 8 0 10-1 5M20 5v6h-6',
  info: 'M12 11v6M12 7.500v.01M12 21a9 9 0 100-18 9 9 0 000 18z',
  down: 'M12 5v14M6 13l6 6 6-6',
  search: 'M11 18a7 7 0 100-14 7 7 0 000 14zM20 20l-4-4',
  menu: 'M4 7h16M4 12h16M4 17h16',
}

export const Icon = ({ name, size = 18 }) => html`<svg class="icon" width=${size} height=${size} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d=${paths[name]}/></svg>`

// Avatar 是一个带名字首字的色球；选了表情就画表情。working 时外圈会转。
export function Avatar({ id, info, size = 32, working = false }) {
  if (id === 'user') {
    const n = store.state.settings.userName || '我'
    return html`<div class="avatar me" style=${`--s:${size}px`}>${[...n][0]}</div>`
  }
  const b = info || bot(id)
  if (!b) return html`<div class="avatar gone" style=${`--s:${size}px`}>?</div>`
  return html`<div class=${'avatar' + (working ? ' working' : '') + (b.avatar ? ' plain' : '')} style=${`--s:${size}px;--c:${b.color || '#7d84a8'}`} title=${b.name}>
    ${b.avatar ? html`<span class="emoji">${b.avatar}</span>` : html`<span class="initial">${([...(b.name || '')][0] || '').toUpperCase()}</span>`}
  </div>`
}

export function Modal({ title, onClose, children, footer, wide }) {
  const box = useRef()
  // 同步聚焦，弹出后马上打的字不会丢。
  useLayoutEffect(() => {
    const before = document.activeElement
    const first = box.current.querySelector('[autofocus], input, textarea, select')
    ;(first || box.current).focus()
    return () => before?.focus?.()
  }, [])
  // 在框里按下、框外松开不算关闭。
  const down = useRef(false)
  return html`<div class="backdrop" onMouseDown=${e => { down.current = e.target === e.currentTarget }}
      onClick=${e => { if (down.current && e.target === e.currentTarget) onClose() }}>
    <div class=${'modal' + (wide ? ' wide' : '')} role="dialog" aria-modal="true" aria-label=${title} tabindex="-1" ref=${box}>
      <header><h2>${title}</h2><button class="ghost" onClick=${onClose} aria-label="关闭"><${Icon} name="close"/></button></header>
      <div class="body">${children}</div>
      ${footer && html`<footer>${footer}</footer>`}
    </div>
  </div>`
}

// confirm 弹应用自己的确认框（macOS 的网页视图不支持 window.confirm）。
export const confirm = (title, text, action, danger) => new Promise(resolve => {
  set({ confirm: { title, text, action, danger, resolve } })
})

export function ConfirmHost() {
  const c = store.confirm
  if (!c) return null
  const done = v => { c.resolve(v); set({ confirm: null }) }
  return html`<${Modal} title=${c.title} onClose=${() => done(false)} footer=${html`
      <button onClick=${() => done(false)}>取消</button>
      <button class=${c.danger ? 'danger' : 'primary'} autofocus onClick=${() => done(true)}>${c.action || '确定'}</button>`}>
    <p class="muted">${c.text}</p>
  </${Modal}>`
}

export const Toasts = () => html`<div class="toasts" aria-live="polite">
  ${store.toasts.map(t => html`<div key=${t.id} class=${'toast ' + t.kind}>${t.text}</div>`)}
</div>`

export function time(t) {
  const d = new Date(t)
  const now = new Date()
  const hm = d.toTimeString().slice(0, 5)
  if (d.toDateString() === now.toDateString()) return hm
  if (d.getFullYear() === now.getFullYear()) return `${d.getMonth() + 1}月${d.getDate()}日 ${hm}`
  return `${d.getFullYear()}-${d.getMonth() + 1}-${d.getDate()}`
}

// useField 给表单用：受控输入加一个提交中状态。
export function useForm(initial) {
  const [form, setForm] = useState(initial)
  const [busy, setBusy] = useState(false)
  const bind = key => ({ value: form[key] ?? '', onInput: e => setForm(f => ({ ...f, [key]: e.target.value })) })
  return { form, setForm, bind, busy, setBusy }
}
