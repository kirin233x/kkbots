// iPhone 应用的核心（mobile/ios/kkbots/Core）对着演示电脑走一遍。Linux 和 Mac 上装了 Swift 都能跑，不用模拟器。
//   node e2e/phone/native.js
const { spawn, execFileSync } = require('child_process'), fs = require('fs'), os = require('os'), path = require('path'), repo = path.join(__dirname, '..', '..')
const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kklive-')), bins = dir + '/bin'
const env = { KKBOTS_DEMO: '1', KKBOTS_DATA: dir + '/data', KKBOTS_WORKDIR: dir + '/work', KKBOTS_PHONE_ADDRS: '127.0.0.1', KKBOTS_WEB_TOKEN: 't' }
const run = (b, a, e, re) => new Promise((ok, no) => { const s = spawn(b, a, { env: { ...process.env, ...e } }); let o = ''; const f = d => { o += d; const m = o.match(re); if (m) ok([m[1], s]) }; s.stdout.on('data', f); s.stderr.on('data', f); setTimeout(() => no(Error(o)), 20000) })
const api = async m => (await (await fetch('http://127.0.0.1:18590/api/' + m, { method: 'POST', headers: { 'content-type': 'application/json', cookie: 'kkbots=t' }, body: JSON.stringify(api.b || {}) })).json()).data
;(async () => {
  execFileSync('go', ['build', '-o', bins + '/', '.', './mobile/dev'], { cwd: repo })
  const core = path.join(repo, 'mobile/ios/kkbots/Core'), swift = process.env.SWIFTC || 'swiftc'
  execFileSync(swift, ['-swift-version', '5', '-o', bins + '/native', ...fs.readdirSync(core).map(f => path.join(core, f)), path.join(__dirname, 'native/main.swift')], { stdio: 'inherit' })
  const pc = () => run(bins + '/kkbots', ['serve', '--port', '18590'], env, /(http:\S+token=\S+)/)
  let [, p] = await pc()
  const [url, dev] = await run(bins + '/dev', [dir + '/phone'], {}, /手机 (\S+)/)
  const { link } = await api('pairPhone'), u = new URL(url)
  await fetch(u.origin + '/link/pair', { method: 'POST', headers: { 'content-type': 'application/json', cookie: 'kkbots=' + u.searchParams.get('token') }, body: JSON.stringify({ link }) })
  const t = spawn(bins + '/native', [url]); t.stderr.pipe(process.stderr)
  t.stdout.on('data', async d => { process.stdout.write(d); d = String(d)
    if (/^KILL/m.test(d)) { p.kill(); setTimeout(async () => { [, p] = await pc() }, 4500) }
    if (/^REMOVE/m.test(d)) { api.b = { id: (await api('phones')).phones[0].id }; await api('removePhone') } })
  t.on('exit', code => { p.kill(); dev.kill(); process.exit(code ?? 1) })
})()
