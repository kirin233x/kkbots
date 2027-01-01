// 用哪个后端、什么模型、想多深。可选项都由后端报上来，这里不认识具体型号。
import { html, useState, useEffect, useRef } from '../vendor/preact-htm.js'
import { store, act, backendName, loadCatalog } from './store.js'
import { Icon, Segments } from './ui.js'
import { Glide, useAutoHeight } from './motion.js'

const levels = { none: '不想', off: '不想', minimal: '极少', low: '低', medium: '中', high: '高', xhigh: '很高', max: '最高', ultra: '极限', persistent: '不停' }
export const effortName = e => levels[e] || e

const find = (backend, id) => store.catalogs[backend]?.models?.find(m => m.id === id)

// brainText 是一行话，例如「Opus 5.6 · 高」。都用默认时只说后端。
export function brainText(b, short) {
  const model = b.model && (find(b.backend, b.model)?.name || b.model)
  return [(!short || !model) && backendName(b.backend), model, b.effort && '思考' + effortName(b.effort)].filter(Boolean).join(' · ')
}

// 只有名字要靠目录翻译时才去查。
export function useCatalog(backend, need = true) {
  useEffect(() => { if (need && backend) loadCatalog(backend) }, [backend, need])
  return store.catalogs[backend]
}

// Effort 是一排由矮到高的条，想得越深条越高。
function Effort({ value, model, onChange }) {
  const list = model?.efforts || []
  if (!list.length) return html`<span class="muted">这个模型不能调</span>`
  const at = list.indexOf(value)
  const usual = value ? -1 : list.indexOf(model.effort)
  return html`<span class="effort">
    <button type="button" class="usual" aria-pressed=${!value} onClick=${() => onChange('')}>默认</button>
    <span class="bars" role="radiogroup" aria-label="思考强度">${list.map((e, i) => html`<button type="button" role="radio" aria-checked=${e === value} aria-label=${effortName(e)} title=${effortName(e)}
      class=${i <= at ? 'on' : i <= usual ? 'soft' : ''} style=${`--h:${Math.round(30 + 70 * (i + 1) / list.length)}%`} onClick=${() => onChange(e === value ? '' : e)}><i></i></button>`)}</span>
    <span class="level">${value ? effortName(value) : model.effort ? effortName(model.effort) : '由模型定'}</span>
  </span>`
}

function Models({ backend, form, choose }) {
  const c = store.catalogs[backend]
  const [more, setMore] = useState(false)
  const [typed, setTyped] = useState('')
  const list = c.models.filter(m => more || !m.more || m.id === form.model)
  const rest = c.models.length - list.length
  return html`<div class="models" role="listbox" aria-label="模型"><${Glide}/>
    ${list.map(m => html`<button type="button" role="option" key=${m.id} aria-selected=${m.id === form.model} data-on=${m.id === form.model} onClick=${() => choose(m.id)}>
      <span>${m.name}</span><small>${m.note}</small>${m.id === form.model && html`<${Icon} name="check" size=${15}/>`}</button>`)}
    <div class="models-foot">
      ${rest > 0 && html`<button type="button" class="quiet" onClick=${() => setMore(true)}>还有 ${rest} 个旧型号</button>`}
      <input class="bare" placeholder="或者自己填型号，回车确定" aria-label="自己填型号" value=${typed} onInput=${e => setTyped(e.target.value)}
        onKeyDown=${e => { if (e.key === 'Enter') { e.preventDefault(); e.stopPropagation(); if (typed.trim()) choose(typed.trim()) } }}/>
    </div>
  </div>`
}

// Brain 是编辑资料和新建时共用的几行。
export function Brain({ form, setForm }) {
  const [open, setOpen] = useState(false)
  const box = useRef()
  useAutoHeight(box)
  const c = useCatalog(form.backend)
  const info = store.state.backends.find(b => b.id === form.backend)
  const ready = c?.models?.length > 0
  const model = find(form.backend, form.model) || (ready && { name: form.model, efforts: c.models[0].efforts, effort: '' })
  const choose = id => {
    const next = find(form.backend, id) || c.models[0]
    setForm(f => ({ ...f, model: id, effort: next.efforts.includes(f.effort) ? f.effort : '' }))
    setOpen(false)
  }
  const trouble = c?.error || c?.problem || (info && !info.found && !c ? `本机没找到 ${info.name}` : '')
  return html`<div class="brain" ref=${box}>
    <div class="set"><span>后端</span><${Segments} label="后端" value=${form.backend} options=${store.state.backends.map(b => [b.id, b.name])}
      onChange=${v => { if (v !== form.backend) { setOpen(false); setForm(f => ({ ...f, backend: v, model: '', effort: '' })) } }}/></div>
    ${trouble && html`<p class="trouble"><span>${trouble}</span><button type="button" class="quiet" disabled=${c?.loading} onClick=${() => loadCatalog(form.backend, true)}>重试</button></p>`}
    ${!trouble && !ready && html`<div class="set"><span>模型</span><span class="waiting">正在问 ${info?.name} 有哪些模型</span></div>`}
    ${ready && html`<div class="set"><span>模型</span><button type="button" class="pick" aria-expanded=${open} onClick=${() => setOpen(!open)}>${model.name || '默认'}<${Icon} name="right" size=${14}/></button></div>
      ${open && html`<${Models} backend=${form.backend} form=${form} choose=${choose}/>`}
      ${!(c.problem && !model.efforts.length) && html`<div class="set"><span>思考强度<small>想得越深越慢，也越费额度</small></span><${Effort} value=${form.effort} model=${model} onChange=${effort => setForm(f => ({ ...f, effort }))}/></div>`}`}
  </div>`
}

// Folder 是工作目录那一行。
export function Folder({ form, setForm, bind }) {
  const pick = async () => {
    const out = await act('pickDirectory')
    if (out?.path) setForm(f => ({ ...f, workdir: out.path }))
  }
  return html`<label class="set"><span>工作目录</span><input class="bare" placeholder="默认目录" title=${form.workdir} ...${bind('workdir')}/>${store.host && html`<button type="button" class="quiet" onClick=${pick}>选择</button>`}</label>`
}
