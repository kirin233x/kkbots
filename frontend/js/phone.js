// 手机应用里多出来的：首页、返回手势、断线提示、和系统打交道的几件事。
import { html, render, useState, useEffect, useRef } from '../vendor/preact-htm.js'
import { store, set, act, select, bot, chat, chatName, name, topicsOf, layout, waiting, toast, replyTo } from './store.js'
import { Icon, Modal, Segments, Toggle, confirm, time } from './ui.js'
import { Markdown } from './markdown.js'
import { brainText } from './brain.js'
import { Avatar, Cluster, moodOf } from './shape.js'
import { Items, Presence } from './motion.js'
import { doing, taskState } from './status.js'

// native 让手机系统做一件事：扫码、分享、打开链接、震一下。不在应用里时返回 false。
export function native(what, more = {}) {
  const text = JSON.stringify({ do: what, ...more })
  if (window.webkit?.messageHandlers?.kk) window.webkit.messageHandlers.kk.postMessage(text)
  else if (window.kkNative) window.kkNative.postMessage(text)
  else return false
  return true
}

const link = async (path, body) => {
  const res = await fetch('/link/' + path, body && { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(body) })
  return res.json()
}

// ---- 返回：首页、聊天、面板、弹窗一层层叠着，系统的返回手势退掉最上面那层 ----

const layers = [
  [() => !store.home, () => set({ home: true, view: 'chat' })],
  [() => !store.home && store.view === 'chat' && store.panel, () => set({ panel: null })],
  [() => store.modal || store.create, () => set({ modal: null, create: null })],
  [() => store.menu, () => set({ menu: null })],
  [() => store.confirm, () => { store.confirm?.resolve(false); set({ confirm: null }) }],
]
const depth = () => layers.filter(([on]) => on()).length
let going = false

export function layered() {
  if (!store.phone || !store.ready || going) return
  const want = depth(), have = history.state?.depth || 0
  if (want > have) for (let i = have + 1; i <= want; i++) history.pushState({ depth: i }, '')
  else if (want < have) { going = true; history.go(want - have) }
}

export function goBack() { history.back() }

// 启动那一下，界面库可能把同一个 effect 跑两遍，监听只能装一份。
let started = false
export function startPhone() {
  if (started) return
  started = true
  edgeSwipe()
  swipeReply()
  document.body.classList.add('phone')
  history.replaceState({ depth: 0 }, '', '/')
  addEventListener('popstate', e => {
    const to = e.state?.depth || 0
    if (going) { going = false; layered(); return }
    for (let n = depth(); n > to; n--) layers.filter(([on]) => on()).pop()?.[1]()
  })
}

// openChat 是点通知进来的。
export function openChat(id) {
  if (!id || !store.state?.chats.some(c => c.id === id)) return
  select(id)
  set({ home: false, modal: null, panel: null })
}
window.kkOpen = async id => {
  openChat(id)
  // 有事等他时，把那张卡片整个露出来。
  const card = waiting().filter(k => k.chatId === id).pop()
  for (let i = 0; card && i < 40; i++) {
    await new Promise(r => setTimeout(r, 100))
    const el = i > 5 && document.getElementById(card.id)
    if (el) return el.scrollIntoView({ block: 'center', behavior: 'smooth' })
  }
}

// 在一条消息上往左划，就是引用它。
function swipeReply() {
  let at = null, turn = null, hint = null
  const end = ok => {
    if (turn) { turn.style.transition = 'transform .28s var(--glide)'; turn.style.transform = ''; const t = turn; setTimeout(() => { t.style.transition = '' }, 300) }
    hint?.remove()
    const m = ok && turn && store.messages[store.chat]?.find(x => x.id === turn.id)
    at = turn = hint = null
    if (m) { native('buzz'); replyTo(m) }
  }
  addEventListener('touchstart', e => {
    const t = e.touches[0]
    turn = e.touches.length === 1 && !e.target.closest('pre, table, .card, .jobs') && e.target.closest('.turn[id]') || null
    at = turn && { x: t.clientX, y: t.clientY }
  }, { passive: true })
  addEventListener('touchmove', e => {
    if (!at) return
    const dx = e.touches[0].clientX - at.x, dy = e.touches[0].clientY - at.y
    if (Math.abs(dy) > 24 && dx > -40) return end(false)
    if (dx > -12) return
    turn.style.transform = `translateX(${Math.max(dx, -84) * .7}px)`
    if (dx < -64 && !hint) {
      hint = document.createElement('span')
      hint.className = 'pull'
      hint.style.top = Math.min(innerHeight - 120, Math.max(70, e.touches[0].clientY - 18)) + 'px'
      render(html`<${Icon} name="replyBubble" size=${18}/>`, hint)
      document.body.append(hint)
    } else if (dx > -56 && hint) { hint.remove(); hint = null }
  }, { passive: true })
  addEventListener('touchend', () => end(!!hint))
  addEventListener('touchcancel', () => end(false))
  // 手机没有鼠标：点一下消息，下面才露出时间、引用、复制这些；再点一下收起。
  addEventListener('click', e => {
    const old = document.querySelector('.turn[data-picked]')
    if (e.target.closest('.turn-tools')) return
    const on = !e.target.closest('button, a, input, .card, .jobs') && !String(getSelection()) && e.target.closest('.turn[id]')
    if (old) delete old.dataset.picked
    if (on && on !== old) on.dataset.picked = ''
  })
}

// ---- 首页 ----

const plain = s => (s || '').replace(/\s+/g, ' ')

function when(t) {
  if (!t || t.startsWith('0001')) return ''
  const d = new Date(t), now = new Date()
  if (d.toDateString() === now.toDateString()) return d.toTimeString().slice(0, 5)
  const days = Math.round((new Date(now.toDateString()) - new Date(d.toDateString())) / 864e5)
  return days === 1 ? '昨天' : days < 7 ? '周' + '日一二三四五六'[d.getDay()] : `${d.getMonth() + 1}/${d.getDate()}`
}

function Talk({ c }) {
  const need = waiting().filter(k => k.chatId === c.id).length
  const run = store.state.runs.find(r => r.chatId === c.id && r.status === 'running')
  const now = run && (doing(run) || '在想')
  const unread = c.lastSeq > c.readSeq
  return html`<button class=${'talk' + (c.parent ? ' topic' : '')} onClick=${() => openChat(c.id)}>
    ${c.parent ? html`<span class="twig-in"><${Icon} name="topic" size=${18}/></span>` : c.kind === 'dm' ? html`<${Avatar} id=${c.members[0]} size=${46} mood=${moodOf(c.members[0], c.id)} live=${true}/>` : html`<${Cluster} ids=${c.members} size=${46} busy=${!!run}/>`}
    <span class="talk-in"><span class="talk-top"><b>${c.name}</b><time>${when(c.lastAt)}</time></span>
      <span class="talk-more"><span class=${now ? 'now' : ''}>${now ? (c.kind === 'dm' ? now : `${name(run.botId)}：${now}`) : plain(c.preview) || (c.kind === 'dm' ? bot(c.members[0])?.intro : '还没说过话')}</span>
      ${need ? html`<i class="needs">${need}</i>` : unread ? html`<i class="dot"></i>` : null}</span></span>
  </button>`
}

export function Home() {
  const { pinned, folders, groups, dms } = layout()
  const needs = waiting()
  const busy = store.state.tasks.filter(t => taskState(t).key === 'doing' && !t.parentId)
  const all = list => list.flatMap(c => [c, ...topicsOf(c.id).slice(0, 3)])
  const rows = list => html`<${Items} items=${all(list)} render=${c => html`<${Talk} c=${c}/>`}/>`
  return html`<section class="home" inert=${!store.home}>
    <header class="home-top"><h1>kkbots</h1><span class="spacer"></span>
      <button class="tool" aria-label="查找" onClick=${() => set({ modal: { type: 'switcher' } })}><${Icon} name="search" size=${22}/></button>
      <button class="tool" aria-label="设置" onClick=${() => set({ modal: { type: 'phone' } })}><${Icon} name="gear" size=${22}/></button></header>
    <${Offline}/>
    <div class="home-list">
      <${Items} items=${needs.length ? [{ id: 'needs' }] : []} render=${() => html`<button class="need-you" onClick=${() => set({ view: 'inbox', home: false })}>
        <span class="need-faces">${[...new Set(needs.map(k => k.botId))].slice(0, 3).map(id => bot(id) && html`<${Avatar} key=${id} id=${id} size=${30} mood="wait" live=${true}/>`)}</span>
        <span><b>${needs.length < 2 ? '有件事等你' : `${needs.length} 件事等你`}</b><small>${needs.slice(-1)[0]?.title || '处理完了'}</small></span><${Icon} name="right" size=${16}/></button>`}/>
      ${busy.length > 0 && html`<h2>正在做</h2>`}
      <${Items} items=${busy} render=${t => html`<button class="doing-now" onClick=${() => { openChat(t.chatId); set({ panel: 'tasks', task: t.id }) }}>
        <${Avatar} id=${t.assignee} size=${30} mood="work" live=${true}/><span><b>${t.title}</b><small>${taskState(t).now || taskState(t).text}</small></span></button>`}/>
      ${(busy.length > 0 || needs.length > 0) && html`<h2>聊天</h2>`}
      ${rows([...pinned, ...groups, ...dms])}
      ${folders.filter(f => f.chats.length).map(f => html`<h2 key=${f.id}>${f.name}</h2>${rows(f.chats)}`)}
    </div>
  </section>`
}

// ---- 断线 ----

// checkBond 在断线时看看是不是电脑那边不要这台手机了。
export async function checkBond() {
  const s = await link('status').catch(() => null)
  if (s && s.paired === false) location.replace('/page/index.html?gone=1')
}

export function Offline() {
  const [busy, setBusy] = useState(false)
  const retry = async () => {
    setBusy(true)
    const out = await link('retry', {}).catch(() => null)
    setBusy(false)
    if (!out?.ok) toast('还是没连上。电脑要醒着，手机和它在同一个 Wi-Fi，或者都开着 Tailscale')
  }
  return html`<${Presence}>${store.phone && !store.online && html`<button class="offline-bar" role="status" disabled=${busy} onClick=${retry}><span class="spin"></span>${busy ? '正在找电脑…' : '没连上电脑，点一下重试'}</button>`}</${Presence}>`
}

// Lost 是一打开就没连上时的整页。
export function Lost({ retry }) {
  const [s, setS] = useState({})
  const [busy, setBusy] = useState(false)
  useEffect(() => { link('status').then(setS).catch(() => {}) }, [])
  const again = async () => { setBusy(true); await link('retry', {}).catch(() => {}); await retry(); setBusy(false) }
  return html`<section class="lost"><div class="lost-face"><i></i><i></i></div>
    <h1>没连上${s.name ? `「${s.name}」` : '电脑'}</h1>
    <p>它可能睡着了，或者和手机不在同一个网络。<br/>在外面时，两边都要开着 Tailscale。</p>
    ${s.seen > 0 && html`<p class="faint">上次连着是 ${time(s.seen)}</p>`}
    <button class="primary large" disabled=${busy} onClick=${again}>${busy ? '正在找…' : '再试一次'}</button>
    <button class="quiet" onClick=${async () => { await link('unpair', {}); location.replace('/') }}>换一台电脑</button></section>`
}

// ---- 成员 ----

// PhoneBot 是手机上看成员的窗口。只能看，改在电脑上。
export function PhoneBot({ id, tab: first, close }) {
  const b = bot(id)
  const [tab, setTab] = useState(first || 'profile')
  const [files, setFiles] = useState(null)
  const [skill, setSkill] = useState(null)
  useEffect(() => { act('botFiles', { id }).then(f => f && setFiles(f)) }, [id])
  const open = async s => { const out = await act('skill', { id, name: s.name }); if (out) setSkill({ name: s.name, text: out.text.replace(/^---[\s\S]*?\n---\n/, '') }) }
  const tabs = html`<${Segments} label="栏目" value=${tab} onChange=${t => { setTab(t); setSkill(null) }} options=${[['profile', '资料'], ['soul', '人格'], ['memory', '记忆'], ['skills', '技能']]}/>`
  const text = (t, none) => files === null ? html`<p class="blank">正在取…</p>` : t?.trim() ? html`<${Markdown} text=${t}/>` : html`<p class="blank">${none}</p>`
  const page = {
    profile: () => html`<div class="portrait"><${Avatar} id=${id} size=${84} mood=${moodOf(id)} live=${true}/><h3>${b.name}</h3><p>${b.intro}</p></div>
      <div class="rows"><div class="set"><span>后端</span><span class="muted">${brainText(b)}</span></div><div class="set"><span>工作目录<small class="path">${b.workdir}</small></span></div></div>`,
    soul: () => text(files?.soul, '还没写'),
    memory: () => text(files?.memory, '还没有记下什么'),
    skills: () => skill ? html`<button class="link back-to" onClick=${() => setSkill(null)}><${Icon} name="back" size=${15}/>${skill.name}</button><${Markdown} text=${skill.text}/>`
      : files?.skills?.length ? html`<div class="skills">${files.skills.map(s => html`<button class="skill" key=${s.name} onClick=${() => open(s)}><span><b>${s.name}</b><small>${s.summary || '没写什么时候用'}</small></span></button>`)}</div>` : text('', '还没有技能'),
  }
  return html`<${Modal} title=${b.name} head=${tabs} onClose=${close} size="wide"><div class="tab-page read" key=${tab + (skill?.name || '')}>${page[tab]()}</div><p class="faint">要改在电脑上。</p></${Modal}>`
}

// ---- 手机上的设置 ----

export function PhoneSettings({ close }) {
  const [s, setS] = useState(null)
  useEffect(() => { link('status').then(setS).catch(() => setS({})) }, [store.online])
  const leave = async () => {
    if (!await confirm('断开电脑', `这台手机不再连「${s.name}」，想用要重新扫码。电脑上的聊天和任务不受影响。`, '断开', true)) return
    await link('unpair', {})
    location.replace('/')
  }
  return html`<${Modal} title="设置" onClose=${close}>
    <div class="rows">
      <div class="set"><span>${s?.name || '电脑'}<small>${!store.online ? '没连上' : s?.home ? '已连接，走局域网' : '已连接，走 Tailscale'}</small></span><button class="quiet" disabled=${!s} onClick=${leave}>断开</button></div>
      ${[['time', '展示时间'], ['copy', '展示复制按钮'], ['process', '展示思考过程']].map(([key, label]) => html`<div class="set" key=${key}><span>${label}</span><${Toggle} label=${label} on=${store.display[key]} onChange=${v => set({ display: { ...store.display, [key]: v } })}/></div>`)}
      <button class="set as-row" onClick=${() => { if (!native('notices')) toast('在手机的系统设置里改') }}><span>通知<small>要你决定、做完了、出错了</small></span><${Icon} name="right" size=${16}/></button>
    </div>
    <p class="faint">点一下消息，能看时间、引用和复制；往左划也是引用。</p>
    <p class="faint">改 bot、工作目录、账号和授权，要在电脑上。</p>
  </${Modal}>`
}

// 从左边缘往右划回上一层。iPhone 系统自带，这里只管别的。
function edgeSwipe() {
  if (window.webkit?.messageHandlers?.kk) return
  let from = null
  addEventListener('touchstart', e => { from = e.touches.length === 1 && e.touches[0].clientX < 24 && depth() ? e.touches[0] : null }, { passive: true })
  addEventListener('touchend', e => {
    const t = e.changedTouches[0]
    if (from && t.clientX - from.clientX > 70 && Math.abs(t.clientY - from.clientY) < 60) goBack()
    from = null
  }, { passive: true })
}
