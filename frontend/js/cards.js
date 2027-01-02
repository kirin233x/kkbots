// 等用户处理的卡片。处理完收成一行。
import { html, useState, useRef } from '../vendor/preact-htm.js'
import { store, set, act, name, toast } from './store.js'
import { Markdown } from './markdown.js'
import { Icon } from './ui.js'
import { useAutoHeight, useFocus } from './motion.js'
import { peek } from './works.js'
import { Changed, approve, discard, reject, rejectWith } from './changes.js'

const done = {
  permission: { yes: '已允许', no: '已拒绝' },
  question: { yes: '已回答', no: '没有回答' },
  proposal: { yes: '已写入通识', no: '没有写入' },
  skill: { yes: '大家都能用了', no: '没有共享' },
  idea: { yes: '交给它做了', no: '不用了' },
  newbot: { yes: '建好了', no: '没有新建' },
  schedule: { yes: '定好了', no: '没有定' },
  limit: { yes: '已放行', no: '已停在这里' },
  timeout: { yes: '接着做了', no: '先放着' },
  review: { auto: '已合进来', yes: '已通过', no: '已打回', merged: '已合并至', dropped: '没有采用' },
}

const label = { permission: '需要你点头', question: '想问你', proposal: '想写进通识', schedule: '想定时做', skill: '想共享一个技能', newbot: '想新建一个 bot', idea: '看了一圈，想到这个', limit: '先停一下', timeout: '没做完', review: '等你验收' }

// Reply 是一行输入加按钮，拒绝、打回、回答都用它。
export function Reply({ placeholder, action, danger, busy, need, onSend, onCancel, cancel = '取消', focus }) {
  const [text, setText] = useState('')
  const field = useFocus(!!focus)
  return html`<form class="reply" onSubmit=${e => { e.preventDefault(); if (!need || text.trim()) onSend(text) }}>
    <input ref=${field} placeholder=${placeholder} value=${text} onInput=${e => setText(e.target.value)}
      onKeyDown=${e => { if (e.key === 'Escape' && onCancel) { e.preventDefault(); onCancel() } }}/>
    <button class=${danger ? 'danger' : 'primary'} disabled=${busy || need && !text.trim()}>${action}</button>
    ${onCancel && html`<button type="button" class="quiet" onClick=${onCancel}>${cancel}</button>`}
  </form>`
}

const count = t => (t?.changes || []).reduce((n, x) => n + (x.files?.length || 0) + (x.more || 0), 0)

// Undo 是「看改动」和「退回」。退过的、太久以前的不再给。
function Undo({ t }) {
  if (!t) return null
  if (t.dropped) return html`<span class="of">已退回</span>`
  return html`${t.trusted && html`<button class="link" onClick=${() => set({ modal: { type: 'changes', taskId: t.id } })}>看改动</button><button class="link" disabled=${t.merging} onClick=${() => discard(t)}>退回</button>`}`
}

// shows 是这次新做出来、能直接看的文件，最多列两个。
const shows = t => t && !t.dropped ? (t.changes || []).flatMap(x => x.files || []).filter(f => f.status === 'A' && /\.(html?|pdf|png|jpe?g|svg|gif|webp|csv|tsv|md)$/i.test(f.path) && !/(^|\/)(readme|changelog|agents|claude)\.md$/i.test(f.path)).slice(0, 2).map(f => f.path) : []

const Landed = ({ t, title, box }) => html`<div class="card resolved yes landed" ref=${box}><div class="line-in">
  <${Icon} name="check" size=${15} draw=${true}/><span class="outcome">已合进来${count(t) ? `，改了 ${count(t)} 个文件` : ''}</span><span class="of">${t?.title || title}</span>${shows(t).map(f => html`<button class="link" key=${f} title=${f} onClick=${() => peek(`t:${t.id}:${f}`)}>${f.split('/').pop()}</button>`)}<${Undo} t=${t}/></div></div>`

// Digest 是放手期间的汇总：结果在最前面，替你定的和跳过的单独列出来。
function Digest({ m, box }) {
  const c = m.card
  const tasks = (c.tasks || []).map(id => store.state.tasks.find(t => t.id === id)).filter(Boolean)
  return html`<div class="card digest" ref=${box}><div class="card-in">
    <div class="card-tag"><${Icon} name="moon" size=${13}/>${c.title}</div>
    <div class="result"><${Markdown} text=${c.detail}/></div>
    ${c.options?.length > 0 && html`<section><h4>要你知道的</h4><ul>${c.options.map(x => html`<li>${x}</li>`)}</ul></section>`}
    ${tasks.length > 0 && html`<section><h4>合进来的 ${tasks.length} 件</h4>${tasks.map(t => html`<div key=${t.id} class="done-one"><span class="of">${t.title}</span><small>${count(t)} 个文件</small><${Undo} t=${t}/></div>`)}</section>`}
  </div></div>`
}

// inChat 时卡片上面就是这个 bot 的名字。near 时正上方就是它的回复，不再重复。
export function Card({ m, inChat, near }) {
  const c = m.card
  const box = useRef()
  const [draft, setDraft] = useState(c.detail)
  const [rejecting, setRejecting] = useState(false)
  const [busy, setBusy] = useState(false)
  useAutoHeight(box)
  const task = m.taskId && store.state.tasks.find(t => t.id === m.taskId)
  const error = c.category === 'error'

  // 以后都直接合进来。这一件也一起通过。
  const always = async () => {
    setBusy(true)
    if (await act('saveSettings', { settings: { ...store.state.settings, careful: false } })) {
      await approve(task)
      toast('以后做完直接合进来，都能退回。在设置里可以改回来', 'ok')
    }
    setBusy(false)
  }
  const answer = async (yes, text = '') => {
    setBusy(true)
    await act('answer', { id: m.id, yes, text })
    setBusy(false)
  }

  // 放手时直接合进来的：一行说清改了什么，后悔了点退回。
  if (m.kind === 'review' && c.status === 'auto') return html`<${Landed} t=${task} title=${c.title} box=${box}/>`
  if (m.kind === 'digest') return html`<${Digest} m=${m} box=${box}/>`

  if (c.status !== 'pending') {
    const yes = c.status === 'yes'
    return html`<div class=${'card resolved ' + c.status} ref=${box}><div class="line-in">
      <${Icon} name=${yes ? 'check' : 'close'} size=${15} draw=${true}/>
      <span class="outcome">${done[m.kind]?.[c.status] || '已作废'}${c.answer && m.kind !== 'proposal' ? `：${c.answer}` : ''}</span>
      <span class="of">${task ? task.title : c.title}</span>
    </div></div>`
  }

  let body, actions, meta, title = c.title
  switch (m.kind) {
    case 'permission':
      body = html`<pre class="command">${c.detail}</pre>${c.always && !store.phone && html`<p class="muted">选「总是允许」：以后在这个项目里${c.always}，都不再问。</p>`}`
      actions = rejecting ? html`<${Reply} focus=${true} placeholder="可以写一句原因或别的做法" action="拒绝" danger=${true} busy=${busy} onSend=${t => answer(false, t)} onCancel=${() => setRejecting(false)}/>` : html`
        <button class="primary" disabled=${busy} onClick=${() => answer(true)}>允许这一次</button>
        ${c.always && !store.phone && html`<button disabled=${busy} title=${`以后在这个项目里，${c.always}都不再问。设置里可以收回`} onClick=${async () => { setBusy(true); await act('allowAlways', { id: m.id }); setBusy(false) }}>总是允许</button>`}
        <button disabled=${busy} onClick=${() => setRejecting(true)}>拒绝</button>`
      break
    case 'question':
      body = c.options?.length ? html`<div class="options">${c.options.map(o => html`<button disabled=${busy} onClick=${() => answer(true, o)}>${o}</button>`)}</div>` : null
      actions = html`<${Reply} need=${true} placeholder=${c.options?.length ? '或者自己写' : '写下你的回答'} action="回答" busy=${busy} onSend=${t => answer(true, t)} cancel="忽略" onCancel=${() => answer(false)}/>`
      break
    case 'proposal':
      title = '以后所有成员都会记得这条'
      body = html`<textarea rows="2" value=${draft} onInput=${e => setDraft(e.target.value)} aria-label="通识内容"></textarea>`
      actions = html`<button class="primary" disabled=${busy || !draft.trim()} onClick=${() => answer(true, draft)}>写入</button>
        <button disabled=${busy} onClick=${() => answer(false)}>不用</button>`
      break
    case 'skill':
      body = html`<p class="muted">${c.detail || '没写什么时候用'}</p>`
      actions = html`<button class="primary" disabled=${busy} onClick=${() => answer(true)}>给大家用</button>
        <button disabled=${busy} onClick=${() => answer(false)}>不用</button>`
      break
    case 'idea':
      body = html`<p class="muted">${c.detail}</p>${c.ask && html`<details class="soul"><summary>会怎么做</summary><pre>${c.ask}</pre></details>`}`
      actions = html`<button class="primary" disabled=${busy} onClick=${() => answer(true)}>交给它做</button>
        <button disabled=${busy} onClick=${() => answer(false)}>不用</button>`
      break
    case 'newbot':
      body = html`<p class="muted">${c.detail}</p><details class="soul"><summary>它的人格</summary><pre>${c.soul}</pre></details>`
      actions = html`<button class="primary" disabled=${busy} onClick=${() => answer(true)}>${store.state.chats.find(x => x.id === m.chatId)?.kind === 'group' ? '新建并拉进群' : '新建'}</button>
        <button disabled=${busy} onClick=${() => answer(false)}>不用</button>`
      break
    case 'schedule':
      body = html`<p class="muted">${c.detail}</p>${c.routine?.detail && html`<p>${c.routine.detail}</p>`}`
      actions = html`<button class="primary" disabled=${busy} onClick=${() => answer(true)}>就这么定</button>
        <button disabled=${busy} onClick=${() => answer(false)}>不用</button>`
      break
    case 'limit':
      body = html`<p class="muted">${c.detail}</p>`
      actions = html`<button class="primary" disabled=${busy} onClick=${() => answer(true)}>继续</button>
        <button disabled=${busy} onClick=${() => answer(false)}>到此为止</button>`
      break
    case 'timeout':
      body = error ? html`<pre class="command">${c.detail}</pre>` : html`<p class="muted">${c.detail}</p>`
      actions = html`<button class="primary" disabled=${busy} onClick=${() => answer(true)}>${error ? '重试' : '继续做'}</button>
        <button disabled=${busy} onClick=${() => answer(false)}>先放着</button>`
      break
    case 'review': {
      title = task?.title || c.title
      meta = task && [!inChat && name(task.assignee), `任务 #${task.num}`, task.creator !== 'user' && task.creator !== task.assignee && `${name(task.creator)}派的`].filter(Boolean).join(' · ')
      body = task?.result && !near ? html`<div class=${'result' + (inChat ? ' brief' : '')}><${Markdown} text=${task.result}/></div>` : null
      if (task) body = html`${body}<${Changed} t=${task}/>`
      actions = rejecting && task ? html`<${Reply} focus=${true} ...${rejectWith(task)} danger=${true} busy=${busy} onSend=${async text => { setBusy(true); await reject(task, text); setBusy(false) }} onCancel=${() => setRejecting(false)}/>` : html`
        <button class="primary" disabled=${busy || !task || task.merging} onClick=${async () => { setBusy(true); await approve(task); setBusy(false) }}>${task?.merging ? '正在合并…' : '通过'}</button>
        <button disabled=${busy || !task || task.merging} onClick=${() => setRejecting(true)}>打回</button>
        ${task?.changes?.length > 0 && html`<button class="quiet" disabled=${busy || task.merging} onClick=${() => discard(task)}>不要了</button>`}
        ${store.state.settings.careful && html`<button class="quiet" disabled=${busy || task?.merging} title="以后做完直接合进来，不再一件件问你；随时能退回，设置里可以改回来" onClick=${always}>以后都不用问</button>`}
        ${task?.merged?.length > 0 && inChat && html`<button class="quiet" onClick=${() => set({panel:'tasks',task:task.id})}>合并记录 (${task.merged.length})</button>`}
        ${task && store.display.process && html`<button class="quiet" onClick=${() => set({ modal: { type: 'log', runId: task.lastRun } })}>看过程</button>`}`
      break
    }
  }
  return html`<div class=${'card pending k-' + (error ? 'error' : m.kind)} ref=${box}><div class="card-in">
    <div class="card-tag">${error ? '出错了' : label[m.kind]}${!inChat && m.kind !== 'review' && html`<span>${name(m.sender)}</span>`}</div>
    <div class="card-title">${title}</div>
    ${meta && html`<div class="card-meta">${meta}</div>`}
    ${body}
    <div class="actions">${actions}</div>
  </div></div>`
}
