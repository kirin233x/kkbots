import { html, useState, useEffect, useRef, useLayoutEffect, Component } from '../vendor/preact-htm.js'
import { store, set, act, bot, chat, name, jump, loadEarlier, replyTo, select, draft } from './store.js'
import { Icon, time, CopyButton } from './ui.js'
import { Markdown, mentions } from './markdown.js'
import { Card } from './cards.js'
import { Composer } from './composer.js'
import { chatStatus, newTopic, renameTopic } from './sidebar.js'
import { Avatar, moodOf } from './shape.js'
import { Presence, Roll, animate, calm, ease } from './motion.js'
import { brainText, useCatalog } from './brain.js'
import { Files, addFiles } from './files.js'
import { QuotaTag } from './accounts.js'
import { ActivityButton } from './activity-view.js'
import { goBack } from './phone.js'
import { openMenu } from './menu.js'
import { StateTag, dispatchOf, doing, taskState } from './status.js'

function Header({ c }) {
  const open = store.state.tasks.filter(t => t.chatId === c.id && !['done', 'dropped'].includes(taskState(t).key)).length
  const b = c.kind === 'dm' && bot(c.members[0])
  useCatalog(b?.backend, !!b?.model)
  const root = c.parent && chat(c.parent)
  const toggle = panel => set({ panel: store.panel === panel ? null : panel })
  if (store.phone) return html`<${PhoneTop} c=${c} root=${root} open=${open}/>`
  return html`<header class="top">
    <${Unfold}/>
    ${root ? html`<button class="title from" title=${'回到' + root.name} onClick=${() => select(root.id)}>${root.name}</button><span class="slash">/</span><button class="title" title=${c.name + '\n点一下改名'} onClick=${() => renameTopic(c)}><${Roll} text=${c.name}/></button>`
      : html`<button class="title" title="详情" onClick=${() => toggle('info')}><${Roll} text=${c.name}/></button>`}
    ${c.kind === 'group' && html`<${ActivityButton} c=${c}/>`}
    ${b && html`<button class="brain-tag" title="换模型和思考强度" onClick=${() => set({ modal: { type: 'bot', id: b.id, tab: 'profile' } })}>${brainText(b, true)}</button>`}
    <span class="spacer"></span>
    <${QuotaTag} ids=${c.members}/>
    <${Trust} c=${c}/>
    <button class="tool" data-tip="开个新话题，这里的聊天留着" aria-label="新话题" disabled=${!c.lastSeq} onClick=${() => newTopic(c)}><${Icon} name="topic"/></button>
    <button class="tool" data-tip="任务" aria-label="任务" aria-pressed=${store.panel === 'tasks'} onClick=${() => toggle('tasks')}>
      <${Icon} name="tasks"/>${open ? html`<${Roll} cls="count" text=${String(open)}/>` : null}
    </button>
    <button class="tool" data-tip="详情" aria-label="详情" aria-pressed=${store.panel === 'info'} onClick=${() => toggle('info')}><${Icon} name="info"/></button>
  </header>`
}

// PhoneTop 是手机上的顶栏：名字下面一行说谁在忙，少用的收进菜单，名字才放得下。
function PhoneTop({ c, root, open }) {
  const trusted = store.state.trusts?.[c.id]
  const b = c.kind === 'dm' && bot(c.members[0])
  const run = b && store.state.runs.find(r => r.chatId === c.id && r.status === 'running')
  const more = [
    { text: trusted ? '收回放手' : '放手：不问我，做完再汇总', run: () => act('setTrust', { chatId: c.id, yes: !trusted }) },
    c.lastSeq > 0 && { text: '开个新话题', run: () => newTopic(c) },
    c.parent && { text: '给话题改名', run: () => renameTopic(c) },
    c.kind === 'group' && { text: '工作动态', run: () => set({ panel: 'activity' }) },
    { text: '详情', run: () => set({ panel: 'info' }) },
  ]
  return html`<header class="top phone-top">
    <${Unfold}/>
    <div class="phone-title">
      <button class="title" onClick=${() => set({ panel: 'info' })}><span>${c.name}</span>${trusted && html`<${Icon} name="moon" size=${14}/>`}</button>
      <div class="phone-sub">${c.kind === 'group' && html`<${ActivityButton} c=${c}/>`}
        <span class=${run ? 'now' : ''}>${trusted ? '放手中' : run ? doing(run) || '在想' : root ? root.name + '的话题' : b ? brainText(b, true) : c.members.map(name).join('、')}</span></div>
    </div>
    <button class="tool" aria-label="任务" onClick=${() => set({ panel: 'tasks' })}><${Icon} name="tasks" size=${21}/>${open ? html`<i class="badge">${open}</i>` : null}</button>
    <button class="tool" aria-label="更多" onClick=${e => openMenu(e, more)}><${Icon} name="more" size=${21}/></button>
  </header>`
}

// Trust 是放手的开关。开着时说清楚现在是什么状态，点一下收回。
function Trust({ c }) {
  const on = store.state.trusts?.[c.id]
  return on ? html`<button class="trusting" aria-pressed="true" title="不问你、不用验收，做完直接合进来，都能退回。点一下收回" onClick=${() => act('setTrust', { chatId: c.id, yes: false })}><${Icon} name="moon" size=${14}/>放手中<span>收回</span></button>`
    : html`<button class="tool" data-tip="放手：不问你，做完直接合进来，给你一份汇总" aria-label="放手" aria-pressed="false" onClick=${() => act('setTrust', { chatId: c.id, yes: true })}><${Icon} name="moon"/></button>`
}

// Unfold 只在侧栏收起（或窗口很窄）时出现。
export const Unfold = () => store.phone ? html`<button class="tool unfold" aria-label="返回" onClick=${goBack}><${Icon} name="back" size=${22}/></button>` : html`<button class="tool unfold" data-tip="打开侧栏（⌘\\）" aria-label="打开侧栏" onClick=${() => set(innerWidth <= 760 ? { sidebar: true, panel: null } : store.folded ? { folded: false } : { panel: null })}><${Icon} name="side"/></button>`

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
  if ((s.match(/^\s*```/gm) || []).length % 2) return s.replace(/\n\s*`{1,2}$/, '')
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
    // 卡片和正在写的会读别的状态，照常刷新。
    return next.m.live || !!next.m.card || next.m !== p.m || next.head !== p.head || next.look !== p.look || next.last !== p.last || next.quote !== p.quote
  }
  render(props) { return props.m.kind === 'notice' ? html`<${Notice} ...${props}/>` : props.m.sender === 'user' ? html`<${Mine} ...${props}/>` : html`<${Theirs} ...${props}/>` }
}

const Notice = ({ m, isNew }) => html`<div class=${'notice' + (isNew ? ' new' : '')} id=${m.id}>${m.text}</div>`

function Mine({ m, names, isNew }) {
  const filesOnly = !m.text && m.files?.length > 0
  const el = useRef()
  // 从输入框里飞出来。
  useLayoutEffect(() => {
    const from = store.launch
    if (!isNew || !from || performance.now() - from.at > 1500 || from.text !== m.text) return
    store.launch = null
    if (!el.current) return
    const to = el.current.getBoundingClientRect()
    animate(el.current, [
      { transform: `translate(${from.rect.left - 15 - to.left}px, ${from.rect.top - 9 - to.top}px)`, backgroundColor: 'transparent' },
      { transform: 'none' },
    ], 640, ease.glide)
  }, [])
  return html`<div class=${'turn mine' + (isNew && !store.launch ? ' new' : '')} id=${m.id}>
    ${m.quote && html`<button class="quote" title=${m.quote} aria-label=${`回复的是：${m.quote}。跳到那条`} onClick=${() => { const x = store.messages[m.chatId]?.find(y => y.id === m.replyTo); if (x) jump(x) }}><span>${m.quote}</span></button>`}
    <${Files} list=${m.files}/>
    ${!filesOnly && html`<div class="bubble" ref=${el}><${Markdown} text=${m.text} names=${names}/></div>`}
    <${MessageTools} m=${m}/>
  </div>`
}

// 所有消息共用一个时钟，避免长会话为每条消息启动定时器。
const clocks = new Set()
let minuteTimer
function MessageTime({ created }) {
  const [, refresh] = useState(0)
  useEffect(() => {
    clocks.add(refresh)
    if (clocks.size === 1) minuteTimer = setInterval(() => clocks.forEach(fn => fn(Date.now())), 60000)
    return () => { clocks.delete(refresh); if (!clocks.size) clearInterval(minuteTimer) }
  }, [])
  const minutes = Math.floor((Date.now() - new Date(created)) / 60000)
  const label = minutes < 1 ? '刚刚' : minutes < 60 ? minutes + ' 分钟前' : minutes < 1440 ? Math.floor(minutes / 60) + ' 小时前' : time(created)
  return html`<time dateTime=${created} title=${new Date(created).toLocaleString()}>${label}</time>`
}

function MessageTools({ m, last }) {
  if (m.live) return null
  const mine = m.sender === 'user'
  const fill = () => {
    const previous = draft(m.chatId)
    const detail = previous ? previous + '\n' + m.text : m.text
    window.dispatchEvent(new CustomEvent('kkbots:fill', { detail }))
  }
  return html`<div class="turn-tools" role="group" aria-label="消息操作">
    ${store.display.time && html`<${MessageTime} created=${m.created}/>`}
    ${last && !m.card && m.runId && html`<${LogButton} runId=${m.runId}/>`}
    <button class="reply-to" aria-label="引用" data-tip="引用" onMouseDown=${e => e.preventDefault()} onClick=${() => replyTo(m)}><${Icon} name="replyBubble" size=${17}/></button>
    ${mine && m.text && html`<button class="edit-message" aria-label="填回输入框重新编辑" data-tip="填回输入框重新编辑" onClick=${fill}><${Icon} name="pencil" size=${16}/></button>`}
    ${m.text && (mine || (last && !m.card)) && html`<${CopyButton} text=${m.text} label=${mine ? '复制消息' : '复制回复'}/>`}
  </div>`
}

// Dispatch 是分工单：把连着派出去的几件事合成一张，状态跟着任务实时变。点一行去看那件事。
function Dispatch({ items, head, isNew, chatId }) {
  const creator = items[0].creator
  const timer = items[0].by === '定时'
  const mine = creator === 'user' || !creator && items[0].by === store.state.settings.userName
  const states = items.map(x => x.task && taskState(x.task))
  const count = tone => states.filter(s => s?.tone === tone).length
  const total = items.length
  const active = states.filter(Boolean)
  const stopped = active.filter(s => s.text === '已停止').length
  const sum = count('ask') ? ['ask', `${count('ask')} 件等你`]
    : count('run') ? ['run', `${count('run')} 件进行中 · 完成 ${count('ok')}/${active.length}`]
    : !active.length ? ['', '已删除']
    : count('ok') === active.length ? ['ok', '都完成了']
    : active.every(s => s.key === 'done' || s.key === 'dropped') ? ['', '都处理完了']
    : stopped ? ['', `${stopped} 件已停止`]
    : ['', `完成 ${count('ok')}/${active.length}`]
  return html`<div class=${'turn theirs sheet-turn' + (head ? ' head' : '') + (isNew ? ' new' : '')}>
    <div class="face">${head && !mine && bot(creator) && html`<${Avatar} id=${creator} size=${28} mood=${moodOf(creator, chatId)} live=${true}/>`}</div>
    <div class="say">
      ${head && !mine && html`<div class="who"><b>${bot(creator)?.name || items[0].by}</b></div>`}
      <section class="jobs" aria-label="分工">
        <header><span>${timer ? '定时任务到点了' : `${mine ? '你' : ''}分派了 ${total} 个任务`}</span><span class=${'state ' + sum[0]}><${Roll} text=${sum[1]}/></span></header>
        ${items.map((x, i) => {
          const t = x.task, s = states[i], id = t?.assignee
          return html`<button class="job" key=${x.num} disabled=${!t} title=${t ? `#${x.num} ${x.title}` : '这个任务已经删了'} onClick=${() => set({ panel: 'tasks', task: t.id })}>
            <${Avatar} id=${id} size=${22} mood=${!t ? 'idle' : s.busy ? 'work' : s.text === '排队中' ? 'sleep' : s.key === 'waiting' ? 'wait' : 'idle'} live=${true}/>
            <b>${bot(id)?.name || x.who}</b><span class="job-title">${x.title}</span>
            ${s ? html`<${StateTag} s=${s} now=${true}/>` : html`<span class="state">已删除</span>`}
          </button>`
        })}
      </section>
    </div>
  </div>`
}

function LogButton({ runId, live = false }) {
  if (!store.display.process) return null
  return html`<button type="button" class="log-icon" aria-label="查看执行过程" data-tip="查看执行过程"
    onClick=${() => set({ modal: { type: 'log', runId, live } })}><${Icon} name="steps" size=${16}/></button>`
}

// Quote 是晚到的回答上面那行原话，点了跳过去。
const Quote = ({ m }) => html`<button class="quote" title=${m.text} aria-label=${`回复：${m.text}。跳到这条`} onClick=${() => jump(m)}><span>${m.text || m.files?.[0]?.name}</span></button>`

// last 是这一轮最后一段话，复制和看过程的按钮只放在它下面。
function Theirs({ m, head, names, isNew, near, last, quote }) {
  const s = m.live && store.streams[m.runId]
  const text = s?.msgId === m.id ? s.text : m.text
  const asking = m.card?.status === 'pending' && m.kind === 'permission'
  return html`<div class=${'turn theirs' + (head ? ' head' : '') + (isNew ? ' new' : '') + (m.live ? ' live' : '')} id=${m.id} aria-busy=${!!m.live}>
    <div class="face">${head && html`<${Avatar} id=${m.sender} size=${28} mood=${asking ? 'wait' : m.live ? moodOf(m.sender, m.chatId) : 'idle'} live=${!!m.live || asking}/>`}</div>
    <div class="say">
      ${head && html`<div class="who"><b>${name(m.sender)}</b></div>`}
      ${quote && html`<${Quote} m=${quote}/>`}
      ${m.card ? html`<${Card} m=${m} inChat=${true} near=${near}/>` : html`<${Stream} text=${text} live=${!!m.live} names=${names} fromStart=${isNew}/>`}
      ${m.files && html`<${Files} list=${m.files}/>`}
      <${MessageTools} m=${m} last=${last}/>
    </div>
  </div>`
}

// 私聊在底部显示具体操作。群聊统一在顶部和工作动态里展示。
function Busy({ c, runs }) {
  const by = new Map()
  for (const r of runs) {
    by.set(r.botId, [...by.get(r.botId) || [], r])
  }
  const list = [...by].map(([id, mine]) => {
    // 抽空回话的时候先显示在看消息，回完了再显示手上的活。
    const side = mine.find(r => r.kind === 'aside')
    const run = side || mine.find(r => r.status === 'running') || mine[0]
    const s = store.streams[run.id]
    const more = !side && run.status === 'running' && !run.taskId && mine.some(r => r !== run && !r.taskId)
    if (s?.msgId && !s.activity && !more) return null // 正在聊天里说话，看得见
    const mood = moodOf(id, c.id)
    const now = doing(run)
    const task = run.taskId && store.state.tasks.find(t => t.id === run.taskId)
    const text = mood === 'wait' ? '等你点头'
      : side ? '在看你的消息' : run.status !== 'running' ? '排队中'
      : more ? (mine.some(r => r.asks && r.kind === 'chat') ? '做完手上这一步，就加上你刚说的' : '新消息收到了，做完这一步就看')
      : now || (run.greet && !spoke(c.id, run.id) ? '在看你的消息' : '在想')
    return { id, run, task, mood: run.status === 'running' ? mood : 'sleep', text }
  }).filter(Boolean)
  return html`<${Presence}>${list.length > 0 && html`<div class="busy-row">${list.map(x => html`<button key=${x.id} class=${'busy-one' + (x.mood === 'wait' ? ' blocked' : '')} disabled=${!x.task && !store.display.process} title=${x.task ? `#${x.task.num} ${x.task.title}` : '看它在做什么'} aria-label=${`${name(x.id)}：${x.text}`}
      onClick=${() => x.task ? set({ panel: 'tasks', task: x.task.id }) : set({ modal: { type: 'log', runId: x.run.id, live: true } })}>
      <${Avatar} id=${x.id} size=${28} mood=${x.mood} live=${true}/><b>${name(x.id)}</b><span class="doing"><${Roll} text=${x.text}/></span></button>`)}</div>`}</${Presence}>`
}

const spoke = (chatId, runId) => store.messages[chatId]?.some(m => m.runId === runId)

// crew 说清谁协调、谁干活。
function crew(c) {
  const lead = bot(c.leader)?.name, rest = c.members.filter(id => id !== c.leader && bot(id)).map(name)
  const ends = store.state.settings?.careful ? '做完等你点头' : '做完告诉你'
  if (!lead || !rest.length) return `说一句话就行，${ends}。`
  return `${lead}协调分工，${rest.length > 3 ? `另外 ${rest.length} 个成员` : rest.join('和')}一起做，${ends}。`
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
    <h1>${c.parent ? '新话题' : dm ? `我是${dm.name}` : '今天想让团队做点什么？'}</h1>
    <p>${c.parent ? `从头聊起。${dm ? dm.name + '的' : '大家的'}记忆还在，别的话题里说过什么看不到。` : dm ? dm.intro || '说说看，要做什么？' : crew(c)}</p>
  </div>`
}

function Ideas({ c }) {
  const dm = c.kind === 'dm'
  const [second, third] = c.members.filter(id => id !== c.leader).map(name)
  const list = dm ? ['介绍一下你能做什么', '记住：我喜欢先看结论'] : ['分工做一个功能：登录页的表单校验，再写一份说明', second && `@${second} 看看工作目录里有什么，哪里值得先改`, third && `@${third} 把这个项目的用法写成一页说明`].filter(Boolean)
  const names = c.members.map(name)
  return html`<div class="ideas">${list.map(t => html`<button title="填进输入框，可以再改" onClick=${() => window.dispatchEvent(new CustomEvent('kkbots:fill', { detail: t }))}>${mentions(t, names)}</button>`)}</div>`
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
  const waiting = runs.filter(r => r.status === 'queued')
  const names = [...c.members.map(name), '所有人']
  // 成员改名、换样子时消息要跟着重画。
  const look = store.state.bots.map(b => [b.id, b.name, b.color, b.avatar].join()).join() + names.join() + JSON.stringify(store.display)

  // 打开会话时已经有的消息不播进场。
  if (!known.current && list) known.current = new Set(list.map(m => m.id))

  // 跟着新内容平滑往下，用户自己往上翻就松开。
  const chase = useRef(0)
  // 手指按着、或者松手后还在滑的时候，程序一点都不碰滚动位置，不然会和手指来回拽。
  const held = useRef(false)
  const rest = useRef(0)
  const hold = () => { held.current = true; clearTimeout(rest.current); cancelAnimationFrame(chase.current); chase.current = 0 }
  const release = () => { clearTimeout(rest.current); rest.current = setTimeout(() => { held.current = false; follow() }, 140) }
  const follow = () => {
    if (chase.current || !stick.current || held.current) return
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
  // 翻历史时记住视口上沿的消息，侧栏开合后仍从这里读。
  const top = useRef(0)
  const anchor = useRef(null)
  const remember = () => {
    anchor.current = null
    if (stick.current) return
    const rows = column.current.children
    const y = box.current.getBoundingClientRect().top
    let lo = 0, hi = rows.length
    while (lo < hi) {
      const mid = (lo + hi) >> 1
      if (rows[mid].getBoundingClientRect().bottom <= y) lo = mid + 1
      else hi = mid
    }
    const row = rows[lo]
    if (row) anchor.current = { row, offset: row.getBoundingClientRect().top - y }
  }
  const loaded = !!list
  useLayoutEffect(() => { box.current.scrollTop = box.current.scrollHeight }, [loaded])
  const width = useRef(0)
  const height = useRef(0)
  const resize = () => {
    const el = box.current
    // 键盘起落、输入框变高：贴着底走，不追。
    if (store.phone && width.current === el.clientWidth && height.current !== el.clientHeight) {
      height.current = el.clientHeight
      if (stick.current && !held.current) el.scrollTop = el.scrollHeight
      return
    }
    height.current = el.clientHeight
    if (width.current === el.clientWidth) return follow()
    // 换行造成的高度变化要在绘制前校正，不走新消息的追赶动画。
    width.current = el.clientWidth
    const saved = anchor.current
    if (stick.current) el.scrollTop = el.scrollHeight
    else if (saved && el.contains(saved.row)) {
      el.scrollTop += saved.row.getBoundingClientRect().top - el.getBoundingClientRect().top - saved.offset
    }
    top.current = el.scrollTop
    remember()
  }
  useLayoutEffect(resize, [!!store.panel, store.folded])
  useEffect(() => {
    const ro = new ResizeObserver(resize)
    ro.observe(column.current)
    ro.observe(box.current)
    const sent = () => { stick.current = true; follow() }
    const leave = () => { stick.current = false }
    window.addEventListener('kkbots:sent', sent)
    window.addEventListener('kkbots:jump', leave)
    return () => { ro.disconnect(); cancelAnimationFrame(chase.current); clearTimeout(rest.current); window.removeEventListener('kkbots:sent', sent); window.removeEventListener('kkbots:jump', leave) }
  }, [])
  useLayoutEffect(() => {
    // 加载更早的消息后保持原来看到的位置。
    if (before.current === null || before.current.n === list.length) return
    box.current.scrollTop = box.current.scrollHeight - before.current.from
    before.current = null
  })
  const fingers = useRef(false)
  const scroll = () => {
    const el = box.current
    if (!el) return // 刚切走，最后一次滚动事件才到
    if (held.current && !fingers.current) release() // 惯性还没停
    const gap = el.scrollHeight - el.scrollTop - el.clientHeight
    if (gap < 40) stick.current = true
    else if (el.scrollTop < top.current - 1) stick.current = false
    top.current = el.scrollTop
    remember()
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
  // 每一轮最后一段话在哪；还在忙的先不算。
  const ends = new Map()
  for (const m of list || []) if (m.kind === 'text' && m.runId && !running.some(r => r.id === m.runId)) ends.set(m.runId, m.id)
  let asked = null // 往上最近的那条用户消息
  const since = new Map() // 任务 → 它的分工单后面又有了几条
  let sheet = null
  const fresh = id => known.current && !known.current.has(id)
  for (const m of list || []) {
    const day = new Date(m.created).toDateString()
    if (prev && new Date(prev.created).toDateString() !== day) { rows.push(html`<div class="day" key=${day}>${dayLabel(m.created)}</div>`); prev = sheet = null }
    // 同一个人在同一轮里连着派的活合成一张分工单。中间隔了别的消息就另起一张。
    const d = dispatchOf(m)
    if (d) {
      if (sheet && sheet.by === d.by && sheet.root === d.root) { sheet.items.push(d); continue }
      const who = d.creator || (d.by === store.state.settings.userName ? 'user' : store.state.bots.find(b => b.name === d.by)?.id) || d.by
      sheet = { by: d.by, root: d.root, items: [d] }
      const mine = sheet
      rows.push({ sheet: mine, key: m.id, head: !prev || prev.sender !== who, isNew: fresh(m.id) })
      prev = { sender: who, created: m.created }
      continue
    }
    sheet = null
    // 回的不是眼前这条，就带上原话。同一轮接着说的不重复带。
    const quote = m.sender !== 'user' && m.replyTo && asked && m.replyTo !== asked.id && !(prev?.runId === m.runId && prev.replyTo === m.replyTo) ? list.find(x => x.id === m.replyTo) : undefined
    if (m.sender === 'user') asked = m
    rows.push(html`<${Turn} key=${m.id} m=${m} near=${!!m.card && prev?.runId === m.runId && prev?.kind === 'text'} head=${!!quote || heads(m.sender, m.taskId, m.created, m.runId)} names=${names} look=${look} isNew=${fresh(m.id)} last=${!m.live && (!m.runId || ends.get(m.runId) === m.id)} quote=${quote}/>`)
    prev = m
  }
  rows.forEach((r, i) => r.sheet?.items.forEach(x => x.task && since.set(x.task.id, rows.length - 1 - i)))
  // 分工单还在眼前时，由它显示进展，不再另起一行。
  const covered = r => r.taskId && since.get(r.taskId) <= 3
  const busy = [...running, ...waiting].filter(r => !covered(r))

  return html`<div class="scroller">
    <div class="messages" ref=${box} onMouseDown=${e => {
      // WebKit 在空白处双击会把相邻段落到容器底部一起选中。
      if (e.detail >= 2 && !e.target.closest('.md, .card, input, textarea, button, a')) e.preventDefault()
    }} onScroll=${scroll} onWheel=${e => { if (e.deltaY < 0) stick.current = false }}
      onTouchStart=${() => { fingers.current = true; hold() }} onTouchEnd=${e => { if (!e.touches.length) { fingers.current = false; release() } }} onTouchCancel=${() => { fingers.current = false; release() }}>
      <div class="column" ref=${column} role="log" aria-label="消息">
        ${store.more[c.id] && html`<button class="earlier" onClick=${earlier}>更早的消息</button>`}
        ${rows.map(r => r.sheet ? html`<${Dispatch} key=${r.key} items=${r.sheet.items} head=${r.head} isNew=${r.isNew} chatId=${c.id}/>` : r)}
        ${c.kind === 'dm' && html`<${Busy} c=${c} runs=${busy}/>`}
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
  // 文件拖到聊天的任何地方都行。子元素之间移动也会触发离开，所以要数层数。
  const [dropping, setDropping] = useState(false)
  const depth = useRef(0)
  const carries = e => [...e.dataTransfer?.types || []].includes('Files')
  const drag = {
    onDragEnter: e => { if (carries(e)) { e.preventDefault(); depth.current++; setDropping(true) } },
    onDragOver: e => { if (carries(e)) { e.preventDefault(); e.dataTransfer.dropEffect = 'copy' } },
    onDragLeave: e => { if (carries(e) && --depth.current <= 0) { depth.current = 0; setDropping(false) } },
    onDrop: e => { if (carries(e)) { e.preventDefault(); depth.current = 0; setDropping(false); addFiles(c.id, e.dataTransfer.files) } },
  }
  return html`<section class=${'chat' + (fresh ? ' fresh' : '')} ...${drag}>
    <${Presence}>${dropping && html`<div class="drop"><span><${Icon} name="clip" size=${22}/>松手就加进来</span></div>`}</${Presence}>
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
