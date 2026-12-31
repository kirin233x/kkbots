import { html, useState, useEffect, useRef, useLayoutEffect } from '../vendor/preact-htm.js'
import { store, act, draft, bot } from './store.js'
import { Icon, Avatar } from './ui.js'

// 光标前正在打的 @。
function mentionAt(text, caret) {
  const m = text.slice(0, caret).match(/[@＠]([^\s@＠]{0,20})$/)
  if (!m) return null
  const at = caret - m[0].length
  if (at > 0 && /[A-Za-z0-9._-]/.test(text[at - 1])) return null
  return { at, query: m[1].toLowerCase() }
}

export function Composer({ c, busy }) {
  const [text, setText] = useState(draft(c.id))
  const [popup, setPopup] = useState(null)
  const [sending, setSending] = useState(false)
  const box = useRef()

  useLayoutEffect(() => {
    const el = box.current
    el.style.height = 'auto'
    el.style.height = Math.min(el.scrollHeight, 200) + 'px'
  }, [text])

  useEffect(() => { if (matchMedia('(pointer: fine)').matches) box.current.focus() }, [c.id])

  useEffect(() => {
    const fill = e => { update(e.detail); box.current.focus() }
    window.addEventListener('kkbots:fill', fill)
    return () => window.removeEventListener('kkbots:fill', fill)
  }, [c.id])

  const update = value => {
    setText(value)
    draft(c.id, value)
  }

  const choices = q => {
    const list = c.members.map(bot).filter(Boolean).map(b => ({ id: b.id, name: b.name, intro: b.intro }))
    if (list.length > 1) list.push({ id: 'all', name: '所有人', intro: '每个成员都回答' })
    return list.filter(x => x.name.toLowerCase().includes(q))
  }

  const refresh = () => {
    if (c.kind !== 'group') return
    const el = box.current
    const m = mentionAt(el.value, el.selectionStart)
    const items = m ? choices(m.query) : []
    setPopup(p => items.length ? { ...m, items, index: p && p.at === m.at ? Math.min(p.index, items.length - 1) : 0 } : null)
  }

  const pick = item => {
    const el = box.current
    const head = text.slice(0, popup.at) + '@' + item.name + ' '
    const next = head + text.slice(el.selectionStart).replace(/^ /, '')
    update(next)
    setPopup(null)
    requestAnimationFrame(() => { el.focus(); el.setSelectionRange(head.length, head.length) })
  }

  const send = async () => {
    const value = text.trim()
    if (!value || sending) return
    setSending(true)
    update('')
    setPopup(null)
    const ok = await act('send', { chatId: c.id, text: value })
    if (!ok) update(value)
    setSending(false)
    window.dispatchEvent(new CustomEvent('kkbots:sent'))
  }

  const key = e => {
    // 输入法选词时的回车和方向键不能当命令。
    if (e.isComposing || e.keyCode === 229) return
    if (popup) {
      const step = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
      if (step) {
        e.preventDefault()
        setPopup({ ...popup, index: (popup.index + step + popup.items.length) % popup.items.length })
        return
      }
      if (e.key === 'Enter' || e.key === 'Tab') { e.preventDefault(); pick(popup.items[popup.index]); return }
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); setPopup(null); return }
    }
    if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); send() }
  }

  const target = c.kind === 'dm' ? c.name : `主 bot ${bot(c.leader)?.name || ''}`
  return html`<div class="composer-wrap">
    ${popup && html`<div class="mentions" role="listbox">
      ${popup.items.map((it, i) => html`<button role="option" aria-selected=${i === popup.index} class=${i === popup.index ? 'current' : ''}
          onMouseDown=${e => { e.preventDefault(); pick(it) }} onMouseEnter=${() => setPopup({ ...popup, index: i })}>
        ${it.id === 'all' ? html`<span class="avatar all" style="--s:26px">@</span>` : html`<${Avatar} id=${it.id} size=${26}/>`}
        <b>${it.name}</b><span class="muted">${it.intro}</span>
      </button>`)}
    </div>`}
    <div class="composer">
      <textarea ref=${box} rows="1" value=${text} aria-label="消息"
        placeholder=${c.kind === 'group' ? `发消息给${target}，@ 指定成员` : `发消息给${target}`}
        onInput=${e => { update(e.target.value); refresh() }} onKeyDown=${key}
        onKeyUp=${e => (e.key === 'ArrowLeft' || e.key === 'ArrowRight') && refresh()}
        onClick=${refresh} onBlur=${() => setPopup(null)}></textarea>
      ${busy && html`<button class="round stop" title="全部停止（⌘.）" aria-label="停止" onClick=${() => act('stop', { chatId: c.id })}><${Icon} name="stop" size=${16}/></button>`}
      <button class="round send" title="发送（Enter）" aria-label="发送" disabled=${!text.trim()} onClick=${send}><${Icon} name="send"/></button>
    </div>
    <div class="hint">Enter 发送，Shift+Enter 换行${c.kind === 'group' ? '，没有 @ 时由主 bot 回答' : ''}</div>
  </div>`
}
