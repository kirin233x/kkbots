import { html, useState, useEffect, useRef, useLayoutEffect } from '../vendor/preact-htm.js'
import { store, act, draft, bot } from './store.js'
import { Icon } from './ui.js'
import { Avatar, noticeTyping } from './shape.js'
import { Glide, Presence, animate, ease } from './motion.js'
import { hue } from './markdown.js'
import { Tray, addFiles, pendingFiles } from './files.js'

// 光标前正在打的 @。
function mentionAt(text, caret) {
  const m = text.slice(0, caret).match(/[@＠]([^\s@＠]{0,20})$/)
  if (!m) return null
  const at = caret - m[0].length
  if (at > 0 && /[A-Za-z0-9._-]/.test(text[at - 1])) return null
  return { at, query: m[1].toLowerCase() }
}

// 光标前正在打的 /，只认开头或空格后面的，路径里的不算。
function slashAt(text, caret) {
  const m = text.slice(0, caret).match(/(?:^|\s)\/([^\s/]{0,20})$/)
  return m && { at: caret - m[1].length - 1, query: m[1].toLowerCase() }
}

export function Composer({ c, busy }) {
  const [text, setText] = useState(draft(c.id))
  const [popup, setPopup] = useState(null)
  const [sending, setSending] = useState(false)
  const box = useRef()
  const shell = useRef()
  const under = useRef()
  const picker = useRef()
  const files = pendingFiles(c.id)

  const tall = useRef(0)
  useLayoutEffect(() => {
    const el = box.current
    el.style.height = 'auto'
    const h = Math.min(el.scrollHeight, 220)
    el.style.height = h + 'px'
    if (tall.current && tall.current !== h) animate(el, [{ height: tall.current + 'px' }, { height: h + 'px' }], 260)
    tall.current = h
  }, [text])

  // 换会话时换草稿，输入框本身不重建，才能滑到新位置。
  useLayoutEffect(() => { setText(draft(c.id)); setPopup(null) }, [c.id])
  useEffect(() => { if (matchMedia('(pointer: fine)').matches && !store.modal && !store.create) box.current.focus({ preventScroll: true }) }, [c.id])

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

  const asked = useRef(0)
  const refresh = async () => {
    const el = box.current
    const s = slashAt(el.value, el.selectionStart)
    const me = ++asked.current
    if (s) {
      const list = await act('skillsFor', { chatId: c.id, text: el.value })
      if (me !== asked.current || !Array.isArray(list)) return
      const items = list.filter(x => x.name.toLowerCase().includes(s.query)).map(x => ({ id: x.owner + '/' + x.name, skill: true, name: x.name, intro: x.summary || (x.owner ? bot(x.owner)?.name + '会的' : '大家都会的') }))
      if (!items.length && !s.query) items.push({ id: 'none', none: true, name: '还没有技能', intro: '在 bot 的资料里新建，或者让它把做法存下来' })
      setPopup(p => items.length ? { ...s, items, index: p && p.at === s.at ? Math.min(p.index, items.length - 1) : 0 } : null)
      return
    }
    if (c.kind !== 'group') return setPopup(null)
    const m = mentionAt(el.value, el.selectionStart)
    const items = m ? choices(m.query) : []
    setPopup(p => items.length ? { ...m, items, index: p && p.at === m.at ? Math.min(p.index, items.length - 1) : 0 } : null)
  }

  const pick = item => {
    if (item.none) return setPopup(null)
    const el = box.current
    const head = text.slice(0, popup.at) + (item.skill ? `用「${item.name}」技能，` : '@' + item.name + ' ')
    const next = head + text.slice(el.selectionStart).replace(/^ /, '')
    update(next)
    setPopup(null)
    requestAnimationFrame(() => { el.focus(); el.setSelectionRange(head.length, head.length) })
  }

  const send = async () => {
    const value = text.trim()
    if (!value && !files.length || sending || files.some(f => f.busy)) return
    setSending(true)
    store.launch = { rect: box.current.getBoundingClientRect(), text: value, at: performance.now() }
    animate(shell.current, [{ transform: 'scale(1)' }, { transform: 'scale(.985)' }, { transform: 'scale(1)' }], 420, ease.glide)
    update('')
    store.files[c.id] = []
    setPopup(null)
    window.dispatchEvent(new CustomEvent('kkbots:sent'))
    const ok = await act('send', { chatId: c.id, text: value, files: files.map(f => f.id) })
    if (!ok) { update(value); store.files[c.id] = files }
    setSending(false)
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

  // 输入框底下垫一层同样的字，用来给 @成员 上色；真正的输入框只留光标。
  const paint = () => {
    if (c.kind !== 'group' || !/[@＠]/.test(text)) return text
    const names = [...c.members.map(id => bot(id)?.name).filter(Boolean), '所有人'].sort((a, b) => b.length - a.length)
    const re = new RegExp(`([@＠](?:${names.map(n => n.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('|')}))`, 'g')
    return text.split(re).map((s, i) => i % 2 ? html`<span class="mention" style=${hue(s.slice(1))}>${s}</span>` : s)
  }

  // 有字就发送；没字又有人在忙，同一个按钮变成停止；两样都要时，停止单独站在旁边。
  const ready = !!text.trim() || files.length > 0
  const loading = files.some(f => f.busy)
  const paste = e => {
    const list = e.clipboardData?.files
    // 从表格、网页复制的文字常常附带一张图，有字就当文字贴。
    if (!list?.length || e.clipboardData.getData('text/plain')) return
    e.preventDefault()
    addFiles(c.id, list)
  }
  const mode = ready ? 'send' : busy ? 'stop' : 'idle'
  const lead = bot(c.leader)?.name
  return html`<div class="composer-wrap">
    <${Presence} ms=${160}>${popup && html`<div class="mentions" role="listbox">
      <${Glide}/>
      ${popup.items.map((it, i) => html`<button role="option" key=${it.id} aria-selected=${i === popup.index} data-on=${i === popup.index}
          onMouseDown=${e => { e.preventDefault(); pick(it) }} onMouseMove=${() => popup.index !== i && setPopup({ ...popup, index: i })}>
        ${it.skill || it.none ? html`<span class="at"><${Icon} name="book" size=${16}/></span>` : it.id === 'all' ? html`<span class="at">@</span>` : html`<${Avatar} id=${it.id} size=${24}/>`}
        <span>${it.name}</span><span class="muted">${it.intro}</span>
      </button>`)}
    </div>`}</${Presence}>
    <div class="composer" ref=${shell} onMouseDown=${e => { if (e.target === e.currentTarget) { e.preventDefault(); box.current.focus() } }}>
      ${files.length > 0 && html`<${Tray} chat=${c.id}/>`}
      <button class="tool attach" data-tip="加图片或文件" aria-label="加图片或文件" onClick=${() => picker.current.click()}><${Icon} name="clip" size=${18}/></button>
      <input type="file" multiple hidden ref=${picker} aria-label="选择附件" onChange=${e => { addFiles(c.id, e.target.files); e.target.value = ''; box.current.focus() }}/>
      <div class="paper"><div class="ink" ref=${under} aria-hidden="true">${paint()}${'\u200b'}</div>
      <textarea ref=${box} rows="1" value=${text} aria-label="消息"
        placeholder=${c.kind === 'group' ? `交给${lead || '大家'}，@ 找成员，/ 用技能` : `和${c.name}说点什么，/ 用技能`}
        onInput=${e => { update(e.target.value); refresh(); noticeTyping(e.target) }} onKeyDown=${key} onPaste=${paste}
        onKeyUp=${e => (e.key === 'ArrowLeft' || e.key === 'ArrowRight') && refresh()}
        onClick=${refresh} onBlur=${() => { asked.current++; setPopup(null) }} onScroll=${e => { under.current.scrollTop = e.target.scrollTop }}></textarea></div>
      <${Presence} ms=${180}>${busy && ready && html`<button class="halt" title="全部停止（⌘.）" aria-label="停止" onClick=${() => act('stop', { chatId: c.id })}><i></i></button>`}</${Presence}>
      <button class=${'go ' + mode} title=${mode === 'stop' ? '全部停止（⌘.）' : '发送（Enter）'} aria-label=${mode === 'stop' ? '停止' : '发送'}
        disabled=${mode === 'idle' || mode === 'send' && loading} onClick=${() => mode === 'stop' ? act('stop', { chatId: c.id }) : send()}>
        <${Icon} name="up"/><i></i>
      </button>
    </div>
  </div>`
}
