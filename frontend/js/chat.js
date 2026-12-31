import { html, useState, useEffect, useRef, useLayoutEffect, Component } from '../vendor/preact-htm.js'
import { store, set, act, bot, name, loadEarlier } from './store.js'
import { Icon, confirm, time } from './ui.js'
import { Markdown } from './markdown.js'
import { Card } from './cards.js'
import { Composer } from './composer.js'
import { chatStatus } from './sidebar.js'
import { Avatar, moodOf } from './shape.js'
import { Presence, Roll, animate, calm, ease } from './motion.js'
import { copy } from './api.js'
import { brainText, useCatalog } from './brain.js'

function Header({ c }) {
  const open = store.state.tasks.filter(t => t.chatId === c.id && t.status !== 'done').length
  const b = c.kind === 'dm' && bot(c.members[0])
  useCatalog(b?.backend, !!b?.model)
  const newTopic = async () => {
    if (await confirm('开始新话题', '成员会忘掉上面的对话重新开始。聊天记录和记忆都保留，正在做的事会停下。', '开始')) act('newTopic', { chatId: c.id })
  }
  const toggle = panel => set({ panel: store.panel === panel ? null : panel })
  return html`<header class="top">
    <${Unfold}/>
    <button class="title" title="详情" onClick=${() => toggle('info')}><${Roll} text=${c.name}/></button>
    ${b && html`<button class="brain-tag" title="换模型和思考强度" onClick=${() => set({ modal: { type: 'bot', id: b.id, tab: 'profile' } })}>${brainText(b, true)}</button>`}
    <span class="spacer"></span>
    <button class="tool" title="新话题：让成员忘掉上面的对话" aria-label="新话题" disabled=${!c.lastSeq} onClick=${newTopic}><${Icon} name="fresh"/></button>
    <button class="tool" title="任务" aria-label="任务" aria-pressed=${store.panel === 'tasks'} onClick=${() => toggle('tasks')}>
      <${Icon} name="tasks"/>${open ? html`<${Roll} cls="count" text=${String(open)}/>` : null}
    </button>
    <button class="tool" title="详情" aria-label="详情" aria-pressed=${store.panel === 'info'} onClick=${() => toggle('info')}><${Icon} name="info"/></button>
  </header>`
}

// Unfold 只在侧栏收起（或窗口很窄）时出现。
export const Unfold = () => html`<button class="tool unfold" title="打开侧栏（⌘\\）" aria-label="打开侧栏" onClick=${() => set(window.innerWidth <= 760 ? { sidebar: true, panel: null } : { folded: false })}><${Icon} name="side"/></button>`

function CopyButton({ text }) {
  const [ok, setOk] = useState(false)
  return html`<button onClick=${async () => { await copy(text); setOk(true); setTimeout(() => setOk(false), 1500) }}><${Roll} text=${ok ? '已复制' : '复制'}/></button>`
}

// Stream 把一批批到的字匀速放出来。写完以后换成普通文字。
function Stream({ text, live, names, fromStart }) {
  const [, tick] = useState(0)
  const shown = useRef(null)
  const raf = useRef(0)
  const [settled, setSettled] = useState(!live)
  if (shown.current === null) shown.current = live && fromStart ? 0 : text.length
  // 系统开了「减弱动态效果」时来多少显示多少。
  if (calm() || shown.current > text.length) shown.current = text.length
  const goal = useRef(text)
  goal.current = text
  useEffect(() => {
    if (raf.current || shown.current >= text.length) return
    let last = performance.now()
    let drawn = 0
    const step = now => {
      const dt = Math.min((now - last) / 1000, 0.1)
      last = now
      const gap = goal.current.length - shown.current
      shown.current = Math.min(goal.current.length, shown.current + Math.max(gap * 5, 36) * dt)
      // 长文不必每帧重排。
      if (now - drawn > (goal.current.length > 3000 ? 90 : 32) || shown.current >= goal.current.length) { drawn = now; tick(n => n + 1) }
      raf.current = shown.current < goal.current.length ? requestAnimationFrame(step) : 0
    }
    raf.current = requestAnimationFrame(step)
  })
  useEffect(() => () => cancelAnimationFrame(raf.current), [])
  const finished = !live && shown.current >= text.length
  useEffect(() => {
    if (!finished) { if (settled) setSettled(false); return }
    if (settled) return
    const t = setTimeout(() => setSettled(true), 600)
    return () => clearTimeout(t)
  }, [finished])
  if (!text) return null
  return settled && finished ? html`<${Markdown} text=${text} names=${names}/>`
    : html`<${Markdown} text=${mend(text.slice(0, Math.floor(shown.current)))} names=${names} fade=${text.length < 4000}/>`
}

// mend 补上写到一半的标记，免得星号和竖线一闪一闪。
export function mend(s) {
  if ((s.match(/^\s*```/gm) || []).length % 2) return s
  const cut = s.lastIndexOf('\n\n') + 1
  let tail = s.slice(cut)
  if (/^\s*\|/.test(tail) && (tail.match(/\n/g) || []).length < 3) return s.slice(0, cut)
  tail = tail.replace(/(^|\n)\s*([-*+]|\d+\.?|#{1,4}|>|`{1,2})$/, '$1')
  // 没写完的行内标记：刚开头就先藏着，写到一半就补上另一半。
  const close = (mark, rest) => {
    if ((rest.split(mark).length - 1) % 2 === 0) return
    tail = tail.endsWith(mark) ? tail.slice(0, -mark.length) : tail.trimEnd() + mark
  }
  close('`', tail)
  const prose = () => tail.replace(/`[^`]*`/g, '').replace(/(^|\n)\s*\*\s/g, '$1')
  if (/(^|[^*])\*$/.test(tail) && (prose().slice(0, -1).split('**').length - 1) % 2) tail = tail.slice(0, -1)
  close('**', prose())
  close('*', prose().replaceAll('**', ''))
  return s.slice(0, cut) + tail
}

// Turn 是一条消息。bot 正在写和写完之后是同一个节点，写完时不会闪。
class Turn extends Component {
  shouldComponentUpdate(next) {
    const p = this.props
    // 卡片和进行中的会读别的状态，照常刷新。
    return !!next.run || !!p.run || !!next.m?.card || next.m !== p.m || next.head !== p.head || next.look !== p.look
  }
  render(props) { return props.m?.kind === 'notice' ? html`<${Notice} ...${props}/>` : props.m?.sender === 'user' ? html`<${Mine} ...${props}/>` : html`<${Theirs} ...${props}/>` }
}

const Notice = ({ m, isNew }) => html`<div class=${'notice' + (isNew ? ' new' : '')} id=${m.id}>${m.text}</div>`

function Mine({ m, names, isNew }) {
  const el = useRef()
  // 从输入框里飞出来。
  useLayoutEffect(() => {
    const from = store.launch
    if (!isNew || !from || performance.now() - from.at > 1500 || from.text !== m.text) return
    store.launch = null
    const to = el.current.getBoundingClientRect()
    animate(el.current, [
      { transform: `translate(${from.rect.left - 15 - to.left}px, ${from.rect.top - 9 - to.top}px)`, backgroundColor: 'transparent' },
      { transform: 'none' },
    ], 640, ease.glide)
  }, [])
  return html`<div class=${'turn mine' + (isNew && !store.launch ? ' new' : '')} id=${m.id}>
    <div class="bubble" ref=${el}><${Markdown} text=${m.text} names=${names}/></div>
    <div class="turn-tools"><span>${time(m.created)}</span><${CopyButton} text=${m.text}/></div>
  </div>`
}

// 正在做什么，用人话说。调应用自己的命令时不露命令行。
const chores = { create_task: '在派活', update_task: '在更新任务', list_tasks: '在看任务', remember: '在记下来', forget: '在忘掉一条', propose_common: '在提一条通识', ask_user: '在想怎么问你' }
const plain = s => { const m = s?.match(/KKBOTS_BIN\S*\s+tool\s+(\w+)/); return m ? chores[m[1]] || '在想' : s }

function Theirs({ m, run, head, names, isNew }) {
  const id = run ? run.botId : m.sender
  const s = run && store.streams[run.id]
  const text = run ? (s?.text && !'[静默]'.startsWith(s.text.trim()) ? s.text : '') : m.text
  const task = run?.taskId && store.state.tasks.find(t => t.id === run.taskId)
  const asking = m?.card?.status === 'pending' && m.kind === 'permission'
  const mood = run ? moodOf(id, run.chatId) : asking ? 'wait' : 'idle'
  const blocked = mood === 'wait'
  const activity = blocked ? '等你点头' : plain(s?.activity || run?.activity) || '在想'
  // 授权卡片已经在上面说清楚了。
  if (blocked && run && !head && !text) return null
  return html`<div class=${'turn theirs' + (head ? ' head' : '') + (isNew ? ' new' : '') + (run ? ' live' : '')} id=${m?.id}>
    <div class="face">${head && html`<${Avatar} id=${id} size=${28} mood=${mood} live=${!!run || asking}/>`}</div>
    <div class="say">
      ${head && html`<div class="who"><b>${name(id)}</b>${!run && html`<time>${time(m.created)}</time>`}</div>`}
      ${m?.card ? html`<${Card} m=${m} inChat=${true}/>` : html`<${Stream} text=${text} live=${!!run} names=${names} fromStart=${isNew}/>`}
      ${run && !text && html`<div class=${'doing' + (blocked ? ' blocked' : '')}><${Roll} text=${activity}/></div>`}
      ${run ? html`<div class="turn-tools">
          <button onClick=${() => set({ modal: { type: 'log', runId: run.id, live: true } })}>过程</button>
          ${task && html`<button onClick=${() => act('stopTask', { id: task.id })}>停下</button>`}
        </div>`
        : !m.card && html`<div class="turn-tools"><${CopyButton} text=${m.text}/>
          ${m.runId && html`<button onClick=${() => set({ modal: { type: 'log', runId: m.runId } })}>过程</button>`}
          ${!head && html`<span>${time(m.created)}</span>`}</div>`}
    </div>
  </div>`
}

// Hero 是空会话的开场：成员站成一排看着你。
function Hero({ c }) {
  const first = useRef()
  const dm = c.kind === 'dm' && bot(c.members[0])
  const members = c.members.map(bot).filter(Boolean).slice(0, 6)
  useLayoutEffect(() => {
    // 刚建好的 bot：新建页里的大头像飞到这里，落定后换成这一个。
    const f = store.flight
    if (!f || f.botId !== dm?.id) return
    store.flight = null
    const me = first.current.firstElementChild
    const big = document.querySelector('.create .big')
    if (!big || calm() || performance.now() - f.at > 4000) return
    const a = big.getBoundingClientRect(), b = me.getBoundingClientRect()
    // 整页也在进场，扣掉它此刻的偏移。
    const page = me.closest('.page')
    const drift = page.getBoundingClientRect().top - page.parentNode.getBoundingClientRect().top
    const land = big.animate([{ transform: 'none' }, { transform: `translate(${b.left + b.width / 2 - a.left - a.width / 2}px, ${b.top - drift + b.height / 2 - a.top - a.height / 2}px) scale(${b.width / a.width})` }], { duration: 700, easing: ease.spring, fill: 'forwards' })
    me.style.visibility = 'hidden'
    land.onfinish = () => { me.style.visibility = ''; big.style.visibility = 'hidden' }
  }, [])
  return html`<div class="hero">
    <div class="cast" ref=${first}>${members.map((b, i) => html`<${Avatar} key=${b.id} id=${b.id} size=${dm ? 72 : 52} mood=${moodOf(b.id)} live=${true} watch=${true}/>`)}</div>
    <h1>${dm ? `我是${dm.name}` : '交给大家'}</h1>
    <p>${dm ? dm.intro || '说说看，要做什么？' : '说一句话就行。分工做完，等你点头。'}</p>
  </div>`
}

function Ideas({ c }) {
  const dm = c.kind === 'dm'
  const second = c.members.map(name)[1]
  const list = dm ? ['介绍一下你能做什么', '记住：我喜欢先看结论'] : ['分工做一个功能', second && `@${second} 看看工作目录里有什么`, '@所有人 介绍一下自己'].filter(Boolean)
  return html`<div class="ideas">${list.map(t => html`<button onClick=${() => window.dispatchEvent(new CustomEvent('kkbots:fill', { detail: t }))}>${t}</button>`)}</div>`
}

function Messages({ c }) {
  const list = store.messages[c.id]
  const box = useRef()
  const column = useRef()
  const stick = useRef(true)
  const before = useRef(null)
  const known = useRef(null)
  const [below, setBelow] = useState(false)
  const runs = store.state.runs.filter(r => r.chatId === c.id)
  const running = runs.filter(r => r.status === 'running')
  const queued = runs.filter(r => r.status === 'queued')
  const names = [...c.members.map(name), '所有人']
  // 成员改名、换样子时消息要跟着重画。
  const look = store.state.bots.map(b => [b.id, b.name, b.color, b.avatar].join()).join() + names.join()

  // 打开会话时已经有的消息不播进场。
  if (!known.current && list) known.current = new Set([...list.map(m => m.id), ...running.map(r => r.id), ...list.map(m => m.runId)])

  // 跟着新内容平滑往下，用户自己往上翻就松开。
  const chase = useRef(0)
  const follow = () => {
    if (chase.current || !stick.current) return
    const step = () => {
      const el = box.current
      chase.current = 0
      if (!el || !stick.current) return
      const gap = el.scrollHeight - el.clientHeight - el.scrollTop
      if (gap < 1) return
      el.scrollTop += calm() ? gap : Math.max(1, gap * 0.16)
      chase.current = requestAnimationFrame(step)
    }
    chase.current = requestAnimationFrame(step)
  }
  const loaded = !!list
  useLayoutEffect(() => { box.current.scrollTop = box.current.scrollHeight }, [loaded])
  useEffect(() => {
    const ro = new ResizeObserver(follow)
    ro.observe(column.current)
    ro.observe(box.current)
    const sent = () => { stick.current = true; follow() }
    window.addEventListener('kkbots:sent', sent)
    return () => { ro.disconnect(); cancelAnimationFrame(chase.current); window.removeEventListener('kkbots:sent', sent) }
  }, [])
  useLayoutEffect(() => {
    // 加载更早的消息后保持原来看到的位置。
    if (before.current === null || before.current.n === list.length) return
    box.current.scrollTop = box.current.scrollHeight - before.current.from
    before.current = null
  })
  const top = useRef(0)
  const scroll = () => {
    const el = box.current
    const gap = el.scrollHeight - el.scrollTop - el.clientHeight
    if (gap < 40) stick.current = true
    else if (el.scrollTop < top.current - 1) stick.current = false
    top.current = el.scrollTop
    setBelow(!stick.current && gap > 200)
  }
  const earlier = async () => {
    stick.current = false
    before.current = { from: box.current.scrollHeight - box.current.scrollTop, n: list.length }
    const had = new Set(list.map(m => m.id))
    await loadEarlier(c.id)
    store.messages[c.id].forEach(m => { if (!had.has(m.id)) known.current.add(m.id) })
  }

  let prev = null
  const rows = []
  const heads = (sender, taskId, created, runId) => !(prev?.sender === sender && prev.runId && prev.runId === runId) && (!prev || prev.sender !== sender || prev.kind === 'notice' || (prev.taskId || '') !== (taskId || '') && !prev.card || new Date(created) - new Date(prev.created) > 5 * 60e3)
  const spoken = new Set()
  for (const m of list || []) {
    const day = new Date(m.created).toDateString()
    if (prev && new Date(prev.created).toDateString() !== day) { rows.push(html`<div class="day" key=${day}>${dayLabel(m.created)}</div>`); prev = null }
    // 正在写的那一行写完后沿用同一个 key。
    const key = m.kind === 'text' && m.runId && !spoken.has(m.runId) ? 'r:' + m.runId : m.id
    if (key !== m.id) spoken.add(m.runId)
    rows.push(html`<${Turn} key=${key} m=${m} head=${heads(m.sender, m.taskId, m.created, m.runId)} names=${names} look=${look} isNew=${known.current && !known.current.has(m.id)}/>`)
    prev = m
  }
  for (const r of running) {
    if (spoken.has(r.id)) continue
    rows.push(html`<${Turn} key=${'r:' + r.id} run=${r} head=${heads(r.botId, r.taskId, Date.now())} names=${names} look=${look} isNew=${known.current && !known.current.has(r.id)}/>`)
    prev = { sender: r.botId, taskId: r.taskId, created: Date.now() }
  }

  return html`<div class="scroller">
    <div class="messages" ref=${box} onScroll=${scroll} onWheel=${e => { if (e.deltaY < 0) stick.current = false }}>
      <div class="column" ref=${column}>
        ${store.more[c.id] && html`<button class="earlier" onClick=${earlier}>更早的消息</button>`}
        ${rows}
        <${Presence}>${queued.length > 0 && html`<div class="queue">${queued.map(r => html`<${Avatar} key=${r.id} id=${r.botId} size=${20} mood="sleep"/>`)}
          <span>${[...new Set(queued.map(r => name(r.botId)))].join('、')}在排队</span></div>`}</${Presence}>
      </div>
    </div>
    <${Presence}>${below && html`<button class="to-bottom" aria-label="回到最新" title="回到最新" onClick=${() => { stick.current = true; follow() }}><${Icon} name="down" size=${16}/></button>`}</${Presence}>
  </div>`
}

function dayLabel(t) {
  const d = new Date(t)
  const today = new Date()
  if (d.toDateString() === today.toDateString()) return '今天'
  today.setDate(today.getDate() - 1)
  if (d.toDateString() === today.toDateString()) return '昨天'
  return `${d.getFullYear()} 年 ${d.getMonth() + 1} 月 ${d.getDate()} 日`
}

export function Chat({ c }) {
  const busy = chatStatus(c).working || store.state.runs.some(r => r.chatId === c.id && r.status === 'queued')
  // 空会话里输入框在中间，说了第一句话就滑到底部。
  const fresh = !c.lastSeq && !store.messages[c.id]?.length
  return html`<section class=${'chat' + (fresh ? ' fresh' : '')}>
    <${Header} c=${c}/>
    <div class="stage">
      <div class=${'page ' + (store.dir < 0 ? 'from-top' : 'from-bottom')} key=${c.id}>
        <${Messages} c=${c}/>
        <${Presence}>${fresh && html`<${Hero} c=${c}/>`}</${Presence}>
      </div>
    </div>
    <${Composer} c=${c} busy=${busy}/>
    <div class="under"><${Presence}>${fresh && html`<${Ideas} key=${c.id} c=${c}/>`}</${Presence}></div>
  </section>`
}
