// 额度、用量和多账号。设置里的一页。
import { html, useState, useEffect } from '../vendor/preact-htm.js'
import { call, openExternal } from './api.js'
import { store, set, act, bot, useStore, changed } from './store.js'
import { Icon, ask, confirm } from './ui.js'
import { Avatar } from './shape.js'
import { openMenu } from './menu.js'

const gone = t => !t || t.startsWith('0001')
const clock = t => new Date(t).toTimeString().slice(0, 5)
const whole = t => new Date(t).toLocaleString('zh-CN', { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })

// 还要多久恢复。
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

// 用到八成提醒，九成五算用完。颜色和文字一起变，不只靠颜色。
const level = used => used >= 95 ? 'out' : used >= 80 ? 'low' : ''
const worry = used => used >= 95 ? '已经用完' : used >= 80 ? '快用完了' : ''

const metered = () => store.state.backends.filter(b => b.found && b.metered)

// 查额度这件事的界面状态：在不在查、上次什么时候查的。页头的按钮和页面共用。
const ui = { busy: false, at: 0 }
export async function refreshQuota() {
  if (ui.busy) return
  ui.busy = true
  changed()
  await Promise.all(metered().map(b => act('quota', { id: b.id, yes: true })))
  ui.at = Date.now()
  ui.busy = false
  changed()
}

// QuotaTools 是页头上的「刷新」和上次查的时间。
export function QuotaTools() {
  useStore()
  return html`<button class=${'quiet refresh' + (ui.busy ? ' spin' : '')} disabled=${ui.busy} aria-label="重新查额度" data-tip="重新查" onClick=${refreshQuota}>
    <${Icon} name="fresh" size=${15}/><span>${ui.busy ? '正在查…' : ui.at ? `更新于 ${clock(ui.at)}` : '刷新'}</span></button>`
}

// QuotaTag 平时不出现，快用完了才在顶栏提醒。
export function QuotaTag({ ids }) {
  const all = [...new Set(ids.map(id => bot(id)?.backend))].flatMap(b => (store.state.quotas?.[b]?.windows || []).map(w => ({ ...live(w), b })))
  const worst = all.sort((a, b) => b.used - a.used)[0]
  if (!worst || worst.used < 80) return null
  const label = store.state.backends.find(b => b.id === worst.b)?.name
  return html`<button class=${'quota-tag ' + level(worst.used)} title=${`${label} ${worst.name}额度用了 ${Math.round(worst.used)}%${gone(worst.resets) ? '' : '，' + left(worst.resets)}`}
    onClick=${() => set({ modal: { type: 'settings', page: '额度与账号' } })}>${worst.name}额度 ${Math.round(worst.used)}%</button>`
}

// 一根细条。底色和填充是同一种颜色的深浅，整根都看得出紧不紧张。
function Meter({ w: raw }) {
  const w = live(raw), used = Math.round(w.used)
  return html`<div class="meter"><div class=${'bar ' + level(w.used)} role="progressbar" aria-label=${w.name + '已用'} aria-valuenow=${used} aria-valuemin="0" aria-valuemax="100"><i style=${`width:${Math.max(used, 1)}%`}></i></div></div>`
}

// 最紧的那个窗口：大数字，下面一根条，再说什么时候恢复。
function Hero({ w: raw }) {
  const w = live(raw), used = Math.round(w.used)
  return html`<div class="quota-hero">
      <b>${used}<small>%</small></b>
      <div class="quota-tale"><span>${w.name}额度</span>
        <small class=${level(w.used)} title=${gone(w.resets) ? '' : whole(w.resets)}>${worry(w.used) ? worry(w.used) + '，' : ''}${gone(w.resets) ? '' : left(w.resets)}</small></div>
    </div>
    <div class="quota-big"><${Meter} w=${w}/></div>`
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
  return html`<div class="logins">
    <h4>账号</h4>
    ${!list && html`<p class="faint">正在看登录的是谁…</p>`}
    ${list && list.map(a => {
      const l = logins[b.id + '/' + a.id], signing = l && !l.done
      return html`<div key=${a.id} class="login">
        <div class="login-head">
          <button role="radio" aria-checked=${a.active} disabled=${!a.active && !a.who} onClick=${() => use(a)} title=${a.active ? '正在用这个账号' : a.who ? '换成这个账号' : ''}>
            <i></i><span><b>${a.name}</b><small>${a.problem || a.who || (signing ? '正在登录' : '还没登录')}</small></span></button>
          ${!a.who && !signing && html`<button class="quiet" onClick=${() => sign(a)}>登录</button>`}
          ${a.id && html`<button class="tool" aria-label=${`账号「${a.name}」的更多操作`} data-tip="更多" onClick=${e => openMenu(e, more(a))}><${Icon} name="more" size=${16}/></button>`}
        </div>
        ${signing && html`<${SigningIn} b=${b} id=${a.id} login=${l}/>`}
        ${l?.problem && html`<p class="muted login-problem">${l.problem}</p>`}
      </div>`
    })}
    <button class="add-login" onClick=${add}><${Icon} name="plus" size=${14}/>加一个账号</button>
  </div>`
}

// Provider 是一家的卡：额度在最上面，账号在下面。
function Provider({ b }) {
  const q = store.state.quotas?.[b.id]
  const windows = (q?.windows || []).slice().sort((x, y) => y.used - x.used) // 最紧的在前
  return html`<article class=${'quota' + (ui.busy ? ' busy' : '')} aria-label=${b.name}>
    <header class="quota-head"><h3>${b.name}</h3>${q?.plan && html`<small class="plan">${q.plan}</small>`}</header>
    ${b.metered && (windows.length
      ? html`${windows.map((w, i) => i ? html`<div class="quota-row" key=${w.name}><span>${w.name}</span><${Meter} w=${w}/><b>${Math.round(live(w).used)}%</b><small>${gone(w.resets) ? '' : left(w.resets)}</small></div>` : html`<${Hero} key=${w.name} w=${w}/>`)}`
      : html`<p class="quota-empty">${ui.busy && !q ? '正在查…' : q?.problem || '还没查到'}</p>`)}
    ${b.accounts && html`<${Logins} b=${b}/>`}
  </article>`
}

// 用量：每个 bot 今天和近 7 天用掉多少，用得多的在前，条子按最多的那个算长短。
function Spent({ used }) {
  const sum = t => t.in + t.out
  const total = k => used.reduce((n, u) => n + sum(u[k]), 0)
  const most = Math.max(1, ...used.map(u => sum(u.week)))
  return html`<section class=${'inset spent-in' + (ui.busy ? ' busy' : '')} aria-label="每个 bot 用了多少">
    <table class="spent"><thead><tr><th>每个 bot 用了多少</th><th></th><th>今天</th><th>近 7 天</th></tr></thead><tbody>
      ${used.map(u => html`<tr key=${u.botId}>
        <td><span><${Avatar} id=${u.botId} size=${22}/>${bot(u.botId)?.name}</span></td>
        <td class="share" title=${`近 7 天：读 ${many(u.week.in)}（其中缓存 ${many(u.week.cached)}），写 ${many(u.week.out)}`}><i style=${`width:${Math.max(2, sum(u.week) / most * 100)}%`}></i></td>
        <td>${many(sum(u.today))}</td><td>${many(sum(u.week))}</td></tr>`)}
    </tbody></table>
    <p class="inset-note">今天共 ${many(total('today'))}，近 7 天共 ${many(total('week'))}，单位是 token，读和写加在一起。缓存里的也算，通常占大头，但便宜得多。</p>
  </section>`
}

export function Accounts() {
  useStore()
  // 进来查一次，之后每分钟看一眼要不要重查（查过的两分钟内不重复查）。
  useEffect(() => {
    // 第一回查不到要说出来；之后在后台悄悄重查，不说。
    const load = async tell => {
      const ask = tell ? act : (m, a) => call(m, a).catch(() => {})
      await Promise.all(metered().map(b => ask('quota', { id: b.id, yes: false })))
      const u = await ask('usage', {})
      if (Array.isArray(u)) store.usage = u
      ui.at = Date.now()
      changed()
    }
    load(true)
    const timer = setInterval(() => load(false), 60000)
    return () => clearInterval(timer)
  }, [])
  const list = store.state.backends.filter(b => b.found && (b.metered || b.accounts))
  const used = store.usage
  return html`<div class="quota-grid">${list.map(b => html`<${Provider} key=${b.id} b=${b}/>`)}
      </div>
    ${!list.length && html`<div class="inset blank"><p>本机还没有能查额度的后端。</p><p class="faint">装好并登录 Claude Code、Codex 或 Antigravity 的命令行后，这里会显示各家还剩多少。</p></div>`}
    ${used?.length > 0 && html`<${Spent} used=${used}/>`}
    <p class="inset-note">登录由各家命令行自己保存，应用不读取密钥。正在干的活用完原来的账号，下一轮才换。</p>`
}
