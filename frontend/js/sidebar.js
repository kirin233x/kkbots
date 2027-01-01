import { html, useState, useEffect } from '../vendor/preact-htm.js'
import { store, set, select, bot } from './store.js'
import { Icon } from './ui.js'
import { Avatar, Cluster, moodOf } from './shape.js'
import { Glide, Items, Presence } from './motion.js'
import { doing } from './status.js'

export function chatStatus(c) {
  const runs = store.state.runs.filter(r => r.chatId === c.id)
  return {
    working: runs.some(r => r.status === 'running'),
    pending: store.state.cards.filter(k => k.chatId === c.id).length,
    unread: c.lastSeq > c.readSeq,
  }
}

function Row({ c }) {
  const st = chatStatus(c)
  const current = store.view === 'chat' && store.chat === c.id
  const id = c.members[0]
  // 平时只有名字。名字全称、正在做什么放在悬停提示和读屏名称里。
  const run = store.state.runs.find(r => r.chatId === c.id && r.status === 'running')
  const now = run && (doing(run) || '在想')
  const about = st.pending ? `${st.pending} 件事等你` : now ? (c.kind === 'dm' ? now : `${bot(run.botId)?.name}：${now}`) : c.kind === 'dm' ? bot(id)?.intro : c.members.map(m => bot(m)?.name).filter(Boolean).join('、')
  return html`<button class=${'row' + (st.unread && !current ? ' unread' : '')} data-on=${current} aria-current=${current ? 'page' : undefined}
      title=${c.name + (about ? '\n' + about : '')} aria-label=${[c.name, st.pending && `${st.pending} 件事等你`, now && '正在干活', st.unread && !current && '有新消息'].filter(Boolean).join('，')}
      onClick=${() => { select(c.id); set({ sidebar: false }) }}>
    ${c.kind === 'dm' ? html`<${Avatar} id=${id} size=${26} mood=${moodOf(id)} live=${true}/>` : html`<${Cluster} ids=${c.members} size=${26} busy=${st.working}/>`}
    <span class="row-name">${c.name}</span>
    ${st.pending ? html`<span class="dot alert" title=${st.pending + ' 件事等你'}></span>` : st.unread && !current ? html`<span class="dot"></span>` : null}
  </button>`
}

function NewMenu() {
  const [open, setOpen] = useState(false)
  useEffect(() => {
    if (!open) return
    const close = () => setOpen(false)
    const key = e => { if (e.key === 'Escape') { e.preventDefault(); close() } }
    const t = setTimeout(() => window.addEventListener('click', close), 0)
    window.addEventListener('keydown', key, true)
    return () => { clearTimeout(t); window.removeEventListener('click', close); window.removeEventListener('keydown', key, true) }
  }, [open])
  return html`<div class="menu-wrap">
    <button class=${'tool' + (open ? ' turned' : '')} data-tip="新建" aria-label="新建" aria-expanded=${open} onClick=${() => setOpen(!open)}><${Icon} name="plus"/></button>
    <${Presence} ms=${160}>${open && html`<div class="menu" role="menu">
      <button role="menuitem" onClick=${() => set({ create: {} })}>新建 bot</button>
      <button role="menuitem" onClick=${() => set({ modal: { type: 'group' } })}>新建群聊</button>
    </div>`}</${Presence}>
  </div>`
}

export function Sidebar() {
  const { chats, cards } = store.state
  const groups = chats.filter(c => c.kind === 'group')
  const dms = chats.filter(c => c.kind === 'dm')
  // 没有事等你时，这一行不出现。
  const inbox = cards.length || store.view === 'inbox' ? [{ id: 'inbox' }] : []
  const row = c => html`<${Row} c=${c}/>`
  return html`<aside class=${'sidebar' + (store.sidebar ? ' open' : '')} inert=${(store.folded || store.panel && store.view === 'chat' && innerWidth > 760 && innerWidth <= 1040) && !store.sidebar}><div class="side-in">
    <div class="side-top">
      <button class="tool" data-tip="收起侧栏（⌘\\）" aria-label="收起侧栏" onClick=${() => set({ folded: true, sidebar: false })}><${Icon} name="side"/></button>
      <span class="spacer"></span>
      <button class="tool" data-tip="查找（⌘K）" aria-label="查找" onClick=${() => set({ modal: { type: 'switcher' } })}><${Icon} name="search"/></button>
      <${NewMenu}/>
    </div>
    <nav>
      <${Glide}/>
      <${Items} items=${inbox} render=${() => html`<button class="row inbox" data-on=${store.view === 'inbox'} onClick=${() => set({ view: 'inbox', sidebar: false, dir: -1 })}>
        <${Icon} name="inbox" size=${18}/><span class="row-name">等你处理</span>${cards.length ? html`<span class="needs">${cards.length}</span>` : null}
      </button>`}/>
      <${Items} items=${groups} render=${row}/>
      ${groups.length > 0 && dms.length > 0 && html`<div class="gap"></div>`}
      <${Items} items=${dms} render=${row}/>
    </nav>
    <div class="side-foot">
      <button onClick=${() => set({ modal: { type: 'common' } })}>通识</button>
      <button onClick=${() => set({ modal: { type: 'settings' } })}>设置</button>
      ${!store.online && html`<span class="offline">重连中…</span>`}
    </div>
  </div></aside>`
}
