// 电脑设置里的「手机」：扫码绑定、看绑了哪些、断开。
import { html, useState, useEffect } from '../vendor/preact-htm.js'
import { act, toast } from './store.js'
import { Icon, Toggle, confirm, time } from './ui.js'
import { Presence } from './motion.js'

// Lock 是 iPhone 的锁屏通知：填苹果的推送密钥，由电脑直接发给苹果。
function Lock({ p, look }) {
  const [edit, setEdit] = useState(false)
  const [f, setF] = useState({})
  const [busy, setBusy] = useState(false)
  const open = () => { setF({ key: p.key, team: p.team, text: '', file: '' }); setEdit(true) }
  const pick = async e => {
    const x = e.target.files[0]
    e.target.value = ''
    if (!x) return
    if (x.size > 10000) return toast('要选 .p8 文件')
    const id = x.name.match(/AuthKey_([A-Z0-9]{10})/)?.[1]
    setF({ ...f, text: await x.text(), file: x.name, key: id || f.key })
  }
  const put = more => act('savePush', { text: f.text || '', name: f.key || p.key, title: f.team || p.team, yes: p.brief, ...more })
  const test = async () => { if (await act('testPush')) toast('发出去了，看看手机', 'ok'); look() }
  const save = async () => {
    setBusy(true)
    if (await put()) {
      setEdit(false)
      const s = await look()
      if (s?.push.ready) await test()
      else toast('存好了。等 iPhone 连上来登记', 'ok')
    }
    setBusy(false)
  }
  const drop = async () => { if (await confirm('关掉锁屏通知', '删掉存在这台电脑上的推送密钥。想再用要重新选文件。', '删掉', true)) { await act('dropPush'); look() } }
  if (edit) return html`<div class="lock-form">
    <h3>iPhone 锁屏通知</h3>
    <p class="muted">要有付费的苹果开发者账号。在开发者网站的 Keys 里新建一把密钥，勾上 APNs；让选环境时选 Sandbox & Production。下载的 .p8 文件只能下一次，留好。</p>
    <div class="set"><span>密钥文件<small>${f.file || (p.on ? '不换就不用选' : 'AuthKey_ 开头，.p8 结尾')}</small></span><label class="button">选文件<input type="file" accept=".p8" hidden aria-label="推送密钥文件" onChange=${pick}/></label></div>
    <label class="set"><span>密钥编号<small>Key ID，10 位</small></span><input class="bare" maxlength="10" placeholder="选文件后自动填" value=${f.key} onInput=${e => setF({ ...f, key: e.target.value })}/></label>
    <label class="set"><span>团队编号<small>Team ID，10 位，在开发者网站的 Membership 里</small></span><input class="bare" maxlength="10" value=${f.team} onInput=${e => setF({ ...f, team: e.target.value })}/></label>
    <div class="lock-foot"><button class="quiet" onClick=${() => setEdit(false)}>取消</button><button class="primary" disabled=${busy || !f.text && !p.on || !f.key || !f.team} onClick=${save}>${busy ? '正在试…' : '保存并发一条试试'}</button></div>
  </div>`
  if (!p.on) return html`<div class="set"><span>iPhone 锁屏通知<small>${p.problem || '锁屏久了也收得到。要付费的苹果开发者账号'}</small></span><button onClick=${open}>设置</button></div>`
  return html`<div class="set"><span>iPhone 锁屏通知<small class=${p.problem ? 'bad' : ''}>${p.problem || (p.ready ? `已打开，${p.ready} 台能收到` : '等 iPhone 连上来登记')}</small></span><button class="quiet" onClick=${test}>发一条试试</button><button class="quiet" onClick=${open}>改</button><button class="quiet" onClick=${drop}>关掉</button></div>
    <div class="set"><span>通知里写内容<small>${p.brief ? '只写「有事找你」' : '写是谁、什么事。通知经过苹果，苹果看得到这一句'}</small></span><${Toggle} label="通知里写内容" on=${!p.brief} onChange=${async yes => { await put({ yes: !yes }); look() }}/></div>`
}

export function Phones() {
  const [list, setList] = useState(null)
  const [code, setCode] = useState(null)
  const [busy, setBusy] = useState(false)
  const [awake, setAwake] = useState(true)
  const [push, setPush] = useState(null)
  const look = async () => {
    const s = await act('phones')
    if (!s) return
    setList(s.phones)
    setAwake(s.awake)
    setPush(s.push)
    return s
  }
  useEffect(() => { look() }, [])
  // 二维码亮着时看手机扫上了没有；收起来就作废。
  useEffect(() => {
    if (!code) { const t = setInterval(look, 5000); return () => clearInterval(t) }
    const t = setInterval(async () => {
      const s = await look()
      if (!s) return
      if (s.paired) { setCode(null); toast(`「${s.phones.find(p => p.id === s.paired)?.name || '手机'}」绑好了`, 'ok') }
      else if (!s.live) setCode({ ...code, dead: true })
    }, 1000)
    return () => { clearInterval(t) }
  }, [code])
  useEffect(() => () => { act('stopPairing') }, [])
  const open = async () => { setBusy(true); const c = await act('pairPhone'); setBusy(false); if (c) setCode(c) }
  const shut = () => { act('stopPairing'); setCode(null) }
  const remove = async p => {
    if (await confirm('断开手机', `断开「${p.name}」？它马上就连不上了，想再用要重新扫码。`, '断开', true)) { await act('removePhone', { id: p.id }); look() }
  }
  return html`<div class="phones">
    <${Presence}>${code && html`<div class="pairing">
      <div class=${'code' + (code.dead ? ' dead' : '')}><svg viewBox=${`-3 -3 ${code.size + 6} ${code.size + 6}`} role="img" aria-label="绑定二维码" shape-rendering="crispEdges"><rect x="-3" y="-3" width=${code.size + 6} height=${code.size + 6} fill="#fff"/><path d=${code.path} fill="#111"/></svg>
        ${code.dead && html`<button class="primary" onClick=${open}>换一个</button>`}</div>
      <div class="pair-how"><ol><li>手机装好 kkbots 并打开</li><li>按「扫码绑定」，对准左边</li></ol>
        <p class="faint">手机和电脑要在同一个 Wi-Fi，或者都开着 Tailscale。系统问要不要允许连入时，选允许。二维码 5 分钟内有效，只能用一次。</p>
        <button class="quiet" onClick=${shut}>收起</button></div>
    </div>`}</${Presence}>
    ${!code && html`<div class="set"><span>绑定手机<small>在手机上派活、点头、看成果</small></span><button class="primary" disabled=${busy} onClick=${open}>显示二维码</button></div>`}
    ${list?.map(p => html`<div class="set" key=${p.id}><${Icon} name="phone" size=${20}/><span>${p.name}<small>${p.online ? '正连着' : `上次连上是 ${time(p.seen)}`}</small></span><button class="quiet" onClick=${() => remove(p)}>断开</button></div>`)}
    ${list?.length > 0 && html`<div class="set"><span>插着电时别睡<small>电脑睡着了手机就连不上。合上盖子照样会睡</small></span><${Toggle} label="插着电时别睡" on=${awake} onChange=${yes => { setAwake(yes); act('stayAwake', { yes }) }}/></div>`}
    ${push && (push.on || list?.some(p => p.platform === 'ios')) && html`<${Lock} p=${push} look=${look}/>`}
    <p class="faint">只有绑定过的手机能连，数据在手机和电脑之间直接走，不经过别的服务器${push?.on ? '（锁屏通知除外，它经过苹果）' : ''}。手机上不能改 bot、工作目录、账号和授权。</p>
  </div>`
}
