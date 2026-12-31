import { html, useState, useEffect, useRef, useLayoutEffect, Component } from '../vendor/preact-htm.js'
import { store, set, act, bot, name, loadEarlier, backendName } from './store.js'
import { Icon, Avatar, confirm, time } from './ui.js'
import { Markdown } from './markdown.js'
import { Card } from './cards.js'
import { Composer } from './composer.js'
import { ChatAvatar, chatStatus } from './sidebar.js'
import { copy } from './api.js'

function Header({ c }) {
  const open = store.state.tasks.filter(t => t.chatId === c.id && t.status !== 'done').length
  const b = c.kind === 'dm' && bot(c.members[0])
  const sub = b ? [b.intro, backendName(b.backend), b.model].filter(Boolean).join(' · ') : c.members.map(name).join('、')
  const newTopic = async () => {
    if (await confirm('开始新话题', '成员会忘掉上面的对话重新开始。聊天记录和记忆都保留，正在做的事会停下。', '开始')) act('newTopic', { chatId: c.id })
  }
  const toggle = panel => set({ panel: store.panel === panel ? null : panel })
  return html`<header class="chat-head">
    <button class="ghost only-narrow" aria-label="会话列表" onClick=${() => set({ sidebar: !store.sidebar })}><${Icon} name="menu"/></button>
    <button class="title" onClick=${() => toggle('info')}>
      <${ChatAvatar} c=${c} size=${30}/>
      <span><b>${c.name}</b><span class="muted small">${sub}</span></span>
    </button>
    <span class="spacer"></span>
    <button class="ghost" title="新话题：让成员忘掉上面的对话" aria-label="新话题" onClick=${newTopic}><${Icon} name="refresh" size=${17}/></button>
    <button class=${'ghost' + (store.panel === 'tasks' ? ' on' : '')} title="任务" onClick=${() => toggle('tasks')}>
      <${Icon} name="tasks" size=${17}/>${open ? html`<span class="count">${open}</span>` : null}
    </button>
    <button class=${'ghost' + (store.panel === 'info' ? ' on' : '')} title="详情" aria-label="详情" onClick=${() => toggle('info')}><${Icon} name="panel" size=${17}/></button>
  </header>`
}

function CopyButton({ text }) {
  const [ok, setOk] = useState(false)
  return html`<button onClick=${async () => { await copy(text); setOk(true); setTimeout(() => setOk(false), 1500) }}>${ok ? '已复制' : '复制'}</button>`
}

// 流式输出时整个列表每 100 毫秒刷一次，没变的文字消息不要重新解析。
class Message extends Component {
  shouldComponentUpdate(next) {
    const p = this.props
    // 卡片会读任务等别的状态，照常刷新。
    return !!next.m.card || next.m !== p.m || next.head !== p.head || next.look !== p.look
  }
  render(props) { return html`<${MessageBody} ...${props}/>` }
}

function MessageBody({ m, head, names }) {
  if (m.kind === 'notice') return html`<div class="notice" id=${m.id}><span>${m.text}</span></div>`
  const mine = m.sender === 'user'
  return html`<div class=${'msg' + (mine ? ' mine' : '') + (head ? ' head' : '')} id=${m.id}>
    <div class="msg-side">${head && !mine ? html`<${Avatar} id=${m.sender}/>` : null}</div>
    <div class="msg-main">
      ${head && !mine && html`<div class="msg-meta"><b>${name(m.sender)}</b><span>${time(m.created)}</span></div>`}
      ${m.card ? html`<${Card} m=${m} inChat=${true}/>` : html`
        <div class="bubble-wrap">
          <div class="bubble"><${Markdown} text=${m.text} names=${names}/></div>
          <div class="msg-tools">
            <${CopyButton} text=${m.text}/>
            ${m.runId && html`<button onClick=${() => set({ modal: { type: 'log', runId: m.runId } })}>过程</button>`}
            ${(mine || !head) && html`<span>${time(m.created)}</span>`}
          </div>
        </div>`}
    </div>
  </div>`
}

// follows 表示它紧跟在自己的消息后面，不用再画一遍头像和名字。
function Live({ run, names, follows }) {
  const s = store.streams[run.id]
  const task = run.taskId && store.state.tasks.find(t => t.id === run.taskId)
  const activity = s?.activity || run.activity
  const blocked = store.state.cards.some(k => k.runId === run.id && k.kind === 'permission')
  const text = s?.text && s.text.trim() !== '[静默]' ? s.text : ''
  const head = !follows || task
  return html`<div class=${'msg live' + (head ? ' head' : '')}>
    <div class="msg-side">${head && html`<${Avatar} id=${run.botId} working=${true}/>`}</div>
    <div class="msg-main">
      ${head && html`<div class="msg-meta"><b>${name(run.botId)}</b>${task && html`<span class="pill">任务 #${task.num}</span>`}</div>`}
      ${text ? html`<div class="bubble"><div class="streaming"><${Markdown} text=${text} names=${names}/></div></div>`
        : !blocked && html`<div class="bubble"><span class="typing"><i></i><i></i><i></i></span></div>`}
      <div class="activity">
        ${blocked ? html`<span class="blocked">⏸ 等你授权</span>` : activity && html`<span class="doing">${activity}</span>`}
        <button onClick=${() => set({ modal: { type: 'log', runId: run.id, live: true } })}>过程</button>
        ${task && html`<button onClick=${() => act('stopTask', { id: task.id })}>停止这个任务</button>`}
      </div>
    </div>
  </div>`
}

function Empty({ c }) {
  const b = c.kind === 'dm' && bot(c.members[0])
  const lead = bot(c.leader)
  const ideas = b ? ['介绍一下你能做什么', '记住：我喜欢先看结论'] : ['分工做一个功能', `@${c.members.map(name)[1] || lead?.name} 看看工作目录里有什么`, '@所有人 介绍一下自己']
  return html`<div class="empty">
    <${ChatAvatar} c=${c} size=${64}/>
    <h2>${c.name}</h2>
    <p class="muted">${b ? b.intro : `说一句话，${lead?.name || '主 bot'}会分给大家做，做完等你点头。`}</p>
    <div class="ideas">${ideas.map(t => html`<button onClick=${() => window.dispatchEvent(new CustomEvent('kkbots:fill', { detail: t }))}><span>${t}</span><${Icon} name="arrow" size=${14}/></button>`)}</div>
  </div>`
}

function Messages({ c }) {
  const list = store.messages[c.id]
  const box = useRef()
  const stick = useRef(true)
  const before = useRef(null)
  const [below, setBelow] = useState(false)
  const runs = store.state.runs.filter(r => r.chatId === c.id)
  const running = runs.filter(r => r.status === 'running')
  const queued = runs.filter(r => r.status === 'queued')
  const names = [...c.members.map(name), '所有人']
  // 成员改名、换样子时消息要跟着重画。
  const look = store.state.bots.map(b => [b.id, b.name, b.color, b.avatar].join()).join() + names.join()

  const toBottom = smooth => box.current?.scrollTo({ top: box.current.scrollHeight, behavior: smooth ? 'smooth' : 'auto' })

  useEffect(() => { stick.current = true; setBelow(false) }, [c.id])
  useEffect(() => {
    const sent = () => { stick.current = true; toBottom() }
    window.addEventListener('kkbots:sent', sent)
    return () => window.removeEventListener('kkbots:sent', sent)
  }, [])
  useLayoutEffect(() => {
    const el = box.current
    // 加载更早的消息后保持原来看到的位置。
    if (before.current) {
      el.scrollTop = el.scrollHeight - before.current
      before.current = null
    } else if (stick.current) toBottom()
  })
  const scroll = () => {
    const el = box.current
    stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80
    setBelow(!stick.current)
  }
  const earlier = async () => {
    before.current = box.current.scrollHeight - box.current.scrollTop
    await loadEarlier(c.id)
  }

  let prev = null
  const rows = []
  for (const m of list || []) {
    const day = new Date(m.created).toDateString()
    if (!prev || new Date(prev.created).toDateString() !== day) rows.push(html`<div class="day" key=${day}><span>${dayLabel(m.created)}</span></div>`)
    const head = !prev || prev.sender !== m.sender || prev.kind === 'notice' || new Date(m.created) - new Date(prev.created) > 5 * 60e3 || new Date(prev.created).toDateString() !== day
    rows.push(html`<${Message} key=${m.id} m=${m} head=${head} names=${names} look=${look}/>`)
    prev = m
  }

  return html`<div class="scroll-wrap">
    <div class="messages" ref=${box} onScroll=${scroll} key=${c.id}>
      <div class="column">
        ${store.more[c.id] && html`<button class="earlier" onClick=${earlier}>加载更早的消息</button>`}
        ${list && !list.length && !running.length && html`<${Empty} c=${c}/>`}
        ${rows}
        ${running.map((r, i) => html`<${Live} key=${r.id} run=${r} names=${names} follows=${i === 0 && prev?.sender === r.botId}/>`)}
        ${queued.length > 0 && html`<div class="notice"><span>排队中：${queued.map(r => name(r.botId) + (r.taskId ? ` #${store.state.tasks.find(t => t.id === r.taskId)?.num}` : '')).join('、')}</span></div>`}
      </div>
    </div>
    ${below && html`<button class="to-bottom" onClick=${() => { stick.current = true; toBottom(true) }}><${Icon} name="down" size=${14}/> 回到最新</button>`}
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
  const st = chatStatus(c)
  const busy = st.working || store.state.runs.some(r => r.chatId === c.id && r.status === 'queued')
  return html`<section class="chat">
    <${Header} c=${c}/>
    <${Messages} c=${c}/>
    <${Composer} key=${c.id} c=${c} busy=${busy}/>
  </section>`
}
