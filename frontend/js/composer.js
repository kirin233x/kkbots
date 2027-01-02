import { html, useState, useEffect, useRef, useLayoutEffect } from '../vendor/preact-htm.js'
import { store, act, draft, dropReply, bot, toast } from './store.js'
import { Icon } from './ui.js'
import { Avatar, noticeTyping } from './shape.js'
import { Glide, Presence, animate, ease, light } from './motion.js'
import { hue } from './markdown.js'
import { Tray, addFiles, pendingFiles } from './files.js'
import { canListen, listen } from './voice.js'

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
  const sending = useRef(new Set())
  const box = useRef()
  const shell = useRef()
  const under = useRef()
  const picker = useRef()
  const files = pendingFiles(c.id)
  const reply = store.reply[c.id]
  const [mic, setMic] = useState(null) // 正在听 { ready, level, stop }
  const ears = useRef(null)
  const hush = () => { const e = ears.current; ears.current = null; setMic(null); e?.stop() }
  // 听到的字接在已经写的后面，边听边出。手动改了、发出去了、换会话了就停。
  const talk = () => {
    if (ears.current) return ears.current.stop() // 等它把最后一点字报完
    const me = { chat: c.id, before: box.current.value.replace(/\s+$/, '') }
    let told = false // 联网识别只提醒一次
    ears.current = me
    setMic({ level: 0 })
    me.stop = listen(c.id, h => {
      if (h.problem && ears.current === me) toast(h.problem)
      if (ears.current !== me) return
      if (h.ready && h.online && !told) { told = true; toast('这次没有限定在本机识别，可能会联网', 'info') }
      if (h.text) update(me.before + (/[A-Za-z0-9]$/.test(me.before) ? ' ' : '') + h.text)
      if (h.done) { ears.current = null; setMic(null); box.current.focus() }
      else setMic(m => ({ ...m, ready: m?.ready || h.ready || !!h.text, level: h.level ?? m?.level ?? 0 }))
    })
    box.current.focus()
  }
  useLayoutEffect(() => hush, [c.id])

  const tall = useRef(0)
  useLayoutEffect(() => {
    const el = box.current
    el.style.height = 'auto'
    const h = Math.min(el.scrollHeight, 220)
    el.style.height = h + 'px'
    if (!light && tall.current && tall.current !== h) animate(el, [{ height: tall.current + 'px' }, { height: h + 'px' }], 260)
    tall.current = h
  }, [text])

  // 换会话时换草稿，输入框本身不重建，才能滑到新位置。
  const asked = useRef(0)
  useLayoutEffect(() => { asked.current++; setText(draft(c.id)); setPopup(null) }, [c.id])
  useEffect(() => { if (matchMedia('(pointer: fine)').matches && !store.modal && !store.create) box.current.focus({ preventScroll: true }) }, [c.id])

  useLayoutEffect(() => {
    const fill = e => { update(e.detail); box.current.focus() }
    window.addEventListener('kkbots:fill', fill)
    return () => window.removeEventListener('kkbots:fill', fill)
  }, [c.id])

  const update = value => {
    if (store.chat !== c.id) return
    setText(value)
    draft(c.id, value)
  }

  const choices = q => {
    const list = c.members.map(bot).filter(Boolean).map(b => ({ id: b.id, name: b.name, intro: b.intro }))
    if (list.length > 1) list.push({ id: 'all', name: '所有人', intro: '每个成员都回答' })
    return list.filter(x => x.name.toLowerCase().includes(q))
  }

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
    // 输入框复用时不能把旧的草稿、引用或附件交给切换后的收件人。
    if (c.id !== store.chat || store.view !== 'chat' || !box.current) return
    const value = box.current.value.trim()
    if (!value && !files.length || sending.current.has(c.id) || files.some(f => f.busy)) return
    hush()
    sending.current.add(c.id)
    store.launch = { rect: box.current.getBoundingClientRect(), text: value, at: performance.now() }
    animate(shell.current, [{ transform: 'scale(1)' }, { transform: 'scale(.985)' }, { transform: 'scale(1)' }], 420, ease.glide)
    update('')
    store.files[c.id] = []
    setPopup(null)
    window.dispatchEvent(new CustomEvent('kkbots:sent'))
    delete store.reply[c.id]
    const ok = await act('send', { chatId: c.id, text: value, files: files.map(f => f.id), id: reply?.id || '', detail: reply?.picked || '' })
    sending.current.delete(c.id)
    if (!ok) {
      // 等待结果时可能已经切走或又写了新消息。只恢复原会话，不覆盖新输入。
      const restored = [value, draft(c.id)].filter(Boolean).join('\n')
      draft(c.id, restored)
      if (c.id === store.chat) setText(restored)
      store.files[c.id] = [...files, ...pendingFiles(c.id)]
      if (reply && !store.reply[c.id]) store.reply[c.id] = reply
    }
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
    if (e.key === 'Escape' && reply && !ears.current) { e.preventDefault(); e.stopPropagation(); dropReply(c.id); return }
    if (e.key === 'Escape' && ears.current) { e.preventDefault(); e.stopPropagation(); ears.current.stop(); return }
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
      ${reply && html`<div class="replying"><${Icon} name="reply" size=${14}/><span><b>回复${reply.who}</b>${reply.text}</span><button class="tool" aria-label="不回复这条了" onClick=${() => dropReply(c.id)}><${Icon} name="close" size=${14}/></button></div>`}
      ${files.length > 0 && html`<${Tray} chat=${c.id}/>`}
      <button class="tool attach" data-tip="加图片或文件" aria-label="加图片或文件" onClick=${() => picker.current.click()}><${Icon} name="clip" size=${18}/></button>
      <input type="file" multiple hidden ref=${picker} aria-label="选择附件" onChange=${e => { addFiles(c.id, e.target.files); e.target.value = ''; box.current.focus() }}/>
      <div class="paper"><div class="ink" ref=${under} aria-hidden="true">${paint()}${'\u200b'}</div>
      <textarea ref=${box} rows="1" value=${text} aria-label="消息"
        placeholder=${mic ? mic.ready ? '在听，说吧…' : '正在打开麦克风…' : c.kind === 'group' ? `交给${lead || '大家'}，@ 找成员，/ 用技能` : `和${c.name}说点什么，/ 用技能`}
        onInput=${e => { if (ears.current) hush(); update(e.target.value); refresh(); noticeTyping(e.target) }} onKeyDown=${key} onPaste=${paste}
        onKeyUp=${e => (e.key === 'ArrowLeft' || e.key === 'ArrowRight') && refresh()}
        onClick=${refresh} onBlur=${() => { asked.current++; setPopup(null) }} onScroll=${e => { under.current.scrollTop = e.target.scrollTop }}></textarea></div>
      <${Presence} ms=${180}>${busy && ready && html`<button class="halt" title="全部停止（⌘.）" aria-label="停止" onClick=${() => act('stop', { chatId: c.id })}><i></i></button>`}</${Presence}>
      ${canListen() && html`<button class=${'tool mic' + (mic ? ' on' : '')} style=${mic ? `--level:${mic.level}` : ''} data-tip=${mic ? '不听了（Esc）' : store.voiceStat && !store.voiceStat.mic ? '语音输入（没找到麦克风）' : '说话'} aria-label=${mic ? '停止语音输入' : '语音输入'} aria-pressed=${!!mic} onMouseDown=${e => e.preventDefault()} onClick=${talk}><${Icon} name="mic" size=${18}/></button>`}
      <button class=${'go ' + mode} title=${mode === 'stop' ? '全部停止（⌘.）' : '发送（Enter）'} aria-label=${mode === 'stop' ? '停止' : '发送'}
        disabled=${mode === 'idle' || mode === 'send' && loading} onClick=${() => mode === 'stop' ? act('stop', { chatId: c.id }) : send()}>
        <${Icon} name="up"/><i></i>
      </button>
    </div>
  </div>`
}
