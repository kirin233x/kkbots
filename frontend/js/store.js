// 界面状态。所有数据以应用推来的为准，这里只缓存和记界面自己的选择。
import { useState, useEffect } from '../vendor/preact-htm.js'
import { call, connect } from './api.js'
import { checkBond } from './phone.js'

const saved = key => {
  try { return JSON.parse(localStorage.getItem('kkbots:' + key)) } catch { return null }
}
const save = (key, value) => localStorage.setItem('kkbots:' + key, JSON.stringify(value))

export const store = {
  display: { time: true, copy: true, process: true, ...saved('display') },
  ready: false,
  online: true,
  host: false,
  phone: false,          // 在手机应用里
  phones: false,         // 这台电脑能绑定手机
  home: true,            // 手机上停在首页
  voice: false,          // 桌面版带着语音助手
  state: null,
  messages: {}, // chatId -> 按 seq 排好的消息
  more: {},     // chatId -> 还有没有更早的
  catalogs: {},
  usage: null,            // 每个 bot 今天、近 7 天用掉的 token
  voiceStat: null,        // 桌面版语音输入在这台机器上的状态
  streams: {},  // runId -> 正在打的字
  chat: saved('chat'),
  panel: saved('panel'), // null | 'tasks' | 'info' | 'activity'（临时）
  view: 'chat',          // 'chat' | 'inbox'
  folded: saved('folded') || false, // 侧栏收起
  dir: 1,                // 上次切换会话是往下还是往上，决定进场方向
  create: null,          // 新建 bot 的全屏页
  launch: null,          // 刚发出的消息从输入框的哪里起飞
  flight: null,          // 新建的 bot 从哪里飞进会话
  modal: null,
  menu: null,            // 右键菜单 { x, y, items }
  shut: saved('shut') || {}, // 收起来的文件夹
  task: null,            // 任务面板里要展开的那个
  drafts: saved('drafts') || {},
  toasts: [],
  files: {},             // 会话 → 还没发出去的附件
  reply: {},             // 会话 → 正要回复的那条 { id, who, text }
  notes: saved('notes') || {}, // 任务 → 还没发出去的逐行批注
}

const listeners = new Set()
let scheduled = false
export function changed() {
  if (scheduled) return
  scheduled = true
  const run = () => { scheduled = false; listeners.forEach(f => f()) }
  // 页面在后台时 requestAnimationFrame 不跑。
  if (document.hidden) setTimeout(run, 0)
  else requestAnimationFrame(run)
}

export function useStore() {
  const [, set] = useState(0)
  useEffect(() => {
    const f = () => set(n => n + 1)
    listeners.add(f)
    f()
    return () => listeners.delete(f)
  }, [])
  return store
}

export function set(patch) {
  if (store.panel === 'activity' && 'chat' in patch && patch.chat !== store.chat && !('panel' in patch)) store.panel = null
  Object.assign(store, patch)
  if ('display' in patch) save('display', patch.display)
  if ('chat' in patch) save('chat', patch.chat)
  if ('panel' in patch) save('panel', patch.panel === 'activity' ? null : patch.panel)
  if ('folded' in patch) save('folded', patch.folded)
  // 会话和弹窗切换不能等下一帧，紧接着的输入可能还会进上一个会话。
  if ('chat' in patch || patch.modal || patch.create || patch.confirm || patch.menu) listeners.forEach(f => f())
  else changed()
}

export function toast(text, kind = 'error') {
  const id = Math.random()
  store.toasts = [...store.toasts, { id, text, kind }]
  changed()
  setTimeout(() => { store.toasts = store.toasts.filter(t => t.id !== id); changed() }, kind === 'error' ? 5000 : kind === 'info' ? 3600 : 2200)
}

// act 调用应用，失败时弹提示并返回 false。
export async function act(method, body) {
  try {
    const out = await call(method, body)
    return out ?? true
  } catch (e) {
    toast(e.message)
    return false
  }
}

export const bot = id => store.state?.bots.find(b => b.id === id)
export const chat = id => store.state?.chats.find(c => c.id === id)
export const backendName = id => store.state?.backends.find(b => b.id === id)?.name || id

// 后端 → 它报的模型目录。{ loading } | { models, problem } | { error }
export async function loadCatalog(id, fresh = false) {
  const old = store.catalogs[id]
  if (old?.loading || old?.models && !old.problem && !fresh) return
  store.catalogs[id] = { ...old, loading: true }
  changed()
  try { store.catalogs[id] = await call('catalog', { id, yes: fresh || !!old }) } catch (e) { store.catalogs[id] = { error: e.message } }
  changed()
}
export const name = id => id === 'user' ? store.state.settings.userName : id === 'system' ? '系统' : bot(id)?.name || '已删除的 bot'

function upsert(list, m) {
  const i = list.findIndex(x => x.id === m.id)
  if (i >= 0) {
    const next = list.slice()
    next[i] = m
    return next
  }
  return [...list, m].sort((a, b) => a.seq - b.seq)
}

export async function load(chatId) {
  if (!chatId) return
  const cleared = chat(chatId)?.clearedSeq
  const page = await act('messages', { chatId })
  if (cleared !== chat(chatId)?.clearedSeq) return
  if (!Array.isArray(page)) return
  let list = store.messages[chatId] || []
  // 断线后重拉的一页和缓存接不上时，丢掉旧的。
  if (list.length && page.length && page[0].seq > list[list.length - 1].seq) list = []
  page.forEach(m => { list = upsert(list, m) })
  store.messages[chatId] = list
  store.more[chatId] = store.more[chatId] === false ? false : page.length >= 60
  changed()
}

// catchUp 是手机上补消息：先补眼前的，再一个个把最近聊过的取好，点开就有，不会先空一下再跳。
let catching = 0
async function catchUp() {
  const me = ++catching
  await load(store.chat)
  const recent = [...store.state.chats].sort((a, b) => (b.lastAt || '').localeCompare(a.lastAt || '')).slice(0, 8)
  for (const c of recent) {
    if (me !== catching) return
    if (c.id !== store.chat && c.lastSeq) await load(c.id)
  }
}

export async function loadEarlier(chatId) {
  const list = store.messages[chatId]
  if (!list?.length) return
  const cleared = chat(chatId)?.clearedSeq
  const page = await act('messages', { chatId, before: list[0].seq })
  if (cleared !== chat(chatId)?.clearedSeq) return
  if (!Array.isArray(page)) return
  store.messages[chatId] = [...page.filter(m => !list.some(x => x.id === m.id)), ...store.messages[chatId]]
  store.more[chatId] = page.length >= 60
  changed()
}

export function markRead() {
  const c = chat(store.chat)
  if (c && store.view === 'chat' && !(store.phone && store.home) && !document.hidden && c.lastSeq > c.readSeq) call('read', { chatId: c.id }).catch(() => {})
}

export function setNotes(taskId, list) {
  if (list.length) store.notes[taskId] = list
  else delete store.notes[taskId]
  save('notes', store.notes)
  changed()
}

// jump 打开一个会话并滚到某条消息，亮一下。很早的消息要先把中间的补齐。
export async function jump(hit) {
  select(hit.chatId)
  const list = store.messages[hit.chatId]
  if (!list?.length || list[0].seq > hit.seq) {
    const cleared = chat(hit.chatId)?.clearedSeq
    const out = await act('since', { chatId: hit.chatId, before: hit.seq })
    if (cleared !== chat(hit.chatId)?.clearedSeq) return
    if (!Array.isArray(out)) return
    store.messages[hit.chatId] = out
    store.more[hit.chatId] = true
    changed()
  }
  for (let i = 0; i < 100; i++) {
    await new Promise(r => setTimeout(r, 50))
    const el = document.getElementById(hit.id)
    if (!el || store.chat !== hit.chatId) continue
    window.dispatchEvent(new CustomEvent('kkbots:jump'))
    el.scrollIntoView({ block: 'center' })
    el.dataset.found = '' // 不用 class：界面一刷新就会被盖掉
    setTimeout(() => delete el.dataset.found, 2000)
    return
  }
}

// 侧栏里从上到下的顺序。
export function layout() {
  const roots = store.state.chats.filter(c => !c.parent)
  const filed = id => store.state.folders.some(f => f.id === id)
  const pinned = roots.filter(c => c.pinned).sort((a, b) => a.pinned < b.pinned ? -1 : 1)
  const loose = roots.filter(c => !c.pinned && !filed(c.folder))
  return {
    pinned,
    folders: store.state.folders.map(f => ({ ...f, chats: roots.filter(c => !c.pinned && c.folder === f.id) })),
    groups: loose.filter(c => c.kind === 'group'),
    dms: loose.filter(c => c.kind === 'dm'),
  }
}

// topicsOf 是一个会话下面的话题，最近说过话的在前。
export const topicsOf = id => store.state.chats.filter(c => c.parent === id).sort((a, b) => a.lastAt < b.lastAt ? 1 : -1)

export const fold = (id, on) => { store.shut[id] = on; save('shut', store.shut); changed() }

export const ordered = () => { const l = layout(); return [...l.pinned, ...l.folders.flatMap(f => f.chats), ...l.groups, ...l.dms] }

// 等用户处理的。建议看不看都行，不算在数里。
export const waiting = () => store.state.cards.filter(k => k.kind !== 'idea')

// 说清是哪个聊天。话题要带上它属于谁。
export const chatName = c => c?.parent ? `${chat(c.parent)?.name} · ${c.name}` : c?.name

export function select(chatId) {
  const list = ordered().flatMap(c => [c, ...topicsOf(c.id)])
  const at = id => list.findIndex(c => c.id === id)
  const from = store.view === 'inbox' ? -1 : at(store.chat)
  set({ home: false, chat: chatId, view: 'chat', dir: at(chatId) >= from ? 1 : -1 })
  load(chatId).then(markRead)
}

// replyTo 准备回复一条消息。在那条里选中了文字，就只带选中的。
export function replyTo(m) {
  const el = document.getElementById(m.id), s = window.getSelection()
  const picked = s && !s.isCollapsed && el?.contains(s.anchorNode) && el.contains(s.focusNode) ? s.toString().trim() : ''
  const text = picked || m.text || [m.card?.title, m.card?.detail].filter(Boolean).join('\n') || m.files?.[0]?.name || ''
  store.reply[m.chatId] = { id: m.id, who: m.sender === 'user' ? '自己' : name(m.sender), text, picked }
  changed()
  document.querySelector('.composer textarea')?.focus({ preventScroll: true })
}

export const dropReply = chatId => { delete store.reply[chatId]; changed() }

export function draft(chatId, text) {
  if (text === undefined) return store.drafts[chatId] || ''
  if (text) store.drafts[chatId] = text
  else delete store.drafts[chatId]
  save('drafts', store.drafts)
}

function applyState(state) {
  for (const c of state.chats) {
    if (!c.clearedSeq || c.clearedSeq === chat(c.id)?.clearedSeq) continue
    if (store.messages[c.id]) store.messages[c.id] = store.messages[c.id].filter(m => m.seq > c.clearedSeq)
    delete store.more[c.id]
    delete store.reply[c.id]
  }
  store.state = state
  for (const id of Object.keys(store.notes)) if (!state.tasks.some(t => t.id === id && t.status !== 'done')) setNotes(id, [])
  const running = new Set(state.runs.filter(r => r.status === 'running').map(r => r.id))
  for (const id of Object.keys(store.streams)) if (!running.has(id)) delete store.streams[id]
  for (const id of Object.keys(store.messages)) if (!state.chats.some(c => c.id === id)) delete store.messages[id]
  if (!state.chats.some(c => c.id === store.chat)) {
    const first = state.chats.find(c => c.kind === 'group') || state.chats[0]
    if (store.panel === 'activity') store.panel = null
    store.chat = first?.id || null
    if (store.chat) load(store.chat)
  }
  applyTheme(store.phone ? 'system' : state.settings.theme) // 手机跟手机的系统走
  markRead()
}

function applyTheme(theme) {
  if (theme === 'dark' || theme === 'light') document.documentElement.dataset.theme = theme
  else delete document.documentElement.dataset.theme
}

function onEvent(e) {
  if (e.type === 'state') applyState(e.state)
  else if (e.type === 'message') {
    const list = store.messages[e.message.chatId]
    if (list) store.messages[e.message.chatId] = upsert(list, e.message)
  } else if (e.type === 'stream') store.streams[e.stream.runId] = e.stream
  else if (e.type === 'open') select(e.chatId)
  changed()
}

function sync(data) {
  store.host = data.host
  store.phone = data.phone
  store.phones = data.phones
  store.voice = data.voice
  applyState(data.state)
  store.streams = Object.fromEntries(data.streams.map(s => [s.runId, s]))
  store.ready = true
  if (store.phone) catchUp()
  else Object.keys(store.messages).forEach(load)
  if (store.chat && !store.messages[store.chat]) load(store.chat)
  if (data.host && /Mac/.test(navigator.platform)) document.body.classList.add('mac')
  changed()
}

export function start() {
  const go = () => connect(onEvent, sync, online => { set({ online }); if (!online) checkBond() }).then(() => {
    set({ lost: null })
    // 带着语音助手的话，先看一眼这台机器能不能用，话筒按钮上的提示要用。
    if (store.voice) call('voice').then(s => { if (s) { store.voiceStat = s; changed() } }).catch(() => {})
  }, e => { set({ lost: { retry: go }, online: false, ready: false, why: e.message }); checkBond() })
  go()
  document.addEventListener('visibilitychange', markRead)
  // 正用着电脑时告诉应用一声，做完的事就不再让手机响。
  let told = 0
  for (const type of ['pointermove', 'keydown', 'wheel']) addEventListener(type, () => {
    if (!store.phones || Date.now() - told < 20000) return
    told = Date.now()
    call('here').catch(() => {})
  }, { passive: true })
  window.addEventListener('focus', markRead)
}
