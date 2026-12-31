import { html, useState, useEffect } from '../vendor/preact-htm.js'
import { store, set, select, bot } from './store.js'
import { Icon, Avatar, time } from './ui.js'

export function chatStatus(c) {
  const runs = store.state.runs.filter(r => r.chatId === c.id)
  return {
    working: runs.some(r => r.status === 'running'),
    busyBots: new Set(runs.filter(r => r.status === 'running').map(r => r.botId)),
    pending: store.state.cards.filter(k => k.chatId === c.id).length,
    unread: c.lastSeq > c.readSeq,
  }
}

export function ChatAvatar({ c, size = 36, working }) {
  if (c.kind === 'dm') return html`<${Avatar} id=${c.members[0]} size=${size} working=${working}/>`
  const ids = c.members.filter(bot).slice(0, 3)
  return html`<div class=${'stack n' + ids.length} style=${`--s:${size}px`}>
    ${ids.map(id => html`<${Avatar} key=${id} id=${id} size=${ids.length > 1 ? size * 0.6 : size}/>`)}
  </div>`
}

function Row({ c }) {
  const st = chatStatus(c)
  const current = store.view === 'chat' && store.chat === c.id
  return html`<button class=${'row' + (current ? ' current' : '') + (st.unread && !current ? ' unread' : '')}
      onClick=${() => { select(c.id); set({ sidebar: false }) }}>
    <${ChatAvatar} c=${c} working=${st.working}/>
    <span class="row-main">
      <span class="row-top"><span class="row-name">${c.name}</span><span class="row-time">${c.lastSeq ? time(c.lastAt) : ''}</span></span>
      <span class="row-sub">
        <span class="row-preview">${st.working ? html`<span class="working-text">正在处理<span class="dots"><i>.</i><i>.</i><i>.</i></span></span>` : c.preview || (c.kind === 'dm' ? bot(c.members[0])?.intro : '还没有消息')}</span>
        ${st.pending ? html`<span class="badge">${st.pending}</span>` : st.unread && !current ? html`<span class="dot"></span>` : null}
      </span>
    </span>
  </button>`
}

export function Sidebar() {
  const [menu, setMenu] = useState(false)
  useEffect(() => {
    if (!menu) return
    const close = () => setMenu(false)
    setTimeout(() => window.addEventListener('click', close), 0)
    return () => window.removeEventListener('click', close)
  }, [menu])
  const { chats, cards } = store.state
  const groups = chats.filter(c => c.kind === 'group')
  const dms = chats.filter(c => c.kind === 'dm')
  return html`<aside class=${'sidebar' + (store.sidebar ? ' open' : '')}>
    <div class="brand">
      <span class="logo"><i></i><i></i><i></i></span><b>kkbots</b>
      <span class="spacer"></span>
      <button class="ghost" title="查找会话（⌘K）" aria-label="查找会话" onClick=${() => set({ modal: { type: 'switcher' } })}><${Icon} name="search"/></button>
      <div class="menu-wrap">
        <button class="ghost" title="新建" aria-label="新建" onClick=${() => setMenu(!menu)}><${Icon} name="plus"/></button>
        ${menu && html`<div class="menu">
          <button onClick=${() => set({ modal: { type: 'bot' } })}>新建 bot</button>
          <button onClick=${() => set({ modal: { type: 'group' } })}>新建群聊</button>
        </div>`}
      </div>
    </div>
    <nav>
      <button class=${'row inbox' + (store.view === 'inbox' ? ' current' : '')} onClick=${() => set({ view: 'inbox', sidebar: false })}>
        <span class="inbox-icon"><${Icon} name="inbox"/></span>
        <span class="row-main"><span class="row-name">需要你处理</span></span>
        ${cards.length ? html`<span class="badge">${cards.length}</span>` : null}
      </button>
      ${groups.length > 0 && html`<h3>群聊</h3>`}
      ${groups.map(c => html`<${Row} key=${c.id} c=${c}/>`)}
      ${dms.length > 0 && html`<h3>成员</h3>`}
      ${dms.map(c => html`<${Row} key=${c.id} c=${c}/>`)}
    </nav>
    <div class="side-foot">
      <button class="ghost" onClick=${() => set({ modal: { type: 'common' } })}><${Icon} name="book"/> 通识</button>
      <button class="ghost" onClick=${() => set({ modal: { type: 'settings' } })}><${Icon} name="gear"/> 设置</button>
      ${!store.online && html`<span class="offline">连接断开，重连中…</span>`}
    </div>
  </aside>`
}
