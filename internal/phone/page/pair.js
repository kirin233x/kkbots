// 绑定页。扫码由手机系统做，扫到后应用调 kkPaired 说结果。
const $ = s => document.querySelector(s)
const say = text => { $('.say').textContent = text || ''; $('.say').hidden = !text }
const busy = on => { for (const b of document.querySelectorAll('.go')) b.disabled = on; $('#scan').textContent = on ? '正在绑定…' : '扫码绑定' }
const native = (what, more) => {
  const text = JSON.stringify({ do: what, ...more })
  if (window.webkit?.messageHandlers?.kk) window.webkit.messageHandlers.kk.postMessage(text)
  else if (window.kkNative) window.kkNative.postMessage(text)
  else return false
  return true
}
window.kkPairing = () => { say(''); busy(true) }
window.kkPaired = problem => { busy(false); if (problem) say(problem); else location.replace('/') }
$('#scan').onclick = () => { say(''); if (!native('scan')) { $('#by-hand').click() } }
$('#by-hand').onclick = () => { $('#by-hand').hidden = true; $('#scan').hidden = true; $('form').hidden = false; $('input').focus() }
$('form').onsubmit = e => { e.preventDefault(); window.kkPairing(); if (!native('pair', { link: $('input').value })) pairHere($('input').value) }
// 没有系统帮忙时（开发用）直接找本机的小服务。
async function pairHere(link) {
  const r = await fetch('/link/pair', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ link }) })
  const out = await r.json()
  window.kkPaired(out.ok ? '' : out.error)
}
if (new URLSearchParams(location.search).get('gone')) say('电脑那边断开了这台手机。想接着用就重新扫码。')
// iPhone 的键盘盖在页面上面，让出它的高度。
window.kkKeyboard = h => { document.body.style.paddingBottom = h + 'px'; if (h) document.activeElement?.scrollIntoView?.({ block: 'center' }) }
