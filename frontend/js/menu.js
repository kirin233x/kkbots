// 右键菜单。打开时记住是谁叫出来的，关掉把焦点还回去。
import { html, useEffect, useLayoutEffect, useRef, useState } from '../vendor/preact-htm.js'
import { store, set } from './store.js'
import { Icon } from './ui.js'
import { Presence } from './motion.js'

export function openMenu(e, items) {
  e.preventDefault()
  e.stopPropagation()
  const r = e.currentTarget.getBoundingClientRect()
  const at = e.type === 'contextmenu' && e.clientX ? { x: e.clientX, y: e.clientY } : { x: r.right - 8, y: r.bottom + 2 }
  set({ menu: { ...at, items: items.filter(Boolean), from: document.activeElement } })
}

const close = () => { const from = store.menu?.from; set({ menu: null }); if (from?.isConnected) from.focus({ preventScroll: true }) }

function Menu({ m }) {
  const box = useRef()
  const [pages, setPages] = useState([m.items])
  const items = pages.at(-1)
  useLayoutEffect(() => {
    const el = box.current, r = { width: el.offsetWidth, height: el.offsetHeight } // 进场时是缩小的，不能量画面上的大小
    el.style.left = Math.max(8, Math.min(m.x, innerWidth - r.width - 8)) + 'px'
    el.style.top = Math.max(8, Math.min(m.y, innerHeight - r.height - 8)) + 'px'
    el.querySelector('button')?.focus({ preventScroll: true })
  }, [pages])
  useEffect(() => {
    const out = e => { if (!box.current?.contains(e.target)) close() }
    window.addEventListener('pointerdown', out, true)
    window.addEventListener('blur', close)
    return () => { window.removeEventListener('pointerdown', out, true); window.removeEventListener('blur', close) }
  }, [])
  const key = e => {
    const list = [...box.current.querySelectorAll('button')]
    const step = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
    if (step) { e.preventDefault(); list[(list.indexOf(document.activeElement) + step + list.length) % list.length].focus() }
    if (e.key === 'Escape' || e.key === 'ArrowLeft' && pages.length > 1) { e.preventDefault(); e.stopPropagation(); pages.length > 1 ? setPages(pages.slice(0, -1)) : close() }
    if (e.key === 'Tab') { e.preventDefault(); close() }
  }
  const run = it => {
    if (it.items) return setPages([...pages, [{ text: it.text, back: true }, ...it.items]])
    if (it.back) return setPages(pages.slice(0, -1))
    close()
    it.run()
  }
  return html`<div class="menu floating" role="menu" ref=${box} onKeyDown=${key} onContextMenu=${e => e.preventDefault()}>
    ${items.map((it, i) => html`<button key=${pages.length + ':' + i} role=${it.on === undefined ? 'menuitem' : 'menuitemradio'} aria-checked=${it.on} class=${(it.danger ? 'danger-text' : '') + (it.back ? ' back' : '')} onClick=${() => run(it)}>
      ${it.back && html`<${Icon} name="back" size=${13}/>`}<span>${it.text}</span>${it.items && html`<${Icon} name="right" size=${13}/>`}${it.on && html`<${Icon} name="check" size=${13}/>`}</button>`)}
  </div>`
}

export const Menus = () => html`<${Presence} ms=${140}>${store.menu && html`<${Menu} key=${store.menu.x + ',' + store.menu.y} m=${store.menu}/>`}</${Presence}>`
