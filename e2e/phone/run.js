// 手机走查：开一台演示用的「电脑」，拿手机去绑定它、用它。
//
//   node e2e/phone/run.js web       浏览器当手机（连接程序是真的，壳是假的）
//   node e2e/phone/run.js android   连着的安卓设备或模拟器，先装好 debug 版
//   node e2e/phone/run.js ios       iPhone 模拟器，先跑 scripts/build-ios.sh lib
//
// SHOTS 指定截图放哪。SLOW=2 放大等待时间。
const { chromium, devices, _android } = require('playwright')
const { spawn, execFileSync } = require('child_process')
const http = require('http'), crypto = require('crypto')
const fs = require('fs'), os = require('os'), path = require('path')

const kind = process.argv[2] || 'web', slow = +(process.env.SLOW || 1), repo = path.join(__dirname, '..', '..')
const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kkbots-phone-')), shots = process.env.SHOTS || dir
fs.mkdirSync(shots, { recursive: true })
const kids = []
let failed = 0
const ok = (what, v = true) => { console.log(`  ${v ? '✓' : '✗'} ${what}`); if (!v) failed++ }
const rest = ms => new Promise(r => setTimeout(r, ms * slow))
const run = (bin, args, env, re) => new Promise((resolve, reject) => {
  const s = spawn(bin, args, { env: { ...process.env, ...env } })
  kids.push(s)
  let out = ''
  const f = d => { out += d; s.out = out; const m = out.match(re); if (m) resolve([m[1], s]) }
  s.stdout.on('data', f)
  s.stderr.on('data', f)
  setTimeout(() => reject(Error(`${bin} 没起来：${out}`)), 20000 * slow)
})
const env = { KKBOTS_DEMO: '1', KKBOTS_DATA: path.join(dir, 'data'), KKBOTS_WORKDIR: path.join(dir, 'work'), KKBOTS_PHONE_ADDRS: kind === 'android' ? '10.0.2.2' : '127.0.0.1', KKBOTS_WEB_TOKEN: 'phone-token', KKBOTS_APNS: 'http://127.0.0.1:18491' }
const bins = path.join(dir, 'bin')
const pc = () => run(path.join(bins, 'kkbots'), ['serve', '--port', '18490'], env, /(http:\S+token=\S+)/)
const api = async (m, body = {}) => (await (await fetch('http://127.0.0.1:18490/api/' + m, { method: 'POST', headers: { 'content-type': 'application/json', cookie: 'kkbots=phone-token' }, body: JSON.stringify(body) })).json()).data
const until = async (what, f, ms = 15000) => { for (const end = Date.now() + ms * slow; Date.now() < end; await new Promise(r => setTimeout(r, 200))) if (await f()) return true; throw Error('等不到：' + what) }

// feel 看 iPhone 上逐帧记下来的位置：动画只该往一个方向走，来回就是「跳」。
function feel(file) {
  const text = fs.existsSync(file) ? fs.readFileSync(file, 'utf8') : ''
  let step = '', jumps = []
  for (const line of text.split('\n').filter(Boolean)) {
    console.log('    ' + line)
    if (line.startsWith('## ')) { step = line.slice(3); continue }
    const o = JSON.parse(line)
    if (step && step !== '完' && o.回头 && o.幅度 > 2) jumps.push(`${step}时${o.哪里}回头 ${o.回头} 次（${o.幅度} 点）`)
  }
  ok('iPhone 上没有来回跳' + (jumps.length ? '：' + jumps.join('；') : ''), text.includes('## 完') && !jumps.length)
}

// smooth 用真的触摸走几个动作，逐帧记位置：跟手、不回头、不和手指抢。从私聊里开始。
async function smooth(p) {
  const cdp = await p.context().newCDPSession(p)
  const touch = (type, x, y) => cdp.send('Input.dispatchTouchEvent', { type, touchPoints: type === 'touchEnd' ? [] : [{ x, y }] })
  const drag = async (x1, y1, x2, y2, steps = 14, gap = 12) => {
    await touch('touchStart', x1, y1)
    for (let i = 1; i <= steps; i++) { await touch('touchMove', x1 + (x2 - x1) * i / steps, y1 + (y2 - y1) * i / steps); await new Promise(r => setTimeout(r, gap)) }
    await touch('touchEnd')
  }
  // 记一段时间里某个东西的位置，返回走过的每一步和回头的次数。
  const watch = (sel, axis, ms) => p.evaluate(([sel, axis, ms]) => new Promise(done => {
    const t0 = performance.now(), out = []
    const f = t => { const e = document.querySelector(sel); if (e) out.push(Math.round(axis === 'scroll' ? e.scrollTop : e.getBoundingClientRect()[axis])); t - t0 < ms ? requestAnimationFrame(f) : done(out) }
    requestAnimationFrame(f)
  }), [sel, axis, ms * slow])
  const turns = list => { let n = 0, dir = 0; for (let i = 1; i < list.length; i++) { const d = Math.sign(list[i] - list[i - 1]); if (d && dir && d !== dir) n++; dir = d || dir } return n }
  const home = () => p.locator('.home:not([inert])').count()

  await rest(500)
  let path = watch('.sheet', 'x', 1100)
  await drag(6, 400, 330, 410)
  path = await path
  ok('从左边缘划回首页，一路不回头', await home() === 1 && turns(path) === 0 && path.some(x => x > 60 && x < 300))
  await p.tap('.talk:has(b:text-is("工作群"))')
  await rest(900)
  path = watch('.sheet', 'x', 1000)
  await drag(6, 400, 70, 402, 14, 30)
  path = await path
  ok('划一点点就松手，原样弹回', await home() === 0 && turns(path) === 1 && path.at(-1) === path[0])

  // 键盘：输入框和消息一起走，中途不回头，收起来回到原位。
  const at = () => p.evaluate(() => document.querySelector('.composer-wrap').getBoundingClientRect().y)
  const before = await at()
  for (const [h, what] of [[300, '升起'], [0, '收起']]) {
    path = Promise.all([watch('.composer-wrap', 'y', 700), watch('.column', 'y', 700)])
    await p.evaluate(h => kkKeyboard(h, 250), h)
    const [bar, column] = await path
    ok(`键盘${what}，输入框和消息都不抖`, turns(bar) === 0 && turns(column) === 0 && Math.abs(bar.at(-1) - (before - h)) < 2)
  }

  // 正在出字时手指往上翻，程序不能往回拽。
  await p.evaluate(() => { document.querySelector('.messages').scrollTop = 1e6 })
  await p.fill('.composer textarea', '@开发 来个慢活')
  await p.tap('.go:not([disabled])')
  await p.waitForSelector('.turn.live, .work-summary')
  await rest(300)
  path = watch('.messages', 'scroll', 1500)
  await drag(200, 250, 200, 480, 20, 16)
  path = await path
  path = path.slice(path.lastIndexOf(Math.max(...path))) // 手指动之前跟着新内容往下是对的
  ok('边出字边往上翻，不会被拽回去', turns(path) === 0 && path.at(-1) < path[0] - 100)
  await p.evaluate(id => document.querySelector('.halt, .go.stop')?.click())
  await rest(600)
  await p.locator('.unfold').tap()
  await p.waitForSelector('.home:not([inert])')
  await p.tap('.home-top [aria-label="设置"]')
  await rest(600)
  const head = await p.locator('.modal > header h2').boundingBox()
  await drag(head.x + 20, head.y + 10, head.x + 20, head.y + 330)
  await p.waitForSelector('.modal', { state: 'detached' })
  ok('弹窗往下拖就关掉', true)
  await p.tap('.talk:has(b:text-is("开发"))')
  await rest(500)
}

// 在一个已经打开绑定页的手机页面上走一遍。
async function walk(p, { bind, again, back }) {
  let n = 0
  const hit = sel => kind === 'android' ? p.click(sel) : p.tap(sel) // 连到安卓的网页视图时没有触摸
  const shot = async name => { await rest(600); await p.screenshot({ path: path.join(shots, `${kind}-${++n}-${name}.png`) }).catch(() => {}) }
  p.setDefaultTimeout(12000 * slow)
  p.on('pageerror', e => ok('页面报错：' + e.message, false))
  await p.waitForSelector('#scan')
  await shot('pair')
  const { link } = await api('pairPhone')
  await bind(link)
  await p.waitForSelector('.home')
  ok('绑上了，到首页')
  const list = (await api('phones')).phones
  ok('电脑上列出来', list.length === 1 && list[0].online)
  await shot('home')
  const send = async text => { await p.fill('.composer textarea', text); await hit('.go:not([disabled])') }
  await hit('.talk:has-text("工作群")')
  // 空聊天里弹键盘，输入框只往上走，不来回。
  if (kind === 'web') {
    await rest(700)
    const y = await p.evaluate(slow => new Promise(done => {
      const at = () => Math.round(document.querySelector('.composer-wrap').getBoundingClientRect().y), out = [at()], t0 = performance.now()
      kkKeyboard(300, 250)
      const f = t => { out.push(at()); t - t0 < 700 * slow ? requestAnimationFrame(f) : done(out) }
      requestAnimationFrame(f)
    }), slow)
    ok('空聊天里弹键盘，输入框不跳', y.every((v, i) => !i || v <= y[i - 1]) && y[0] - y.at(-1) === 300)
    await p.evaluate(() => kkKeyboard(0, 0))
  }
  await send('@开发 做个报告')
  await p.waitForSelector('.landed button:has-text("index.html")')
  await shot('chat')
  ok('群名放得下，下面说谁在忙', await p.evaluate(() => { const t = document.querySelector('.phone-title .title span'); return t.textContent === '工作群' && t.scrollWidth <= t.clientWidth && !!document.querySelector('.phone-sub').innerText.trim() }))
  ok('没有横着溢出', await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth && getComputedStyle(document.querySelector('.sheet')).transform === 'none'))
  await hit('.landed button:has-text("index.html")')
  const page = p.frameLocator('.page-view')
  await page.locator('#probe:has-text("应用")').waitFor()
  ok('网页成果能看，脚本连不到应用', (await page.locator('#probe').innerText()) === '连不上应用')
  ok('成果的样式表也在', (await page.locator('.bars i').first().evaluate(e => getComputedStyle(e).backgroundColor)) === 'rgb(68, 102, 238)')
  ok('成果里的脚本碰不到手机系统', await page.locator('body').evaluate(() => !window.kkNative && !window.webkit?.messageHandlers?.kk))
  await shot('work')
  await back()
  await p.waitForSelector('.modal', { state: 'detached' })
  ok('返回先关弹窗', await p.locator('.home[inert]').count() === 1)
  await p.locator('.composer input[type=file]').setInputFiles({ name: '要求.txt', mimeType: 'text/plain', buffer: Buffer.from('第一条') })
  await p.waitForSelector('.tray .pack:not(.busy)')
  await send('@开发 看附件')
  await p.waitForSelector('.turn.theirs:has-text("收到 1 个附件")')
  ok('附件传得过去')
  // 点一下消息露出引用、复制；引用后没点名就找写那条的人。
  const said = p.locator('.turn.theirs:has-text("收到 1 个附件")')
  await said.locator('.md').first()[kind === 'android' ? 'click' : 'tap']()
  await said.locator('.reply-to').waitFor()
  await rest(300)
  ok('点消息露出操作', await said.locator('.reply-to').isVisible() && await p.locator('.turn-tools').filter({ visible: true }).count() === 1)
  await said.locator('.reply-to')[kind === 'android' ? 'click' : 'tap']()
  ok('能引用', (await p.locator('.replying').innerText()).includes('收到 1 个附件'))
  await hit('.replying .tool')
  await hit('.top [aria-label="更多"]')
  await p.waitForSelector('.menu.floating')
  await rest(400)
  ok('菜单不出界', await p.locator('.menu.floating').evaluate(e => { const r = e.getBoundingClientRect(); return r.left >= 0 && r.right <= innerWidth }))
  await hit('.menu.floating button:has-text("工作动态")')
  await p.waitForSelector('.work-panel')
  await shot('activity')
  await back()
  await p.waitForSelector('.work-panel', { state: 'detached' })
  ok('工作动态能看，返回回到聊天', await p.locator('.home[inert]').count() === 1)
  await send('@开发 推送一下')
  await p.waitForSelector('.k-permission')
  ok('手机上没有「总是允许」', await p.locator('button:has-text("总是允许")').count() === 0)
  await back()
  await p.waitForSelector('.home:not([inert])')
  await p.waitForSelector('.need-you')
  await shot('needs')
  await hit('.need-you')
  await hit('button:has-text("允许这一次")')
  // 授权卡消失只说明已经点头。等演示操作结束后再断网，避免重启恢复时又在等待上次的授权。
  await until('电脑上继续干完', async () => {
    const { state } = await api('state')
    return !state.cards.length && !state.runs.length
  })
  ok('首页点头，电脑上继续')
  await back()
  await p.waitForSelector('.home:not([inert])')
  // 从首页查找，点了要真的进到那个聊天。
  await hit('.home-top [aria-label="查找"]')
  await p.fill('.modal input', '附件')
  await p.waitForSelector('.hit')
  ok('查找里没有手机用不了的', await p.locator('.found button:has-text("新建")').count() === 0)
  await hit('.hit')
  await p.waitForSelector('.home[inert]')
  await p.waitForSelector('.sheet [data-found]')
  await p.waitForSelector('.modal.palette', { state: 'detached' })
  ok('从首页查找能定位到消息，不自动弹出键盘', await p.evaluate(() => !document.activeElement.matches('textarea, input')))
  await back()
  await p.waitForSelector('.home:not([inert])')
  await hit('.talk:has(b:text-is("开发"))')
  await hit('.top [aria-label="更多"]')
  await hit('.menu.floating button:has-text("详情")')
  await hit('.links button:has-text("人格")')
  await p.waitForSelector('.tab-page.read .md')
  ok('成员资料只能看', await p.locator('.modal :is(textarea, button:has-text("保存"), button:has-text("删除"))').count() === 0)
  for (let i = 0; i < 3; i++) { await back(); await rest(600) }
  await p.waitForSelector('.home:not([inert])')
  const denied = await p.evaluate(async () => (await (await fetch('/api/saveSettings', { method: 'POST', headers: { 'content-type': 'application/json' }, body: '{}' })).json()).error)
  ok('改设置要在电脑上', denied === '这个要在电脑上改')

  kids[0].kill()
  await p.waitForSelector('.home .offline-bar')
  ok('电脑不在时说清楚')
  await shot('offline')
  await p.reload()
  await p.waitForSelector('.lost')
  await shot('lost')
  kids[0] = (await pc())[1]
  await hit('.lost .primary')
  await p.waitForSelector('.home')
  ok('电脑回来接着用，不用重新绑')
  if (again) p = await again(p) || p
  await api('removePhone', { id: list[0].id })
  await p.waitForSelector('text=电脑那边断开了这台手机')
  ok('电脑上断开，手机马上知道')
}

const phones = {
  async web() {
    execFileSync('go', ['build', '-o', bins + '/', './mobile/dev'], { cwd: repo })
    const [url, dev] = await run(path.join(bins, 'dev'), [path.join(dir, 'phone')], { KKBOTS_DEV_PUSH: 'ab'.repeat(32) }, /手机 (\S+)/)
    const b = await chromium.launch(), p = await (await b.newContext({ ...devices['iPhone 15'] })).newPage()
    await p.goto(url)
    await walk(p, {
      back: () => p.goBack(),
      bind: async link => { await p.tap('#scan'); await p.fill('input', link); await p.tap('form .go') },
      again: async () => {
        ok('通知送到手机', /通知 decide/.test(dev.out) && /通知 done/.test(dev.out))
        await p.tap('.talk:has(b:text-is("开发"))')
        await p.waitForSelector('.phone-title .title span:text-is("开发")')
        await p.fill('.composer textarea', '你好')
        await p.tap('.go')
        await p.waitForSelector('.turn.theirs')
        await p.evaluate(() => {
          const el = [...document.querySelectorAll('.turn.theirs')].pop(), r = el.getBoundingClientRect(), y = r.top + 20
          const fire = (type, x) => { const t = new Touch({ identifier: 1, target: el, clientX: x, clientY: y }); el.dispatchEvent(new TouchEvent(type, { touches: type === 'touchend' ? [] : [t], changedTouches: [t], bubbles: true })) }
          fire('touchstart', 300); fire('touchmove', 260); fire('touchmove', 210); fire('touchend', 210)
        })
        await p.waitForSelector('.replying')
        ok('往左划就是回复')
        await smooth(p)
        // 锁屏通知：在电脑的设置里选密钥，假的苹果收到一条。
        const apple = []
        const srv = http.createServer((q, r) => { let t = ''; q.on('data', d => { t += d }); q.on('end', () => { apple.push(t); r.end() }) }).listen(18491, '127.0.0.1')
        const key = crypto.generateKeyPairSync('ec', { namedCurve: 'P-256' }).privateKey.export({ type: 'pkcs8', format: 'pem' })
        const d = await (await b.newContext({ viewport: { width: 1180, height: 760 } })).newPage()
        d.setDefaultTimeout(12000 * slow)
        d.on('pageerror', e => ok('电脑页面报错：' + e.message, false))
        await d.goto('http://127.0.0.1:18490/?token=phone-token')
        await d.waitForSelector('textarea')
        await d.keyboard.press('Control+,')
        await d.click('.preferences nav button:has-text("手机")')
        await d.click('.set:has-text("iPhone 锁屏通知") button')
        await d.setInputFiles('.lock-form input[type=file]', { name: 'AuthKey_ABC1234567.p8', mimeType: 'application/octet-stream', buffer: Buffer.from(key) })
        await d.waitForFunction(() => document.querySelector('.lock-form input.bare').value === 'ABC1234567')
        await d.locator('.lock-form input.bare').nth(1).fill('TEAM123456')
        await d.screenshot({ path: path.join(shots, 'web-lock-form.png') })
        await d.click('.lock-form .primary')
        await d.waitForSelector('text=已打开，1 台能收到')
        await until('苹果收到试发的', () => apple.length === 1)
        ok('填好密钥，苹果收到试发的一条', apple[0].includes('锁屏也能收到了'))
        await d.screenshot({ path: path.join(shots, 'web-lock-on.png') })
        await d.click('button[aria-label="通知里写内容"]')
        await d.waitForSelector('text=只写「有事找你」')
        const chat = (await api('state')).state.chats.find(c => c.kind === 'group').id
        await api('send', { chatId: chat, text: '@开发 推送一下' })
        await until('苹果收到要点头的', () => apple.length >= 2)
        ok('关掉内容后只说有事', apple[1].includes('有事找你') && !apple[1].includes('推送代码') && apple[1].includes(chat))
        ok('密钥不会再送到页面上', !JSON.stringify(await api('phones')).includes('PRIVATE'))
        srv.close()
        await p.goBack()
      },
    })
    await b.close()
  },
  async android() {
    const adb = (...a) => execFileSync('adb', a, { encoding: 'utf8' })
    const app = 'com.kirin233x.kkbots'
    // 点系统界面上的字：弹窗、通知。
    const find = re => {
      try { adb('shell', 'uiautomator', 'dump', '/sdcard/ui.xml') } catch { return }
      for (const [, text, x1, y1, x2, y2] of adb('shell', 'cat', '/sdcard/ui.xml').matchAll(/ text="([^"]*)"[^>]*? bounds="\[(\d+),(\d+)\]\[(\d+),(\d+)\]"/g)) if (re.test(text)) return [(+x1 + +x2) >> 1, (+y1 + +y2) >> 1]
    }
    const tap = async re => { let at; await until('界面上的 ' + re, () => at = find(re), 30000); adb('shell', 'input', 'tap', ...at.map(String)) }
    adb('shell', 'settings', 'put', 'global', 'hide_error_dialogs', '1') // 模拟器自己的桌面常卡死，别弹窗挡着
    adb('shell', 'am', 'force-stop', 'com.google.android.apps.nexuslauncher')
    adb('shell', 'input', 'keyevent', 'KEYCODE_HOME')
    await rest(3000)
    adb('shell', 'pm', 'clear', app)
    adb('shell', 'pm', 'grant', app, 'android.permission.POST_NOTIFICATIONS')
    adb('shell', 'dumpsys', 'deviceidle', 'whitelist', '+' + app)
    adb('shell', 'am', 'start', '-W', '-n', app + '/.MainActivity')
    const [d] = await _android.devices()
    d.setDefaultTimeout(30000 * slow)
    const p = await (await d.webView({ pkg: app }, { timeout: 60000 * slow })).page()
    const screen = name => fs.writeFileSync(path.join(shots, `android-screen-${name}.png`), execFileSync('adb', ['exec-out', 'screencap', '-p'], { maxBuffer: 64 << 20 }))
    screen('pair')
    await walk(p, {
      back: async () => { adb('shell', 'input', 'keyevent', 'KEYCODE_BACK') },
      // 从链接进来，要先问一声。
      bind: async link => {
        adb('shell', `am start -a android.intent.action.VIEW -d '${link}'`)
        await until('先问一声', () => find(/^绑定$/), 30000)
        screen('ask')
        await tap(/^绑定$/)
      },
      again: async () => {
        screen('home')
        // 退到后台，做完了要弹通知；点通知直接到那个会话。
        adb('shell', 'input', 'keyevent', 'KEYCODE_HOME')
        await rest(1500)
        await api('send', { chatId: (await api('state')).state.chats.find(c => c.kind === 'group').id, text: '@开发 推送一下' })
        await until('系统通知', () => adb('shell', 'dumpsys', 'notification', '--noredact').includes('推送'), 30000)
        ok('在后台也收到系统通知')
        adb('shell', 'cmd', 'statusbar', 'expand-notifications')
        await rest(2000)
        screen('notice')
        await tap(/推送/)
        await p.waitForSelector('.k-permission')
        await rest(1500)
        ok('点通知直接到那张卡片', await p.locator('.k-permission button:has-text("拒绝")').evaluate(e => { const r = e.getBoundingClientRect(); return r.top > 0 && r.bottom < document.querySelector('.composer').getBoundingClientRect().top }))
        screen('from-notice')
        await p.click('.k-permission button:has-text("拒绝")')
      },
    })
    await d.close()
  },
  async ios() {
    const sim = (...a) => execFileSync('xcrun', ['simctl', ...a], { encoding: 'utf8' })
    const project = ['-project', path.join(repo, 'mobile/ios/kkbots.xcodeproj'), '-scheme', 'kkbots', '-destination', process.env.DEST || 'platform=iOS Simulator,name=iPhone 16', '-derivedDataPath', path.join(repo, 'build/ios')]
    execFileSync('xcodebuild', ['build-for-testing', '-quiet', ...project], { stdio: 'inherit' })
    // 先单独打开看一眼，测试框架自己出问题时分得清。
    sim('install', 'booted', path.join(repo, 'build/ios/Build/Products/Debug-iphonesimulator/kkbots.app'))
    sim('launch', 'booted', 'com.kirin233x.kkbots')
    await rest(5000)
    sim('io', 'booted', 'screenshot', path.join(shots, 'ios-0-open.png'))
    sim('terminate', 'booted', 'com.kirin233x.kkbots')
    ok('应用打得开')
    const { link } = await api('pairPhone')
    // 测试走到要看推送时会放个记号，这里替苹果送一条，样子和 internal/apns 发的一样。
    const mark = path.join(shots, 'ready-for-push'), group = (await api('state')).state.chats.find(c => c.kind === 'group').id
    const timer = setInterval(() => {
      if (!fs.existsSync(mark)) return
      fs.rmSync(mark)
      const file = path.join(dir, 'push.json')
      fs.writeFileSync(file, JSON.stringify({ aps: { alert: { title: '开发', body: '想要推送代码' }, 'thread-id': group, 'interruption-level': 'active', sound: 'default' }, chat: group }))
      try { console.log('  推送：' + sim('push', 'booted', 'com.kirin233x.kkbots', file).trim()) } catch (e) { ok('推送没进模拟器：' + e.message, false) }
      setTimeout(() => { try { sim('io', 'booted', 'screenshot', path.join(shots, 'ios-pushed.png')) } catch {} }, 2500)
    }, 500)
    const code = await new Promise(r => spawn('xcodebuild', ['test-without-building', ...project, '-test-timeouts-enabled', 'YES', '-maximum-test-execution-time-allowance', '1500'],
      { stdio: 'inherit', env: { ...process.env, TEST_RUNNER_KKBOTS_LINK: link, TEST_RUNNER_KKBOTS_SHOTS: shots, TEST_RUNNER_KKBOTS_PROBE: path.join(shots, 'feel.txt') } }).on('exit', r))
    clearInterval(timer)
    ok('iPhone 模拟器里走完一遍', code === 0)
    feel(path.join(shots, 'feel.txt'))
  },
}

;(async () => {
  fs.mkdirSync(bins)
  execFileSync('go', ['build', '-o', bins + '/', '.'], { cwd: repo })
  const [, s] = await pc()
  kids[0] = s
  await phones[kind]()
})().catch(e => ok('中断：' + e.message.split('\n').slice(0, 6).join(' | '), false)).finally(() => {
  kids.forEach(k => k.kill())
  console.log(failed ? `${failed} 处不对，截图在 ${shots}` : '全部通过')
  process.exit(failed ? 1 : 0)
})
