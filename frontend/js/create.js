// 新建 bot 的全屏页：先看见它，再给它名字。建好后它飞进自己的会话。
import { html, useState, useRef, useLayoutEffect } from '../vendor/preact-htm.js'
import { store, set, act, bot, chat, select, backendName } from './store.js'
import { Icon, Segments, useForm } from './ui.js'
import { Avatar, noticeTyping, palette, shapes, tint, formOf } from './shape.js'
import { Glide, animate, calm, ease, lastPress, useAutoHeight } from './motion.js'

export const templates = [
  { key: '评审', shape: 'gem', color: '#9277e0', intro: '挑毛病，只看不改', soul: '# 评审\n\n挑毛病，只看不改。\n\n## 我怎么做事\n\n- 先读改动和相关代码，再下结论。\n- 按严重程度排：会出错的、有风险的、可以更好的。\n- 每条给出位置和理由。\n\n## 绝不\n\n- 不自己改代码。\n- 不为了凑数提无关紧要的意见。\n' },
  { key: '测试', shape: 'cookie', color: '#3a9fcd', intro: '写测试、复现问题', soul: '# 测试\n\n写测试、复现问题。\n\n## 我怎么做事\n\n- 先找到能稳定复现的步骤。\n- 测试结果如实报告，没跑过就说没跑过。\n\n## 绝不\n\n- 不为了让测试通过而改弱断言。\n' },
  { key: '产品', shape: 'bloom', color: '#e06d95', intro: '梳理需求、写验收标准', soul: '# 产品\n\n梳理需求、写验收标准。\n\n## 我怎么做事\n\n- 先问清谁用、解决什么问题。\n- 产出短的需求说明和可检查的验收标准。\n\n## 绝不\n\n- 不替用户做取舍，列出选项让用户定。\n' },
]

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

// Place 是后端、模型、工作目录。
export function Place({ form, setForm, bind }) {
  const pick = async () => {
    const out = await act('pickDirectory')
    if (out?.path) setForm(f => ({ ...f, workdir: out.path }))
  }
  return html`<div class="rows">
    <div class="set"><span>后端</span><${Segments} label="后端" value=${form.backend} options=${store.state.backends.map(b => [b, backendName(b)])} onChange=${v => setForm(f => ({ ...f, backend: v }))}/></div>
    <label class="set"><span>模型</span><input class="bare" placeholder="用后端默认的" ...${bind('model')}/></label>
    <label class="set"><span>工作目录</span><input class="bare" placeholder="默认目录" title=${form.workdir} ...${bind('workdir')}/>${store.host && html`<button type="button" class="quiet" onClick=${pick}>选择</button>`}</label>
  </div>`
}

const wait = ms => new Promise(r => setTimeout(r, ms))

export function Create() {
  const taken = new Set(store.state.bots.map(formOf))
  const { form, setForm, bind, busy, setBusy } = useForm({
    name: '', avatar: 'shape:' + (shapes.find(s => !taken.has(s)) || shapes[store.state.bots.length % shapes.length]), color: palette.find(c => !store.state.bots.some(b => tint(b.color) === c)) || palette[store.state.bots.length % palette.length], intro: '',
    backend: store.state.backends.includes('claude') ? 'claude' : store.state.backends[0], model: '', workdir: store.state.bots[0]?.workdir || '',
  })
  const [template, setTemplate] = useState(null)
  const [more, setMore] = useState(false)
  const [oops, setOops] = useState(false)
  const root = useRef(), face = useRef(), title = useRef(), extra = useRef()
  useAutoHeight(extra)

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
    setForm(f => ({ ...f, avatar: 'shape:' + t.shape, color: t.color, name: '', intro: '' }))
    for (const key of ['name', 'intro']) {
      const text = key === 'name' ? t.key : t.intro
      if (!calm()) for (let i = 1; i <= text.length; i++) {
        await wait(key === 'name' ? 70 : 28)
        if (typing.current !== me) return
        setForm(f => ({ ...f, [key]: text.slice(0, i) }))
      }
      else setForm(f => ({ ...f, [key]: text }))
    }
  }
  const field = key => ({ ...bind(key), onInput: e => { typing.current++; bind(key).onInput(e); noticeTyping(e.target) } })

  const save = async e => {
    e.preventDefault()
    const label = form.name.trim()
    if (!label || busy) return
    typing.current++
    setBusy(true)
    const soul = template ? template.soul.replace(/^# .*/, '# ' + label) : ''
    const out = await act('createBot', { bot: { ...form, name: label, intro: form.intro.trim(), model: form.model.trim() }, soul })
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
      <div class="starts"><span>从现成的开始</span>${templates.map(t => html`<button type="button" aria-pressed=${template === t} onClick=${() => use(t)}>${t.key}</button>`)}</div>
      <div class="extra" ref=${extra}>${more ? html`<${Place} form=${form} setForm=${setForm} bind=${bind}/>` : html`<button type="button" class="quiet" onClick=${() => setMore(true)}>后端、模型、工作目录</button>`}</div>
      <button class="primary large" disabled=${busy || !form.name.trim()}>${busy ? '马上就好' : form.name.trim() ? `创建「${form.name.trim()}」` : '创建'}</button>
    </form>
  </div>`
}
