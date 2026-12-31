// 等用户处理的卡片。
import { html, useState } from '../vendor/preact-htm.js'
import { store, set, act, name } from './store.js'
import { Markdown } from './markdown.js'

const done = {
  permission: { yes: '已允许', no: '已拒绝', expired: '已作废' },
  question: { yes: '已回答', no: '没有回答', expired: '已作废' },
  proposal: { yes: '已写入通识', no: '没有写入', expired: '已作废' },
  limit: { yes: '已放行', no: '已停在这里', expired: '已作废' },
  timeout: { yes: '接着做了', no: '先放着', expired: '已作废' },
  review: { yes: '已通过', no: '已打回', expired: '已作废' },
}

const label = { permission: '需要授权', question: '问你一下', proposal: '通识提议', limit: '先问问你', timeout: '没做完', review: '待验收' }

// inChat 时卡片上面就是这个 bot 的名字和回复，不再重复。
export function Card({ m, inChat }) {
  const c = m.card
  const [text, setText] = useState('')
  const [draft, setDraft] = useState(c.detail)
  const [rejecting, setRejecting] = useState(false)
  const [busy, setBusy] = useState(false)
  const task = m.taskId && store.state.tasks.find(t => t.id === m.taskId)
  const error = c.category === 'error'
  const kind = error ? '出错了' : label[m.kind]

  const answer = async (yes, value = text) => {
    setBusy(true)
    await act('answer', { id: m.id, yes, text: value })
    setBusy(false)
  }

  if (c.status !== 'pending') {
    return html`<div class=${'card resolved ' + c.status}>
      <span class="card-tag">${kind}</span>
      <span class="card-title">${c.title}</span>
      <span class="card-result">${done[m.kind]?.[c.status]}${c.answer && m.kind !== 'proposal' ? `：${c.answer}` : ''}</span>
    </div>`
  }

  const reject = (placeholder, action) => html`<form class="reject" onSubmit=${e => { e.preventDefault(); answer(false) }}>
    <input autofocus placeholder=${placeholder} value=${text} onInput=${e => setText(e.target.value)} onKeyDown=${e => e.key === 'Escape' && setRejecting(false)}/>
    <button class="danger" disabled=${busy}>${action}</button>
    <button type="button" class="ghost" onClick=${() => setRejecting(false)}>取消</button>
  </form>`

  let body, actions
  switch (m.kind) {
    case 'permission':
      body = html`<pre class="command">${c.detail}</pre>`
      actions = rejecting ? reject('可以写一句原因或别的做法（选填）', '拒绝') : html`
        <button class="primary" disabled=${busy} onClick=${() => answer(true, '')}>允许这一次</button>
        <button disabled=${busy} onClick=${() => setRejecting(true)}>拒绝</button>`
      break
    case 'question':
      body = html`${c.options?.length ? html`<div class="options">${c.options.map(o => html`<button disabled=${busy} onClick=${() => answer(true, o)}>${o}</button>`)}</div>` : null}
        <form class="reject" onSubmit=${e => { e.preventDefault(); if (text.trim()) answer(true) }}>
          <input placeholder=${c.options?.length ? '或者自己写一个回答' : '写下你的回答'} value=${text} onInput=${e => setText(e.target.value)}/>
          <button class="primary" disabled=${busy || !text.trim()}>回答</button>
          <button type="button" class="ghost" disabled=${busy} onClick=${() => answer(false, '')}>忽略</button>
        </form>`
      break
    case 'proposal':
      body = html`<textarea rows="2" value=${draft} onInput=${e => setDraft(e.target.value)} aria-label="通识内容"></textarea>
        <p class="muted small">写入后所有成员都能看到。可以先改措辞。</p>`
      actions = html`<button class="primary" disabled=${busy || !draft.trim()} onClick=${() => answer(true, draft)}>写入通识</button>
        <button disabled=${busy} onClick=${() => answer(false, '')}>不写</button>`
      break
    case 'limit':
      body = html`<p>${c.detail}</p>`
      actions = html`<button class="primary" disabled=${busy} onClick=${() => answer(true, '')}>继续</button>
        <button disabled=${busy} onClick=${() => answer(false, '')}>到此为止</button>`
      break
    case 'timeout':
      body = html`<pre class="command">${c.detail}</pre>`
      actions = html`<button class="primary" disabled=${busy} onClick=${() => answer(true, '')}>${error ? '重试' : '继续做'}</button>
        <button disabled=${busy} onClick=${() => answer(false, '')}>先放着</button>`
      break
    case 'review':
      const shown = inChat && store.messages[m.chatId]?.some(x => x.kind === 'text' && x.runId === m.runId && x.sender === m.sender)
      body = task?.result && !shown ? html`<div class="result"><${Markdown} text=${task.result}/></div>` : null
      actions = rejecting ? reject('哪里不行？会带着这句话接着改', '打回') : html`
        <button class="primary" disabled=${busy} onClick=${() => answer(true, '')}>通过</button>
        <button disabled=${busy} onClick=${() => setRejecting(true)}>打回</button>
        ${task && html`<button class="ghost" onClick=${() => set({ modal: { type: 'log', runId: task.lastRun } })}>看过程</button>`}`
      break
  }
  return html`<div class=${'card pending ' + m.kind + (error ? ' error' : '')}>
    <div class="card-head"><span class="card-tag">${kind}</span>${!inChat && html`<span class="muted small">${name(m.sender)}</span>`}</div>
    <div class="card-title">${c.title}</div>
    ${body}
    ${actions && html`<div class="card-actions">${actions}</div>`}
  </div>`
}
