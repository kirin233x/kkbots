// 新建 bot 的全屏页：先看见它，再给它名字。建好后它飞进自己的会话。
import { html, useState, useRef, useEffect, useLayoutEffect } from '../vendor/preact-htm.js'
import { store, set, act, bot, chat, select, toast } from './store.js'
import { Icon, Toggle, useForm } from './ui.js'
import { Brain, Folder, brainText } from './brain.js'
import { Avatar, noticeTyping, palette, shapes, tint, formOf } from './shape.js'
import { Glide, animate, calm, ease, lastPress, useAutoHeight } from './motion.js'

// 自带的模板，开一次页面拿一次就够。
let templates = []

// readPack 让用户挑一个导出的 bot，读成 base64。
const readPack = file => new Promise((ok, no) => {
  const r = new FileReader()
  r.onload = () => ok(r.result.slice(r.result.indexOf(',') + 1))
  r.onerror = () => no(r.error)
  r.readAsDataURL(file)
})

// Brings 说清照着它建会带来什么。
function Brings({ from, memory, setMemory }) {
  const parts = [
    from.skills.length && `会「${from.skills.map(s => s.name).join('」「')}」`,
    from.routines.length && `定时：${from.routines.join('；')}（先关着）`,
  ].filter(Boolean)
  return html`<div class="brings">
    ${from.data && html`<details><summary>看看它的人格</summary><pre>${from.soul || '没写'}</pre></details>`}
    ${parts.length > 0 && html`<p>${parts.join(' · ')}</p>`}
    ${from.dropped > 0 && html`<p>有 ${from.dropped} 行像密钥，没有带进来</p>`}
    ${from.memory > 0 && html`<label class="set"><span>带上它的 ${from.memory} 条记忆</span><${Toggle} label="带上记忆" on=${memory} onChange=${setMemory}/></label>`}
  </div>`
}

// Looks 选形状和颜色，编辑资料时也用。
export function Looks({ form, setForm }) {
  const now = formOf(form)
  return html`<div class="looks">
    <div class="forms" role="radiogroup" aria-label="形状"><${Glide}/>${shapes.map((s, i) => html`<button type="button" role="radio" aria-checked=${s === now} aria-label=${`形状 ${i + 1}`} data-on=${s === now}
      onClick=${() => setForm(f => ({ ...f, avatar: 'shape:' + s }))}><${Avatar} info=${{ avatar: 'shape:' + s, color: form.color }} size=${30}/></button>`)}</div>
    <div class="inks" role="radiogroup" aria-label="颜色">${palette.map((c, i) => html`<button type="button" role="radio" aria-checked=${tint(form.color) === tint(c)} aria-label=${c === 'ink' ? '墨色' : `颜色 ${i + 1}`} style=${`--c:${tint(c)}`}
      onClick=${() => setForm(f => ({ ...f, avatar: 'shape:' + formOf(f), color: c }))}></button>`)}</div>
  </div>`
}

const wait = ms => new Promise(r => setTimeout(r, ms))

export function Create() {
  const taken = new Set(store.state.bots.map(formOf))
  const { form, setForm, bind, busy, setBusy } = useForm({
    name: '', avatar: 'shape:' + (shapes.find(s => !taken.has(s)) || shapes[store.state.bots.length % shapes.length]), color: palette.find(c => !store.state.bots.some(b => tint(b.color) === c)) || palette[store.state.bots.length % palette.length], intro: '',
    backend: (store.state.backends.find(b => b.found) || store.state.backends[0]).id, model: '', effort: '', workdir: store.state.bots[0]?.workdir || '',
  })
  const [template, setTemplate] = useState(null)
  const [memory, setMemory] = useState(false)
  const [list, setList] = useState(templates)
  const picker = useRef()
  useEffect(() => { if (!templates.length) act('templates').then(t => { if (Array.isArray(t)) setList(templates = t) }) }, [])
  const [more, setMore] = useState(false)
  const [oops, setOops] = useState(false)
  const root = useRef(), face = useRef(), title = useRef(), extra = useRef(), gifts = useRef()
  useAutoHeight(extra)
  useAutoHeight(gifts)

  // 从点下去的地方铺开。
  useLayoutEffect(() => {
    const p = lastPress() || { x: innerWidth / 2, y: innerHeight / 2 }
    const r = Math.hypot(Math.max(p.x, innerWidth - p.x), Math.max(p.y, innerHeight - p.y))
    root.current.style.setProperty('--from', `${p.x}px ${p.y}px`)
    animate(root.current, [{ clipPath: `circle(0px at ${p.x}px ${p.y}px)` }, { clipPath: `circle(${r}px at ${p.x}px ${p.y}px)` }], 620, ease.glide)
    title.current.focus({ preventScroll: true })
  }, [])

  // 模板的字一个个打进去。
  const typing = useRef(0)
  const use = async t => {
    const me = ++typing.current
    setTemplate(t)
    setForm(f => ({ ...f, avatar: t.avatar || f.avatar, color: t.color || f.color, name: '', intro: '', ...(t.backend ? { backend: t.backend, model: t.model, effort: t.effort } : {}) }))
    for (const key of ['name', 'intro']) {
      const text = key === 'name' ? t.name : t.intro
      if (!calm()) for (let i = 1; i <= text.length; i++) {
        await wait(key === 'name' ? 70 : 28)
        if (typing.current !== me) return
        setForm(f => ({ ...f, [key]: text.slice(0, i) }))
      }
      else setForm(f => ({ ...f, [key]: text }))
    }
  }
  const load = async file => {
    if (!file) return
    if (file.size > 24 << 20) return toast('这个文件太大了')
    const data = await readPack(file).catch(() => '')
    const out = await act('inspectBot', { data })
    if (out) { setMemory(false); use({ ...out, data }) }
  }
  const field = key => ({ ...bind(key), onInput: e => { typing.current++; bind(key).onInput(e); noticeTyping(e.target) } })

  const save = async e => {
    e.preventDefault()
    const label = form.name.trim()
    if (!label || busy) return
    typing.current++
    setBusy(true)
    const made = { ...form, name: label, intro: form.intro.trim() }
    const out = template?.data ? await act('importBot', { data: template.data, bot: made, yes: memory }) : await act('createBot', { bot: made, name: template?.key || '' })
    if (!out) {
      setBusy(false)
      setOops(true)
      setTimeout(() => setOops(false), 700)
      title.current.select()
      animate(face.current, [0, -9, 8, -5, 3, 0].map(x => ({ transform: `translateX(${x}px)` })), 420, 'ease-out')
      return
    }
    // 等应用把新 bot 推过来，再一起切过去。
    for (let i = 0; i < 40 && !(bot(out.id) && chat('dm-' + out.id)); i++) await wait(40)
    store.flight = { botId: out.id, at: performance.now() }
    select('dm-' + out.id)
    set({ create: null })
  }

  return html`<div class="create" ref=${root} role="dialog" aria-modal="true" aria-label="新建 bot">
    <button class="tool leave" aria-label="关闭" title="关闭（Esc）" onClick=${() => set({ create: null })}><${Icon} name="close"/></button>
    <form class="birth" onSubmit=${save}>
      <div class="big" ref=${face}><${Avatar} info=${form} size=${148} live=${true} watch=${true} mood=${oops ? 'oops' : busy ? 'think' : 'idle'}/></div>
      <input class="name" ref=${title} maxlength="20" placeholder="叫什么？" aria-label="名字" autocomplete="off" spellcheck="false" ...${field('name')}/>
      <input class="intro" placeholder="一句话说清它擅长什么" aria-label="一句话简介" autocomplete="off" ...${field('intro')}/>
      <${Looks} form=${form} setForm=${setForm}/>
      <div class="starts"><span>从现成的开始</span>${list.map(t => html`<button type="button" aria-pressed=${template === t} title=${t.intro} onClick=${() => use(t)}>${t.name}</button>`)}
        <button type="button" aria-pressed=${!!template?.data} title="导入别人导出的 bot（.kkbot）" onClick=${() => picker.current.click()}>导入…</button>
        <input type="file" hidden ref=${picker} accept=".kkbot,.zip" onChange=${e => { load(e.target.files[0]); e.target.value = '' }}/></div>
      <div class="bringing" ref=${gifts}>${template && html`<${Brings} key=${template.key || template.name} from=${template} memory=${memory} setMemory=${setMemory}/>`}</div>
      <div class="extra" ref=${extra}>${more ? html`<div class="rows"><${Brain} form=${form} setForm=${setForm}/><${Folder} form=${form} setForm=${setForm} bind=${bind}/></div>` : html`<button type="button" class="quiet" onClick=${() => setMore(true)}>用 ${brainText(form)}${form.model ? '' : '，默认模型'}<${Icon} name="right" size=${14}/></button>`}</div>
      <button class="primary large" disabled=${busy || !form.name.trim()}>${busy ? '马上就好' : form.name.trim() ? `创建「${form.name.trim()}」` : '创建'}</button>
    </form>
  </div>`
}
