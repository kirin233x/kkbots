// 额度、用量和多账号。
import { html, useState, useEffect } from '../vendor/preact-htm.js'
import { openExternal } from './api.js'
import { store, set, act, bot, toast } from './store.js'
import { Icon, ask, confirm } from './ui.js'
import { Avatar } from './shape.js'
import { openMenu } from './menu.js'

const gone = t => !t || t.startsWith('0001')

// left 说还要多久恢复。
function left(t) {
  const m = Math.round((new Date(t) - Date.now()) / 60000)
  if (m <= 0) return '马上恢复'
  if (m < 60) return `${m} 分钟后恢复`
  if (m < 48 * 60) return `${Math.round(m / 60)} 小时后恢复`
  return `${Math.round(m / 1440)} 天后恢复`
}

const many = n => n >= 1e8 ? (n / 1e8).toFixed(1) + ' 亿' : n >= 1e4 ? (n / 1e4).toFixed(n >= 1e6 ? 0 : 1) + ' 万' : String(n)

// 过了恢复时间的那段按用了零算。
const live = w => !gone(w.resets) && new Date(w.resets) < Date.now() ? { ...w, used: 0, resets: '' } : w

const level = used => used >= 95 ? 'out' : used >= 80 ? 'low' : ''

// QuotaTag 平时不出现，快用完了才在顶栏提醒。
export function QuotaTag({ ids }) {
  const all = [...new Set(ids.map(id => bot(id)?.backend))].flatMap(b => (store.state.quotas?.[b]?.windows || []).map(w => ({ ...live(w), b })))
  const worst = all.sort((a, b) => b.used - a.used)[0]
  if (!worst || worst.used < 80) return null
  const label = store.state.backends.find(b => b.id === worst.b)?.name
  return html`<button class=${'quota-tag ' + level(worst.used)} title=${`${label} ${worst.name}额度用了 ${Math.round(worst.used)}%${gone(worst.resets) ? '' : '，' + left(worst.resets)}`}
    onClick=${() => set({ modal: { type: 'settings', page: '额度与账号' } })}>${worst.name}额度 ${Math.round(worst.used)}%</button>`
}

function Meter({ w: raw }) {
  const w = live(raw), used = Math.round(w.used)
  return html`<div class="meter"><span>${w.name}</span>
    <div class=${'bar ' + level(w.used)} role="progressbar" aria-label=${w.name + '已用'} aria-valuenow=${used} aria-valuemin="0" aria-valuemax="100"><i style=${`width:${Math.max(used, 1)}%`}></i></div>
    <b>${used}%</b><small>${gone(w.resets) ? '' : left(w.resets)}</small></div>`
}

function SigningIn({ b, id, login }) {
  const [code, setCode] = useState('')
  const send = async e => { e.preventDefault(); if (await act('loginCode', { backend: b.id, id, text: code })) setCode('') }
  return html`<div class="signing">
    <p>在浏览器里登录，完成后这里会自动更新。${login.url ? html`没打开？<a href=${login.url} onClick=${e => { e.preventDefault(); openExternal(login.url) }}>点这里</a>` : ''}</p>
    <form onSubmit=${send}><input placeholder="网页给了验证码就贴到这里" aria-label="验证码" autocomplete="off" value=${code} onInput=${e => setCode(e.target.value)}/>
      ${code.trim() && html`<button class="primary">提交</button>`}<button type="button" class="quiet" onClick=${() => act('cancelLogin', { backend: b.id, id })}>不登录了</button></form>
  </div>`
}

function Logins({ b }) {
  const [list, setList] = useState(null)
  const reload = () => act('accounts', { id: b.id }).then(l => Array.isArray(l) && setList(l))
  const logins = store.state.logins || {}
  const mine = Object.keys(logins).filter(k => k.startsWith(b.id + '/'))
  useEffect(() => { reload() }, [store.state.settings.accounts?.[b.id], mine.map(k => k + logins[k].done).join()])
  const use = async a => { if (!a.active && await act('useAccount', { backend: b.id, id: a.id })) { delete store.catalogs[b.id]; act('quota', { id: b.id }) } }
  const sign = a => act('login', { backend: b.id, id: a.id })
  const add = async () => {
    const label = await ask('加一个账号', '叫什么，比如「公司」')
    const out = label && await act('saveAccount', { backend: b.id, name: label })
    if (out) { await reload(); act('login', { backend: b.id, id: out.id }) }
  }
  const more = a => [
    { text: a.who ? '重新登录' : '登录', run: () => sign(a) },
    { text: '改名', run: async () => { const label = await ask('给账号改名', '叫什么', a.name); if (label && await act('saveAccount', { id: a.id, backend: b.id, name: label })) reload() } },
    { text: '删除', danger: true, run: async () => { if (await confirm('删除账号', `删除「${a.name}」？会退出这个账号的登录。聊天记录不受影响。`, '删除', true) && await act('deleteAccount', { id: a.id })) reload() } },
  ]
  if (!list) return html`<p class="faint">正在看登录的是谁…</p>`
  return html`<div class="logins" role="radiogroup" aria-label=${b.name + ' 账号'}>
    ${list.map(a => {
      const l = logins[b.id + '/' + a.id]
      return html`<div key=${a.id} class="login"><div class="login-head">
        <button role="radio" aria-checked=${a.active} disabled=${!a.active && !a.who} onClick=${() => use(a)}><i></i><span>${a.name}<small>${a.problem || a.who || (l && !l.done ? '正在登录' : '还没登录')}</small></span></button>
        ${!a.who && !(l && !l.done) && html`<button class="quiet" onClick=${() => sign(a)}>登录</button>`}
        ${a.id && html`<button class="tool" aria-label=${`账号「${a.name}」的更多操作`} onClick=${e => openMenu(e, more(a))}><${Icon} name="more" size=${16}/></button>`}</div>
        ${l && !l.done && html`<${SigningIn} b=${b} id=${a.id} login=${l}/>`}
        ${l?.problem && html`<p class="muted">${l.problem}</p>`}</div>`
    })}
    <button class="quiet add-login" onClick=${add}><${Icon} name="plus" size=${14}/>加一个账号</button>
  </div>`
}

function Provider({ b }) {
  const q = store.state.quotas?.[b.id]
  const [busy, setBusy] = useState(false)
  const load = async yes => { setBusy(true); await act('quota', { id: b.id, yes }); setBusy(false) }
  useEffect(() => { if (b.metered) load(false) }, [])
  return html`<div class="provider" aria-label=${b.name}>
    <div class="provider-head"><h3>${b.name}</h3>${q?.plan && html`<small>${q.plan}</small>`}<span class="spacer"></span>
      ${b.metered && html`<button class="tool" disabled=${busy} aria-label=${`重新查 ${b.name} 的额度`} data-tip="重新查" onClick=${() => load(true)}><${Icon} name="fresh" size=${16}/></button>`}</div>
    ${q?.windows?.length ? q.windows.map(w => html`<${Meter} key=${w.name} w=${w}/>`) : b.metered && html`<p class="faint">${busy ? '正在查…' : q?.problem || '还没查到'}</p>`}
    ${b.accounts && html`<${Logins} b=${b}/>`}
  </div>`
}

export function Accounts() {
  const [used, setUsed] = useState(null)
  useEffect(() => { act('usage', {}).then(u => Array.isArray(u) && setUsed(u)) }, [])
  const list = store.state.backends.filter(b => b.found && (b.metered || b.accounts))
  const sum = t => t.in + t.out
  return html`<div class="accounts">
    ${list.map(b => html`<${Provider} key=${b.id} b=${b}/>`)}
    ${!list.length && html`<p class="faint">本机还没有能查额度的后端。</p>`}
    ${used?.length > 0 && html`<div class="provider"><div class="provider-head"><h3>每个 bot 用了多少</h3></div>
      <table class="spent"><thead><tr><th></th><th>今天</th><th>近 7 天</th></tr></thead><tbody>
      ${used.map(u => html`<tr key=${u.botId} title=${`近 7 天：读 ${many(u.week.in)}（其中缓存 ${many(u.week.cached)}），写 ${many(u.week.out)}`}><td><span><${Avatar} id=${u.botId} size=${20}/>${bot(u.botId)?.name}</span></td><td>${many(sum(u.today))}</td><td>${many(sum(u.week))}</td></tr>`)}
      </tbody></table><p class="faint">单位是 token，读和写加在一起。缓存里的也算，通常占大头，但便宜得多。</p></div>`}
    <p class="faint">登录由各家命令行自己保存，应用不读取密钥。正在干的活用完原来的账号，下一轮才换。</p>
  </div>`
}
