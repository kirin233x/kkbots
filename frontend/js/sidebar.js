import { html, useState, useEffect } from '../vendor/preact-htm.js'
import { store, set, act, select, bot, fold, layout, topicsOf, waiting } from './store.js'
import { Icon, ask, confirm } from './ui.js'
import { openMenu } from './menu.js'
import { Avatar, Cluster, moodOf } from './shape.js'
import { Glide, Items, Presence } from './motion.js'
import { doing } from './status.js'

export function chatStatus(c) {
  const runs = store.state.runs.filter(r => r.chatId === c.id)
  return {
    working: runs.some(r => r.status === 'running'),
    pending: waiting().filter(k => k.chatId === c.id).length,
    unread: c.lastSeq > c.readSeq,
  }
}

// 会话上的菜单。
const fileInto = async (c, folder) => {
  if (!folder) {
    const label = await ask('新建文件夹', '文件夹叫什么')
    if (!label) return
    folder = (await act('saveFolder', { id: '', name: label })).id
    if (!folder) return
  }
  act('moveChat', { chatId: c.id, id: folder })
}

export const newTopic = async c => {
  const out = await act('newChat', { chatId: c.id })
  if (!out) return
  for (let i = 0; i < 40 && !store.state.chats.some(x => x.id === out.id); i++) await new Promise(r => setTimeout(r, 25))
  select(out.id)
  set({ sidebar: false })
}

export const renameTopic = async c => {
  const label = await ask('给话题改名', '话题叫什么', c.autoName ? '' : c.name)
  if (label) act('renameChat', { chatId: c.id, name: label })
}

export const removeTopic = async c => {
  if (!await confirm('删除话题', `删除「${c.name}」？里面的聊天记录和任务会一起删掉，${bot(c.members[0]) && c.kind === 'dm' ? '它的' : '成员的'}记忆不受影响。`, '删除', true)) return
  if (store.chat === c.id) select(c.parent)
  act('deleteChat', { chatId: c.id })
}

const rowMenu = c => c.parent ? [
  { text: '改名', run: () => renameTopic(c) },
  { text: '删除话题', danger: true, run: () => removeTopic(c) },
] : [
  { text: '开个新话题', run: () => newTopic(c) },
  { text: c.pinned ? '取消置顶' : '置顶', run: () => act('pinChat', { chatId: c.id, yes: !c.pinned }) },
  { text: '放进文件夹', items: [
    ...store.state.folders.map(f => ({ text: f.name, on: c.folder === f.id, run: () => fileInto(c, f.id) })),
    c.folder && { text: '拿出来', run: () => act('moveChat', { chatId: c.id, id: '' }) },
    { text: '新建文件夹…', run: () => fileInto(c) },
  ].filter(Boolean) },
  c.kind === 'dm' ? { text: '资料', run: () => set({ modal: { type: 'bot', id: c.members[0], tab: 'profile' } }) } : { text: '编辑群聊', run: () => set({ modal: { type: 'group', id: c.id } }) },
]

const DRAG = 'application/x-kkbots-chat'

function Row({ c }) {
  const st = chatStatus(c)
  const current = store.view === 'chat' && store.chat === c.id
  const id = c.members[0]
  const topic = !!c.parent
  // 平时只有名字。名字全称、正在做什么放在悬停提示和读屏名称里。
  const run = store.state.runs.find(r => r.chatId === c.id && r.status === 'running')
  const now = run && (doing(run) || '在想')
  const about = st.pending ? `${st.pending} 件事等你` : now ? (c.kind === 'dm' ? now : `${bot(run.botId)?.name}：${now}`) : topic ? '' : c.kind === 'dm' ? bot(id)?.intro : c.members.map(m => bot(m)?.name).filter(Boolean).join('、')
  return html`<div class=${'row-wrap' + (topic ? ' topic' : '')} onContextMenu=${e => openMenu(e, rowMenu(c))}>
    <button class=${'row' + (st.unread && !current ? ' unread' : '')} data-on=${current} aria-current=${current ? 'page' : undefined} draggable=${!topic}
      onDragStart=${e => { e.dataTransfer.setData(DRAG, c.id); e.dataTransfer.effectAllowed = 'move'; document.body.classList.add('filing') }} onDragEnd=${() => document.body.classList.remove('filing')}
      title=${c.name + (about ? '\n' + about : '')} aria-label=${[topic && '话题', c.name, st.pending && `${st.pending} 件事等你`, now && '正在干活', st.unread && !current && '有新消息'].filter(Boolean).join('，')}
      onClick=${() => { select(c.id); set({ sidebar: false }) }}>
      ${topic ? html`<span class=${'twig' + (now ? ' busy' : '')}></span>` : c.kind === 'dm' ? html`<${Avatar} id=${id} size=${26} mood=${moodOf(id, c.id)} live=${true}/>` : html`<${Cluster} ids=${c.members} size=${26} busy=${st.working}/>`}
      <span class="row-name">${c.name}</span>
      ${st.pending ? html`<span class="dot alert" title=${st.pending + ' 件事等你'}></span>` : st.unread && !current ? html`<span class="dot"></span>` : null}
    </button>
    <button class="tool row-more" aria-label=${`「${c.name}」的更多操作`} onClick=${e => openMenu(e, rowMenu(c))}><${Icon} name="more" size=${16}/></button>
  </div>`
}

const FEW = 4

// Branch 是一个会话和它的话题。话题多了只列最近几个，正开着的和有事的总在。
function Branch({ c }) {
  const [all, setAll] = useState(false)
  const list = topicsOf(c.id)
  const must = t => t.id === store.chat || chatStatus(t).pending || chatStatus(t).working || t.lastSeq > t.readSeq
  const shown = all ? list : list.filter((t, i) => i < FEW || must(t))
  return html`<${Row} c=${c}/>
    <${Items} items=${shown} render=${t => html`<${Row} c=${t}/>`}/>
    ${(list.length > shown.length || all && list.length > FEW) && html`<button class="row-rest" onClick=${() => setAll(!all)}>${all ? '收起' : `还有 ${list.length - shown.length} 个话题`}</button>`}`
}

// dropInto 让一块地方能接住拖来的会话。
const dropInto = folder => ({
  onDragOver: e => { if (e.dataTransfer.types.includes(DRAG)) { e.preventDefault(); e.stopPropagation(); e.currentTarget.classList.add('catching') } },
  onDragLeave: e => { if (!e.currentTarget.contains(e.relatedTarget)) e.currentTarget.classList.remove('catching') },
  onDrop: e => {
    const id = e.dataTransfer.getData(DRAG)
    if (!id) return
    e.preventDefault()
    e.stopPropagation()
    e.currentTarget.classList.remove('catching')
    if ((store.state.chats.find(c => c.id === id)?.folder || '') !== folder) act('moveChat', { chatId: id, id: folder })
  },
})

function Folder({ f, chats }) {
  const shut = !!store.shut[f.id]
  const inside = chats.flatMap(c => [c, ...topicsOf(c.id)])
  const need = inside.reduce((n, c) => n + chatStatus(c).pending, 0)
  const unread = inside.some(c => c.lastSeq > c.readSeq)
  const rename = async () => { const label = await ask('给文件夹改名', '文件夹叫什么', f.name); if (label) act('saveFolder', { id: f.id, name: label }) }
  const menu = [
    { text: '改名', run: rename },
    { text: '删除文件夹', danger: true, run: async () => { if (!chats.length || await confirm('删除文件夹', `删除「${f.name}」？里面的 ${chats.length} 个会话会拿出来，不会删掉。`, '删除', true)) act('deleteFolder', { id: f.id }) } },
  ]
  return html`<div class=${'folder' + (shut ? ' shut' : '')} ...${dropInto(f.id)}>
    <div class="row-wrap folder-head" onContextMenu=${e => openMenu(e, menu)}>
      <button class="row" aria-expanded=${!shut} onClick=${() => fold(f.id, !shut)}><${Icon} name="right" size=${13}/><span class="row-name">${f.name}</span>
        ${shut && (need ? html`<span class="needs">${need}</span>` : unread ? html`<span class="dot"></span>` : null)}</button>
      <button class="tool row-more" aria-label=${`文件夹「${f.name}」的更多操作`} onClick=${e => openMenu(e, menu)}><${Icon} name="more" size=${16}/></button>
    </div>
    ${!shut && (chats.length ? html`<div class="folder-in"><${Items} items=${chats} render=${c => html`<${Branch} c=${c}/>`}/></div>` : html`<p class="folder-empty">把会话拖到这里</p>`)}
  </div>`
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
      <button role="menuitem" onClick=${async () => { const label = await ask('新建文件夹', '文件夹叫什么'); if (label) act('saveFolder', { id: '', name: label }) }}>新建文件夹</button>
    </div>`}</${Presence}>
  </div>`
}

export function Sidebar() {
  const { cards } = store.state
  const { pinned, folders, groups, dms } = layout()
  // 没有事等你时，这一行不出现。
  const inbox = cards.length || store.view === 'inbox' ? [{ id: 'inbox' }] : []
  const row = c => html`<${Branch} c=${c}/>`
  return html`<aside class=${'sidebar' + (store.sidebar ? ' open' : '')} inert=${(store.folded || store.panel && store.view === 'chat' && innerWidth > 760 && innerWidth <= 1040) && !store.sidebar}><div class="side-in">
    <div class="side-top">
      <button class="tool" data-tip="收起侧栏（⌘\\）" aria-label="收起侧栏" onClick=${() => set({ folded: true, sidebar: false })}><${Icon} name="side"/></button>
      <span class="spacer"></span>
      <button class="tool" data-tip="查找（⌘K）" aria-label="查找" onClick=${() => set({ modal: { type: 'switcher' } })}><${Icon} name="search"/></button>
      <${NewMenu}/>
    </div>
    <nav ...${dropInto('')}>
      <${Glide}/>
      <${Items} items=${inbox} render=${() => html`<button class=${'row inbox' + (waiting().length ? '' : ' calm')} data-on=${store.view === 'inbox'} onClick=${() => set({ view: 'inbox', sidebar: false, dir: -1 })}>
        <${Icon} name="inbox" size=${18}/><span class="row-name">等你处理</span>${waiting().length ? html`<span class="needs">${waiting().length}</span>` : null}
      </button>`}/>
      ${pinned.length > 0 && html`<h5>置顶</h5>`}<${Items} items=${pinned} render=${row}/>
      ${folders.map(f => html`<${Folder} key=${f.id} f=${f} chats=${f.chats}/>`)}
      ${(pinned.length > 0 || folders.length > 0) && groups.length + dms.length > 0 && html`<div class="gap"></div>`}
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
