// 电脑设置里的「手机」：扫码绑定、看绑了哪些、断开。
import { html, useState, useEffect } from '../vendor/preact-htm.js'
import { act, toast } from './store.js'
import { Icon, Toggle, confirm, time } from './ui.js'
import { Presence } from './motion.js'

export function Phones() {
  const [list, setList] = useState(null)
  const [code, setCode] = useState(null)
  const [busy, setBusy] = useState(false)
  const [awake, setAwake] = useState(true)
  const look = async () => {
    const s = await act('phones')
    if (!s) return
    setList(s.phones)
    setAwake(s.awake)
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
    <p class="faint">只有绑定过的手机能连，数据在手机和电脑之间直接走，不经过别的服务器。手机上不能改 bot、工作目录、账号和授权。</p>
  </div>`
}
