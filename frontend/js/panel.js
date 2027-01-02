// 右侧面板：工作动态、任务和详情。
import { html, useState, useEffect, useRef } from '../vendor/preact-htm.js'
import { store, set, act, bot, name, toast } from './store.js'
import { brainText, useCatalog } from './brain.js'
import { Icon, Segments, Toggle, confirm, time } from './ui.js'
import { Avatar, moodOf } from './shape.js'
import { Items, Roll, useAutoHeight, useFocus } from './motion.js'
import { Reply } from './cards.js'
import { Changed, approve, discard, reject, rejectWith } from './changes.js'
import { AddRoutine, Routines } from './routines.js'
import { Mark, liveRun, taskState } from './status.js'
import { ActivityPanel } from './activity-view.js'
import { Markdown } from './markdown.js'

function Task({ t, open, onToggle }) {
  const [rejecting, setRejecting] = useState(false)
  const box = useRef()
  useAutoHeight(box)
  const live = liveRun(t)
  const s = taskState(t)
  const card = store.state.cards.find(k => k.taskId === t.id && k.kind !== 'review')
  const jump = () => {
    set({ view: 'chat', panel: window.innerWidth < 1000 ? null : store.panel })
    setTimeout(() => document.getElementById(card.id)?.scrollIntoView({ behavior: 'smooth', block: 'center' }), 60)
  }
  const remove = async () => {
    if (await confirm('删除任务', `删除「${t.title}」？聊天记录保留。`, '删除', true)) act('deleteTask', { id: t.id })
  }
  return html`<div class=${'task ' + s.key + (open ? ' open' : '')} id=${'task-' + t.id} ref=${box}>
    <button class="task-head" onClick=${onToggle} aria-expanded=${open}>
      <${Mark} s=${s}/>
      <span class="task-main"><span class="task-title">${t.title}</span><span class="task-sub"><span>${name(t.assignee)}</span><span class=${'state ' + s.tone}><${Roll} text=${s.now || s.text}/></span></span></span>
    </button>
    ${open && html`<div class="task-body">
      ${t.detail && html`<p>${t.detail}</p>`}
      ${t.note && html`<p class="note">${t.note}</p>`}
      ${t.result && html`<div class="result"><${Markdown} text=${t.result}/></div>`}
      <${Changed} t=${t} limit=${8}/>
      ${t.copy && html`<p class="faint copy-at">独立副本在 <span class="path">${t.copy.path}</span>${store.host && html`　<button class="link" onClick=${() => act('reveal', { id: t.id })}>打开</button>`}</p>`}
      ${rejecting ? html`<${Reply} focus=${true} ...${rejectWith(t)} danger=${true} onSend=${async text => { if (await reject(t, text)) setRejecting(false) }} onCancel=${() => setRejecting(false)}/>` : html`<div class="actions">
        ${t.status === 'review' && html`<button class="primary" disabled=${t.merging} onClick=${() => approve(t)}>${t.merging ? '正在合并…' : '通过'}</button><button disabled=${t.merging} onClick=${() => setRejecting(true)}>打回</button>`}
        ${!live && t.status !== 'done' && t.changes?.length > 0 && html`<button class="quiet" disabled=${t.merging} onClick=${() => discard(t)}>不要了</button>`}
        ${card && html`<button class="primary" onClick=${jump}>去处理</button>`}
        ${!live && !card && (t.status === 'todo' || t.status === 'waiting') && html`<button onClick=${() => act('startTask', { id: t.id })}>开始</button>`}
        ${!live && (t.status === 'todo' || t.status === 'waiting') && html`<button onClick=${() => act('approveTask', { id: t.id })}>标为完成</button>`}
        ${live && html`<button onClick=${() => act('stopTask', { id: t.id })}>停止</button>`}
      </div>`}
      ${t.merged?.map((old,i) => html`<details key=${old.id || i} class="task-archive">
        <summary>${old.num ? '已合并 #' + old.num : '补充结果'} · ${old.title}</summary>
        <p class="muted">${old.creator === 'user' ? '你' : name(old.creator)} · ${time(old.created)}</p>
        ${old.detail && html`<p>${old.detail}</p>`}
        ${old.note && html`<p>${old.note}</p>`}
        ${old.result && html`<${Markdown} text=${old.result}/>`}
        ${old.lastRun && html`<button class="link" onClick=${() => set({modal:{type:'log',runId:old.lastRun}})}>查看原执行过程</button>`}
      </details>`)}
      <div class="task-foot"><span>#${t.num}　${t.creator === 'user' ? '你' : name(t.creator)}建于 ${time(t.created)}</span>
        ${t.lastRun && html`<button class="quiet" onClick=${() => set({ modal: { type: 'log', runId: t.lastRun, live: !!live } })}>过程</button>`}
        <button class="quiet" onClick=${remove}>删除</button></div>
    </div>`}
  </div>`
}

function NewTask({ c, onDone }) {
  const [title, setTitle] = useState('')
  const [detail, setDetail] = useState('')
  const [assignee, setAssignee] = useState(c.leader || c.members[0])
  const field = useFocus()
  const submit = async e => {
    e.preventDefault()
    const made = title.trim() && await act('createTask', { chatId: c.id, title, detail, assignee })
    if (!made) return
    onDone()
    if (made.existing) {
      toast(`已经有同样的任务 #${made.num}，没有重复建`, 'note')
      set({ task: made.id })
    }
  }
  return html`<form class="new-task" onSubmit=${submit}>
    <input ref=${field} class="bare" placeholder="要做什么" value=${title} onInput=${e => setTitle(e.target.value)}/>
    <textarea class="bare" rows="2" placeholder="说明和验收标准（选填）" value=${detail} onInput=${e => setDetail(e.target.value)}></textarea>
    <div class="pick-one">${c.members.filter(bot).map(id => html`<button type="button" aria-pressed=${id === assignee} title=${'交给' + name(id)} onClick=${() => setAssignee(id)}><${Avatar} id=${id} size=${24}/>${id === assignee && html`<span>${name(id)}</span>`}</button>`)}</div>
    <div class="actions"><button class="primary" disabled=${!title.trim()}>开工</button><button type="button" class="quiet" onClick=${onDone}>取消</button></div>
  </form>`
}

function Tasks({ c }) {
  const [open, setOpen] = useState(null)
  const [adding, setAdding] = useState(false)
  const top = useRef()
  useAutoHeight(top)
  const tasks = store.state.tasks.filter(t => t.chatId === c.id).sort((a, b) => b.num - a.num)
  const tone = new Map(tasks.map(t => { const s = taskState(t); return [t.id, s.key === 'dropped' ? 'ok' : s.tone] }))
  // 从别处点过来的，直接展开那一个。
  const target = store.task
  useEffect(() => {
    if (!target) return
    setOpen(target)
    set({ task: null })
    setTimeout(() => document.getElementById('task-' + target)?.scrollIntoView({ block: 'nearest', behavior: 'smooth' }), 420)
  }, [target])
  const groups = [['ask', '等你'], ['run', '进行中'], ['', '待办'], ['ok', '完成']].map(([k, label]) => [k, label, tasks.filter(t => tone.get(t.id) === k)])
  return html`<div class="panel-body">
    <div ref=${top}>${adding ? html`<${NewTask} c=${c} onDone=${() => setAdding(false)}/>` : html`<button class="add" onClick=${() => setAdding(true)}><${Icon} name="plus" size=${16}/>新建任务</button><${AddRoutine} c=${c}/>`}</div>
    <${Routines} c=${c}/>
    ${!tasks.length && !adding && !store.state.routines?.some(r => r.chatId === c.id) && html`<p class="blank">要花时间的事会出现在这里。</p>`}
    ${groups.map(([k, label, list]) => html`<section key=${label} class=${'group' + (list.length ? '' : ' none')} aria-label=${label}>
      ${list.length > 0 && html`<h4>${label}<span>${list.length}</span></h4>`}
      <${Items} items=${list} render=${t => html`<${Task} t=${t} open=${open === t.id} onToggle=${() => setOpen(open === t.id ? null : t.id)}/>`}/>
    </section>`)}
  </div>`
}

// Forget 让成员忘掉这个聊天里上面的对话，不删记录。
function Forget({ c }) {
  const go = async () => {
    if (await confirm('忘掉上面的对话', '成员从头开始，不再带着上面说过的。聊天记录和记忆都保留，正在做的事会停下。', '忘掉')) act('newTopic', { chatId: c.id })
  }
  return c.lastSeq > 0 && html`<div class="links"><button onClick=${go}>让${c.kind === 'dm' ? '它' : '大家'}忘掉上面的对话<${Icon} name="fresh" size=${15}/></button></div>`
}

// Looking 是「主动看一圈」的开关和上次的结果。
function Looking({ id }) {
  const l = store.state.looks?.find(x => x.botId === id) || {}
  const [busy, setBusy] = useState(false)
  const working = busy || l.busy
  const look = async () => {
    setBusy(true)
    const out = await act('look', { id })
    setBusy(false)
    if (out) toast(out.found ? `提了 ${out.found} 条建议` : '看了一圈，没什么要提的', 'ok')
  }
  const last = working ? '正在看…' : l.problem ? `上次没看成：${l.problem}` : l.at ? `${time(l.at)} 看过，${l.found ? `提了 ${l.found} 条` : '没什么要提的'}` : ''
  return html`<div class="looking">
    <div class="set"><span>主动看一圈<small>白天闲着时看看项目，提几条建议。只看不改，一天最多三次。</small></span><${Toggle} label="主动看一圈" on=${l.on} onChange=${yes => act('setLook', { id, yes })}/></div>
    <div class="look-now"><small role="status">${last}</small><span class="spacer"></span><button class="quiet" disabled=${working} onClick=${look}>现在看</button></div>
  </div>`
}

function Info({ c }) {
  const b = c.kind === 'dm' && bot(c.members[0])
  const [files, setFiles] = useState(null)
  const notices = store.messages[c.id]?.length
  useCatalog(b?.backend, !!b?.model)
  useEffect(() => {
    if (b) act('botFiles', { id: b.id }).then(f => f && setFiles(f))
    else setFiles(null)
  }, [c.id, notices, store.modal])
  if (b) {
    const open = tab => () => set({ modal: { type: 'bot', id: b.id, tab } })
    return html`<div class="panel-body info">
      <div class="portrait"><${Avatar} id=${b.id} size=${84} mood=${moodOf(b.id)} live=${true} watch=${true}/><h3>${b.name}</h3><p>${b.intro}</p></div>
      <div class="links">
        <button onClick=${open('profile')}>资料<span>${brainText(b, true)}</span><${Icon} name="right" size=${14}/></button>
        <button onClick=${open('soul')}>人格<${Icon} name="right" size=${14}/></button>
        <button onClick=${open('memory')}>记忆<span>${files?.memory?.trim() ? files.memory.trim().split('\n').filter(l => /^\s*[-*]/.test(l)).length + ' 条' : '还没有'}</span><${Icon} name="right" size=${14}/></button>
        <button onClick=${open('skills')}>技能<span>${files?.skills?.length ? files.skills.length + ' 个' : '还没有'}</span><${Icon} name="right" size=${14}/></button>
        <button onClick=${() => set({ modal: { type: 'works', botId: b.id } })}>成果<${Icon} name="right" size=${14}/></button>
        ${store.host && html`<button onClick=${() => act('reveal', { id: b.id })}>打开文件夹<${Icon} name="right" size=${14}/></button>`}
      </div>
      ${!store.phone && html`<${Looking} id=${b.id}/><${Forget} c=${c}/>`}
      <p class="faint path">${b.workdir}</p>
    </div>`
  }
  const clearHistory = async () => {
    const scope = c.parent ? '这个话题' : '本群主会话'
    if (!await confirm('清空聊天记录', `永久删除「${c.name}」的全部消息？只清空${scope}，保留群成员、任务、成果和其他话题。此操作无法撤销。`, '清空', true)) return
    if (await act('clearGroupHistory', { chatId: c.id, before: c.lastSeq })) toast('聊天记录已清空', 'ok')
  }
  const remove = async () => {
    if (await confirm('解散群聊', `解散「${c.name}」？群里的聊天记录和任务会删掉，成员不受影响。`, '解散', true)) act('deleteGroup', { id: c.id })
  }
  return html`<div class="panel-body info">
    ${c.members.filter(bot).map(id => html`<button class="member" key=${id} onClick=${() => set({ modal: { type: 'bot', id, tab: 'profile' } })}>
      <${Avatar} id=${id} size=${34} mood=${moodOf(id)} live=${true} watch=${true}/>
      <span><b>${bot(id).name}</b><small>${id === c.leader ? '牵头 · ' : ''}${bot(id).intro}</small></span>
    </button>`)}
    <div class="links">
      <button onClick=${() => set({ panel: 'activity' })}>工作动态<${Icon} name="right" size=${14}/></button>
      <button onClick=${() => set({ modal: { type: 'works', chatId: c.id } })}>这里的成果<${Icon} name="right" size=${14}/></button>
      ${!store.phone && html`<button disabled=${!c.lastSeq} onClick=${clearHistory}>清空聊天记录<${Icon} name="right" size=${14}/></button>`}
    </div>
    ${!store.phone && html`<div class="actions"><button onClick=${() => set({ modal: { type: 'group', id: c.parent || c.id } })}>编辑群聊</button>${!c.parent && html`<button class="quiet" onClick=${remove}>解散</button>`}</div>
    <${Forget} c=${c}/>`}
    <p class="faint">不点名时由牵头的回答；@名字 找某一个，@所有人 每个都回答。</p>
  </div>`
}

export function Panel({ c, kind }) {
  if (kind === 'activity' && c.kind === 'group') return html`<${ActivityPanel} c=${c} key=${c.id}/>`
  return html`<aside class="panel"><div class="panel-in">
    <header class="top">
      <${Segments} label="面板" value=${kind} options=${[['tasks', '任务'], ['info', '详情']]} onChange=${panel => set({ panel })}/>
      <span class="spacer"></span>
      <button class="tool" aria-label="收起" onClick=${() => set({ panel: null })}><${Icon} name="close"/></button>
    </header>
    ${kind === 'tasks' ? html`<${Tasks} key=${'t' + c.id} c=${c}/>` : html`<${Info} key=${'i' + c.id} c=${c}/>`}
  </div></aside>`
}
