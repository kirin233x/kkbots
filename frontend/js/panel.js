// 右侧面板：任务和详情。
import { html, useState, useEffect } from '../vendor/preact-htm.js'
import { store, set, act, bot, name, backendName } from './store.js'
import { Icon, Avatar, confirm, time } from './ui.js'
import { Markdown } from './markdown.js'

export const statusText = { todo: '待办', doing: '进行中', waiting: '等你', review: '待验收', done: '完成' }

function TaskCard({ t, open, onToggle }) {
  const [rejecting, setRejecting] = useState(false)
  const [reason, setReason] = useState('')
  const live = store.state.runs.find(r => r.taskId === t.id)
  const card = store.state.cards.find(k => k.taskId === t.id && k.kind !== 'review')
  const status = live?.status === 'queued' ? '排队中' : live?.status === 'held' ? '等你放行' : statusText[t.status]
  const jump = () => {
    set({ view: 'chat', panel: window.innerWidth < 1000 ? null : store.panel })
    setTimeout(() => document.getElementById(card.id)?.scrollIntoView({ behavior: 'smooth', block: 'center' }), 60)
  }
  const remove = async () => {
    if (await confirm('删除任务', `删除任务 #${t.num}「${t.title}」？聊天记录保留。`, '删除', true)) act('deleteTask', { id: t.id })
  }
  return html`<div class=${'task ' + t.status + (open ? ' open' : '')}>
    <button class="task-head" onClick=${onToggle} aria-expanded=${open}>
      <${Avatar} id=${t.assignee} size=${28} working=${live?.status === 'running'}/>
      <span class="task-main">
        <span class="task-title"><span class="muted">#${t.num}</span> ${t.title}</span>
        <span class="task-sub"><span class=${'pill ' + t.status}>${status}</span><span class="muted">${name(t.assignee)}</span>${t.changed && html`<span class="muted">有改动</span>`}</span>
      </span>
    </button>
    ${open && html`<div class="task-body">
      ${t.detail && html`<p class="detail">${t.detail}</p>`}
      ${t.note && html`<p class="note">${t.note}</p>`}
      ${t.result && html`<div class="result"><${Markdown} text=${t.result}/></div>`}
      <p class="muted small">${t.creator === 'user' ? '你' : name(t.creator)}建于 ${time(t.created)}</p>
      ${rejecting ? html`<form class="reject" onSubmit=${async e => { e.preventDefault(); if (await act('rejectTask', { id: t.id, text: reason })) { setRejecting(false); setReason('') } }}>
          <input autofocus placeholder="哪里不行？" value=${reason} onInput=${e => setReason(e.target.value)}/>
          <button class="danger">打回</button><button type="button" class="ghost" onClick=${() => setRejecting(false)}>取消</button>
        </form>` : html`<div class="card-actions">
        ${t.status === 'review' && html`<button class="primary" onClick=${() => act('approveTask', { id: t.id })}>通过</button><button onClick=${() => setRejecting(true)}>打回</button>`}
        ${card && html`<button class="primary" onClick=${jump}>去处理</button>`}
        ${!live && !card && (t.status === 'todo' || t.status === 'waiting') && html`<button onClick=${() => act('startTask', { id: t.id })}>开始</button>`}
        ${!live && (t.status === 'todo' || t.status === 'waiting') && html`<button onClick=${() => act('approveTask', { id: t.id })}>标为完成</button>`}
        ${live && html`<button onClick=${() => act('stopTask', { id: t.id })}>停止</button>`}
        ${t.lastRun && html`<button class="ghost" onClick=${() => set({ modal: { type: 'log', runId: t.lastRun, live: !!live } })}>过程</button>`}
        <button class="ghost" onClick=${remove}>删除</button>
      </div>`}
    </div>`}
  </div>`
}

function NewTask({ c, onDone }) {
  const [title, setTitle] = useState('')
  const [detail, setDetail] = useState('')
  const [assignee, setAssignee] = useState(c.leader || c.members[0])
  const submit = async e => {
    e.preventDefault()
    if (await act('createTask', { chatId: c.id, title, detail, assignee })) onDone()
  }
  return html`<form class="new-task" onSubmit=${submit}>
    <input autofocus placeholder="要做什么" value=${title} onInput=${e => setTitle(e.target.value)}/>
    <textarea rows="3" placeholder="说明和验收标准（选填）" value=${detail} onInput=${e => setDetail(e.target.value)}></textarea>
    <div class="line">
      <select value=${assignee} onChange=${e => setAssignee(e.target.value)} aria-label="执行者">
        ${c.members.filter(bot).map(id => html`<option value=${id} selected=${id === assignee}>交给 ${name(id)}</option>`)}
      </select>
      <span class="spacer"></span>
      <button type="button" class="ghost" onClick=${onDone}>取消</button>
      <button class="primary" disabled=${!title.trim()}>开工</button>
    </div>
  </form>`
}

function Tasks({ c }) {
  const [open, setOpen] = useState(null)
  const [adding, setAdding] = useState(false)
  const [showDone, setShowDone] = useState(false)
  const tasks = store.state.tasks.filter(t => t.chatId === c.id)
  const group = status => tasks.filter(t => t.status === status).sort((a, b) => b.num - a.num)
  const card = t => html`<${TaskCard} key=${t.id} t=${t} open=${open === t.id} onToggle=${() => setOpen(open === t.id ? null : t.id)}/>`
  const done = group('done')
  return html`<div class="panel-body">
    ${adding ? html`<${NewTask} c=${c} onDone=${() => setAdding(false)}/>` : html`<button class="add" onClick=${() => setAdding(true)}><${Icon} name="plus" size=${16}/> 新建任务</button>`}
    ${!tasks.length && !adding && html`<p class="muted center">还没有任务。<br/>让 bot 做点要花时间的事，它会出现在这里。</p>`}
    ${['review', 'waiting', 'doing', 'todo'].map(s => group(s).length > 0 && html`<h4>${statusText[s]} · ${group(s).length}</h4>${group(s).map(card)}`)}
    ${done.length > 0 && html`<h4><button class="fold" onClick=${() => setShowDone(!showDone)}>${showDone ? '▾' : '▸'} 完成 · ${done.length}</button></h4>${showDone && done.map(card)}`}
  </div>`
}

function Info({ c }) {
  const b = c.kind === 'dm' && bot(c.members[0])
  const [files, setFiles] = useState(null)
  const notices = store.messages[c.id]?.length
  useEffect(() => {
    if (b) act('botFiles', { id: b.id }).then(f => f && setFiles(f))
    else setFiles(null)
  }, [c.id, notices, store.modal])
  if (b) {
    return html`<div class="panel-body info">
      <div class="hero"><${Avatar} id=${b.id} size=${72}/><h3>${b.name}</h3><p class="muted">${b.intro}</p></div>
      <dl>
        <dt>后端</dt><dd>${backendName(b.backend)}${b.model ? ' · ' + b.model : ''}</dd>
        <dt>工作目录</dt><dd class="path">${b.workdir}</dd>
      </dl>
      <div class="card-actions">
        <button class="primary" onClick=${() => set({ modal: { type: 'bot', id: b.id } })}>编辑</button>
        <button onClick=${() => set({ modal: { type: 'bot', id: b.id, tab: 'soul' } })}>人格</button>
        <button onClick=${() => set({ modal: { type: 'bot', id: b.id, tab: 'memory' } })}>记忆</button>
        ${store.host && html`<button onClick=${() => act('reveal', { id: b.id })}>打开文件夹</button>`}
      </div>
      <h4>记忆</h4>
      ${files?.memory?.trim() ? html`<div class="memory"><${Markdown} text=${files.memory}/></div>` : html`<p class="muted small">还没有。对它说「记住……」就会记下来。</p>`}
      ${files?.skills?.length > 0 && html`<h4>技能</h4><ul class="skills">${files.skills.map(s => html`<li><b>${s.name}</b><span class="muted">${s.summary}</span></li>`)}</ul>`}
    </div>`
  }
  const remove = async () => {
    if (await confirm('解散群聊', `解散「${c.name}」？群里的聊天记录和任务会删掉，成员不受影响。`, '解散', true)) act('deleteGroup', { id: c.id })
  }
  return html`<div class="panel-body info">
    <h4>成员</h4>
    ${c.members.filter(bot).map(id => {
      const m = bot(id)
      const running = store.state.runs.some(r => r.botId === id && r.status === 'running')
      return html`<button class="member" key=${id} onClick=${() => set({ modal: { type: 'bot', id } })}>
        <${Avatar} id=${id} size=${32} working=${running}/>
        <span><b>${m.name}${id === c.leader ? html` <span class="pill">主 bot</span>` : ''}</b><span class="muted small">${running ? '正在忙' : m.intro}</span></span>
      </button>`
    })}
    <div class="card-actions">
      <button class="primary" onClick=${() => set({ modal: { type: 'group', id: c.id } })}>编辑群聊</button>
      <button class="ghost" onClick=${remove}>解散</button>
    </div>
    <p class="muted small">在群里写 @名字 点名；@所有人 每个都回答；不点名时主 bot 回答。成员之间互相点名超过上限会停下来问你。</p>
  </div>`
}

export function Panel({ c }) {
  if (!store.panel) return null
  return html`<aside class="panel">
    <header>
      <div class="tabs">
        <button class=${store.panel === 'tasks' ? 'on' : ''} onClick=${() => set({ panel: 'tasks' })}>任务</button>
        <button class=${store.panel === 'info' ? 'on' : ''} onClick=${() => set({ panel: 'info' })}>详情</button>
      </div>
      <button class="ghost" aria-label="收起" onClick=${() => set({ panel: null })}><${Icon} name="close"/></button>
    </header>
    ${store.panel === 'tasks' ? html`<${Tasks} key=${c.id} c=${c}/>` : html`<${Info} key=${c.id} c=${c}/>`}
  </aside>`
}
