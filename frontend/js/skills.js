// 技能的列表和编辑。owner 空着表示大家共用的。
import { html, useState, useEffect } from '../vendor/preact-htm.js'
import { store, act, toast } from './store.js'
import { Icon, confirm } from './ui.js'
import { Items } from './motion.js'

const blank = '---\ndescription: 什么时候用它\n---\n\n## 步骤\n\n1. \n\n## 做成什么样\n\n\n## 绝不\n\n'

export function Skills({ owner = '' }) {
  const [list, setList] = useState(null)
  const [edit, setEdit] = useState(null) // { old, name, text }
  const [busy, setBusy] = useState(false)
  const load = async () => {
    const out = owner ? (await act('botFiles', { id: owner }))?.skills : await act('sharedSkills')
    if (Array.isArray(out)) setList(out)
  }
  useEffect(() => { load() }, [owner])
  const open = async s => {
    const out = await act('skill', { id: owner, name: s.name })
    if (out) setEdit({ old: s.name, name: s.name, text: out.text })
  }
  const run = async (method, body, done) => {
    setBusy(true)
    const ok = await act(method, { id: owner, ...body })
    setBusy(false)
    if (!ok) return
    toast(done, 'ok')
    setEdit(null)
    load()
  }
  const save = () => run('saveSkill', { file: edit.old, name: edit.name, text: edit.text }, '已保存')
  const share = async () => {
    if (await confirm('给大家用', `「${edit.old}」会变成共享技能，所有成员都能用，以后在「通识」里改。`, '给大家用')) run('shareSkill', { name: edit.old }, '大家都能用了')
  }
  const remove = async () => {
    if (await confirm('删除技能', `删除「${edit.old}」？文件夹挪到回收目录。`, '删除', true)) run('deleteSkill', { name: edit.old }, '已删除')
  }
  if (edit) return html`<div key="edit" class="skill-edit">
    <div class="skill-head"><button type="button" class="tool" aria-label="返回技能列表" onClick=${() => setEdit(null)}><${Icon} name="back"/></button>
      <input class="bare" autofocus maxlength="40" placeholder="技能叫什么" aria-label="技能名" value=${edit.name} onInput=${e => setEdit({ ...edit, name: e.target.value })}/></div>
    <textarea class="file" aria-label="技能内容" spellcheck="false" value=${edit.text} onInput=${e => setEdit({ ...edit, text: e.target.value })}></textarea>
    <div class="actions"><button class="primary" disabled=${busy || !edit.name.trim() || !edit.text.trim()} onClick=${save}>保存技能</button>
      ${edit.old && owner && html`<button disabled=${busy} onClick=${share}>给大家用</button>`}
      <span class="spacer"></span>${edit.old && html`<button class="quiet danger-text" disabled=${busy} onClick=${remove}>删除技能</button>`}</div>
  </div>`
  return html`<div key="list">
    <p class="muted">${owner ? '对它说「把刚才的做法存成技能」，或者自己写。用得上时它会先读再做。' : '所有成员都能用。bot 只能提议，要你点头才放进来。'}</p>
    ${list && html`<div class="skills"><${Items} items=${list.map(s => ({ ...s, id: s.name }))} render=${s => html`<button class="skill" onClick=${() => open(s)}><span><b>${s.name}</b><small>${s.summary || '没写什么时候用'}</small></span><${Icon} name="right" size=${14}/></button>`}/></div>`}
    ${list && !list.length && html`<p class="blank">还没有${owner ? '' : '共享'}技能。</p>`}
    <div class="actions"><button onClick=${() => setEdit({ old: '', name: '', text: blank })}>新建技能</button>
      ${owner && store.host && html`<button class="quiet" onClick=${() => act('reveal', { id: owner })}>打开文件夹</button>`}</div>
  </div>`
}
