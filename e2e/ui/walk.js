// 用演示模式把界面上的常见操作走一遍，不调用任何模型。
//
//   node e2e/ui/walk.js            全部
//   node e2e/ui/walk.js review ux  只跑几组
//
// 要先装好 playwright 和 Chromium。SLOW=2 把等待时间放大一倍，给慢机器用。
// 任何一步不对、页面有报错，都以非零状态退出，并在临时目录里留下截图。
const { chromium } = require('playwright')
const { spawn, execFileSync } = require('child_process')
const fs = require('fs')
const os = require('os')
const path = require('path')

const tests = {
  // 各种卡片：重试、选项、拒绝附言、通识
  async cards({ p, send, idle, ok }) {
    await send('出错一下')
    await p.waitForSelector('.k-error')
    await idle()
    await p.click('.k-error button:has-text("重试")')
    await p.waitForTimeout(900)
    await idle()
    ok(
      '重试后旧卡片收起、又出一张',
      (await p.locator('.card.resolved').count()) === 1 && (await p.locator('.k-error').count()) === 1,
    )
    await p.click('.k-error button:has-text("先放着")')
    await p.waitForTimeout(700)
    await send('问我一个问题')
    await p.waitForSelector('.options button')
    await p.click('.options button:has-text("5 次")')
    await idle()
    ok('选项回答', (await p.locator('.card.resolved').last().innerText()).includes('5 次'))
    await send('@开发 删除旧文件')
    await p.waitForSelector('.card.pending button:has-text("拒绝")')
    await p.click('.card.pending button:has-text("拒绝")')
    await p.waitForTimeout(400)
    ok('拒绝时焦点在输入框', await p.evaluate(() => document.activeElement.closest('.reply') !== null))
    await p.keyboard.type('先别删')
    await p.keyboard.press('Enter')
    await idle()
    ok('拒绝附言', (await p.locator('.card.resolved').last().innerText()).includes('先别删'))
    await send('通识')
    await p.waitForSelector('.card textarea')
    await idle()
    await p.fill('.card textarea', '先看结论')
    await p.click('.card button:has-text("写入")')
    await p.waitForTimeout(700)
    await p.click('.side-foot button:has-text("通识")')
    await p.waitForTimeout(700)
    ok('通识写入', (await p.inputValue('textarea.file')).includes('先看结论'))
    await p.keyboard.press('Escape')
    ok('没有待处理时收件箱行消失', (await p.waitForTimeout(500), await p.locator('.row.inbox').count()) === 0)
  },
  // 验收：打回、通过、手动建任务、删任务
  async review({ p, send, idle, ok }) {
    await send('分工做一个功能')
    await p.waitForSelector('.card.pending')
    await p.waitForSelector('text=汇总一下')
    await idle()
    await p.click('.card.pending button:has-text("打回")')
    await p.waitForTimeout(300)
    await p.keyboard.type('改得再短些')
    await p.keyboard.press('Enter')
    await p.waitForTimeout(1200)
    await idle()
    ok('打回后重做并再次待验收', (await p.locator('.card.pending').count()) === 1)
    await p.click('button[aria-label="任务"]')
    await p.waitForTimeout(600)
    await p.locator('.task-head').first().click()
    await p.waitForTimeout(500)
    await p.click('.task-body button:has-text("通过")')
    await p.waitForTimeout(900)
    ok(
      '面板里通过，聊天卡片同步收起',
      (await p.locator('.card.pending').count()) === 0 && (await p.locator('.panel .mark.done').count()) === 2,
    )
    ok('分工单同步变完成', /都完成了/.test(await p.locator('.jobs header').first().innerText()))
    await p.click('.add')
    await p.waitForTimeout(400)
    await p.keyboard.type('整理文档')
    await p.locator('.pick-one button').nth(2).click()
    await p.keyboard.press('Tab')
    await p.click('.new-task button:has-text("开工")')
    await p.waitForTimeout(1500)
    await idle()
    ok('手动建任务', (await p.locator('.task').count()) === 3)
    await p.locator('.task-head').first().click()
    await p.waitForTimeout(400)
    await p.click('.task-body button:has-text("删除")')
    await p.waitForTimeout(400)
    await p.click('.modal button.danger')
    await p.waitForTimeout(900)
    ok('删除任务', (await p.locator('.task').count()) === 2)
  },
  // 聊天：点名、接力上限、刷新、过程、停止、草稿、新话题、记忆
  async talk({ p, send, idle, ok }) {
    const x = p.locator('.composer textarea')
    await x.click()
    await p.keyboard.type('帮我看下 @')
    await p.waitForTimeout(300)
    ok('@ 列表', (await p.locator('.mentions button').count()) === 4)
    await p.keyboard.press('ArrowDown')
    await p.keyboard.press('Enter')
    await p.waitForTimeout(200)
    ok('选中成员', (await x.inputValue()) === '帮我看下 @开发 ')
    await x.fill('')
    await send('接力')
    await p.waitForSelector('.card.pending', { timeout: 40000 })
    ok('互相点名到上限停下', (await p.locator('.card-tag').last().innerText()).includes('先停一下'))
    await p.click('.card button:has-text("到此为止")')
    await idle()
    await send('@开发 来个慢活')
    await p.waitForSelector('.turn.live')
    await p.waitForTimeout(900)
    ok('活动提示', /正在执行命令/.test(await p.locator('.turn.live .doing').innerText()))
    await p.reload()
    await p.waitForSelector('.turn.live')
    ok('刷新后仍在进行', true)
    await p.locator('.turn.live').hover()
    await p.click('.turn.live .log-icon')
    await p.waitForTimeout(700)
    ok('过程日志', (await p.locator('.log p, .log details').count()) > 0)
    await p.keyboard.press('Escape')
    await p.waitForTimeout(400)
    await p.click('.go.stop')
    await idle()
    ok('停止', (await p.locator('.turn.live').count()) === 0)
    await x.fill('草稿甲')
    await p.locator('.row').nth(1).click()
    await p.waitForTimeout(400)
    ok('换会话草稿不串', (await x.inputValue()) === '')
    await p.locator('.row').first().click()
    await p.waitForTimeout(400)
    ok('草稿还在', (await x.inputValue()) === '草稿甲')
    await x.fill('')
    await p.click('button[aria-label="新话题"]')
    await p.waitForTimeout(400)
    await p.click('.modal button.primary')
    await p.waitForTimeout(700)
    ok('新话题', (await p.locator('.notice').last().innerText()).includes('新话题'))
    await p.locator('.row').nth(3).click()
    await p.waitForTimeout(500)
    await send('记住：我喜欢短句')
    await idle()
    ok('记忆提示', (await p.locator('.notice').last().innerText()).includes('短句'))
  },
  // 多层派活、停掉子任务、重复建任务
  async nested({ p, send, idle, ok }) {
    await send('转派')
    await p.waitForFunction(() => document.querySelectorAll('.job').length === 2, null, { timeout: 15000 })
    await p.waitForFunction(() => /子任务进行中/.test(document.querySelector('.job').innerText), null, { timeout: 9000 })
    ok('子任务在做时，上游显示进行中', true)
    await p.locator('.job').nth(1).click()
    await p.waitForTimeout(700)
    await p.click('.task.open button:has-text("停")')
    await idle()
    const j = await p.locator('.job').allInnerTexts()
    ok('停掉子任务后上游不再等', /完成/.test(j[0]) && /已停止/.test(j[1]))
    ok('停掉后主管汇总', (await p.locator('text=汇总一下').count()) === 1)
    for (const again of [false, true]) {
      await p.click('.add')
      await p.waitForTimeout(400)
      await p.keyboard.type('改一下说明')
      await p.click('.new-task button:has-text("开工")')
      await p.waitForTimeout(700)
      if (again) ok('重复建任务有提示', /已经有同样的任务 #\d/.test(await p.locator('.toast').innerText()))
      await idle()
    }
    ok(
      '重复建的那件被展开',
      (await p.locator('.task.open .task-title').innerText()).includes('改一下说明') && (await p.locator('.task').count()) === 3,
    )
  },
  // 附件：选文件、粘贴、拖进来、去掉、发出去、看大图、bot 发回来
  async files({ p, send, idle, ok }) {
    const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64')
    const packs = p.locator('.tray .pack:not(.busy)')
    await p.setInputFiles('.composer input[type=file]', [
      { name: '截图.png', mimeType: 'image/png', buffer: png },
      { name: '说明.md', mimeType: 'text/markdown', buffer: Buffer.from('# 你好') },
    ])
    await p.waitForFunction(() => document.querySelectorAll('.tray .pack:not(.busy)').length === 2)
    ok('选文件加进来，图片有缩略图', (await p.locator('.tray img').count()) === 1)
    const give = type =>
      p.evaluate(
        ([type, data]) => {
          const t = new DataTransfer()
          t.items.add(new File([Uint8Array.from(atob(data), c => c.charCodeAt(0))], type + '.png', { type: 'image/png' }))
          const box = document.querySelector('.composer textarea')
          if (type === 'paste') box.dispatchEvent(new ClipboardEvent('paste', { clipboardData: t, bubbles: true, cancelable: true }))
          else for (const e of ['dragenter', 'dragover', 'drop']) box.dispatchEvent(new DragEvent(e, { dataTransfer: t, bubbles: true, cancelable: true }))
        },
        [type, png.toString('base64')],
      )
    await give('paste')
    await give('drop')
    await p.waitForFunction(() => document.querySelectorAll('.tray .pack:not(.busy)').length === 4)
    await p.waitForTimeout(400)
    ok('粘贴和拖放都行，提示收起', (await p.locator('.drop').count()) === 0)
    await p.locator('.row').nth(1).click()
    await p.waitForTimeout(300)
    ok('换会话不串附件', (await p.locator('.tray').count()) === 0)
    await p.locator('.row').first().click()
    await p.click('button[aria-label="去掉 drop.png"]')
    await p.waitForTimeout(500)
    ok('能去掉', (await packs.count()) === 3)
    await send('@开发 看图')
    await idle()
    ok('发出去，bot 收到', (await p.locator('.turn.theirs').last().innerText()).includes('收到 3 个附件，其中 2 张图'))
    ok('消息里显示', (await p.locator('.mine .pic').count()) === 2 && (await p.locator('.mine a.pack').count()) === 1 && (await p.locator('.tray').count()) === 0)
    await p.locator('.mine .pic').first().click()
    await p.waitForSelector('.modal.picture img')
    await p.keyboard.press('Escape')
    await p.waitForTimeout(400)
    await send('@开发 画一张图')
    await p.waitForSelector('.theirs .pic img')
    await idle()
    ok('bot 发回来的图', await p.locator('.theirs .pic img').evaluate(e => e.naturalWidth === 480))
    const huge = await p.evaluate(() => {
      const c = document.createElement('canvas')
      c.width = 3000
      c.height = 1500
      c.getContext('2d').fillRect(0, 0, 3000, 1500)
      return c.toDataURL('image/png').split(',')[1]
    })
    await p.setInputFiles('.composer input[type=file]', [{ name: '大图.png', mimeType: 'image/png', buffer: Buffer.from(huge, 'base64') }])
    await p.waitForFunction(() => document.querySelectorAll('.tray .pack:not(.busy)').length === 1)
    await p.locator('.composer textarea').press('Enter')
    await p.waitForTimeout(600)
    ok('大图缩小了再发', await p.locator('.mine .pic img').last().evaluate(async e => (await e.decode(), e.naturalWidth === 2400)))
    ok('不写字只发图', (await p.locator('.mine').last().locator('.bubble').count()) === 0 && (await p.locator('.mine').last().locator('.pic').count()) === 1)
    await idle()
  },
  // 看改了什么：副本里的通过后才合进来；聊天里直接改的能退回
  async changes({ p, send, idle, ok, work }) {
    fs.mkdirSync(work, { recursive: true })
    const file = name => path.join(work, name)
    const read = name => (fs.existsSync(file(name)) ? fs.readFileSync(file(name), 'utf8') : null)
    fs.writeFileSync(file('README.md'), '一\n二\n三\n四\n')
    await send('@开发 改一下说明')
    await idle()
    ok('直接改了目录', read('README.md').includes('开发改过'))
    ok('卡片列出改了哪些文件', (await p.locator('.card.pending .file').count()) === 2)
    await p.click('.card.pending button:has-text("不要了")')
    await p.waitForTimeout(300)
    await p.click('.modal.small button.danger')
    await p.waitForSelector('.card.dropped')
    ok('不要了，文件退回原样', read('README.md') === '一\n二\n三\n四\n' && read('demo-开发.md') === null)

    const git = (...a) => execFileSync('git', ['-c', 'user.name=t', '-c', 'user.email=t@t', ...a], { cwd: work })
    git('init', '-q')
    git('add', '-A')
    git('commit', '-qm', 'x')
    await send('分工做一个功能')
    await p.waitForSelector('text=汇总一下')
    await idle()
    ok('副本里做，没动原目录', read('demo-开发.md') === null)
    await p.locator('.card.pending .file').first().click()
    await p.waitForSelector('.patch .add-row')
    ok('看得到增删的行', (await p.locator('.patch .del-row').count()) === 1 && (await p.locator('.patch').innerText()).includes('开发改过'))
    await p.locator('.files button').first().focus()
    await p.keyboard.press('ArrowDown')
    await p.waitForFunction(() => document.querySelectorAll('.patch .add-row').length === 5)
    ok('键盘换文件', (await p.locator('.patch-head').innerText()).includes('demo-开发.md'))
    await p.click('.modal.changes button:has-text("通过")')
    await p.waitForSelector('.modal.changes', { state: 'detached' })
    await p.waitForTimeout(400)
    ok('通过后合进来，窗口关掉', read('README.md').includes('开发改过') && read('demo-开发.md') !== null && (await p.locator('.card.pending').count()) === 0)
  },
  // 边做边追问、让主管盯着别人做的事
  async follow({ p, send, idle, ok }) {
    await send('@开发 来个慢活')
    await p.waitForSelector('.turn.live')
    await send('@开发 顺便用中文写')
    await idle()
    const texts = await p.locator('.turn.theirs .md').allInnerTexts()
    ok('追问在同一轮里回应，没有另起一轮', texts.length === 1 && texts[0].includes('补充也照做了') && texts[0].includes('顺便用中文写'))
    await send('@开发 再来个慢活')
    await p.waitForSelector('.turn.live')
    await send('盯着开发，做完告诉我')
    await p.waitForSelector('text=跟进到了', { timeout: 30000 })
    await idle()
    ok('主管跟进，没有重复派活', (await p.locator('.job').count()) === 0 && (await p.locator('text=跟进到了').count()) === 1)
  },
  // 分工单、停止键、中等窗口
  async ux({ p, send, idle, ok }) {
    await send('分工做一个功能')
    await p.waitForSelector('.job')
    await p.waitForTimeout(700)
    ok('两次派活合成一张', (await p.locator('.jobs').count()) === 1 && (await p.locator('.job').count()) === 2)
    await p.locator('.composer textarea').fill('再补一句')
    await p.waitForTimeout(300)
    ok('忙时有字也能停', (await p.locator('.halt').isVisible()) && (await p.locator('.go').isEnabled()))
    await p.click('.halt')
    await p.waitForFunction(() => !document.querySelector('.halt'))
    await p.waitForTimeout(400)
    ok('停止后草稿还在', (await p.locator('.composer textarea').inputValue()) === '再补一句')
    ok('停掉的任务显示已停止', /已停止/.test(await p.locator('.jobs').innerText()))
    await p.locator('.composer textarea').fill('')
    await p.locator('.job').nth(1).click()
    await p.waitForTimeout(700)
    ok('点一行展开对应任务', (await p.locator('.task.open .task-title').innerText()).includes('说明文档'))
    await p.setViewportSize({ width: 900, height: 620 })
    await p.waitForTimeout(800)
    const w = s => p.locator(s).evaluate(e => e.getBoundingClientRect())
    const a = await w('.chat'),
      b = await w('.panel')
    ok('中等窗口面板不盖聊天', a.right <= b.left + 1 && (await p.locator('.sidebar').evaluate(e => e.offsetWidth)) === 0)
    await p.click('.unfold')
    await p.waitForTimeout(800)
    ok(
      '打开侧栏时面板让位',
      (await p.locator('.panel').count()) === 0 && (await p.locator('.sidebar').evaluate(e => e.offsetWidth)) > 100,
    )
    await p.locator('button[aria-label="任务"]').focus()
    ok(
      '工具按钮有名称和提示',
      await p.evaluate(() =>
        [...document.querySelectorAll('button')].every(e => e.innerText.trim() || e.getAttribute('aria-label') || e.title),
      ),
    )
  },
  // 新建、改名、建群、解散、删除、设置、查找、侧栏
  async manage({ p, send, idle, ok }) {
    await p.click('button[aria-label="新建"]')
    await p.click('.menu button:has-text("新建 bot")')
    await p.waitForTimeout(700)
    await p.keyboard.type('开发')
    await p.keyboard.press('Enter')
    await p.waitForTimeout(500)
    ok('重名有提示且留在页面', (await p.locator('.toast').count()) === 1 && (await p.locator('.create').count()) === 1)
    await p.waitForTimeout(500)
    await p.keyboard.type('小测')
    await p.locator('.forms button').nth(5).click()
    await p.locator('.inks button').nth(4).click()
    await p.click('.birth .large')
    await p.waitForTimeout(1600)
    ok('建好后进入会话', (await p.locator('.hero h1').innerText()) === '我是小测' && (await p.locator('.create').count()) === 0)
    ok('头像落定可见', (await p.locator('.hero .bot').evaluate(e => getComputedStyle(e).visibility)) === 'visible')
    ok('输入框有焦点', await p.evaluate(() => document.activeElement.matches('.composer textarea')))
    await p.click('button[aria-label="详情"]')
    await p.waitForTimeout(500)
    await p.click('.links button:has-text("资料")')
    await p.waitForTimeout(500)
    await p.fill('.modal input.name', '小测二')
    await p.click('.modal .segments button:has-text("人格")')
    await p.waitForTimeout(500)
    await p.fill('textarea.file', '# 小测二\n\n说话简短')
    await p.click('.modal button:has-text("保存")')
    await p.waitForTimeout(900)
    ok('改名', (await p.locator('.row-name:has-text("小测二")').count()) === 1)
    await p.click('.links button:has-text("人格")')
    await p.waitForTimeout(600)
    ok('人格存下', (await p.inputValue('textarea.file')).includes('说话简短'))
    await p.keyboard.press('Escape')
    await p.waitForTimeout(400)
    await p.click('button[aria-label="新建"]')
    await p.click('.menu button:has-text("新建群聊")')
    await p.waitForTimeout(600)
    await p.keyboard.type('评审小组')
    await p.locator('.crew button').nth(1).click()
    await p.locator('.crew button').nth(3).click()
    await p.click('.modal .segments button:has-text("小测二")')
    await p.click('.modal button.primary')
    await p.waitForTimeout(1000)
    ok('建群', (await p.locator('.top .title').innerText()).includes('评审小组') && (await p.locator('.hero .bot').count()) === 2)
    await p.click('.panel button:has-text("解散")')
    await p.waitForTimeout(400)
    await p.click('.modal button.danger')
    await p.waitForTimeout(1000)
    ok('解散', (await p.locator('.row-name:has-text("评审小组")').count()) === 0)
    await p.locator('.row:has-text("小测二")').click()
    await p.waitForTimeout(400)
    await p.click('.links button:has-text("资料")')
    await p.waitForTimeout(500)
    await p.click('.modal button:has-text("删除")')
    await p.waitForTimeout(400)
    await p.click('.modal.small button.danger')
    await p.waitForTimeout(1100)
    ok('删 bot', (await p.locator('.row-name:has-text("小测二")').count()) === 0 && (await p.locator('.modal').count()) === 0)
    await p.keyboard.press('Control+,')
    await p.waitForTimeout(500)
    await p.click('.modal .segments button:has-text("深色")')
    await p.waitForTimeout(400)
    ok('深色即时生效', (await p.evaluate(() => document.documentElement.dataset.theme)) === 'dark')
    await p.click('.toggle')
    await p.click('.preferences nav button:has-text("任务与权限")')
    await p.waitForTimeout(200)
    await p.click('button[aria-label="同时进行的任务增加"]')
    await p.waitForTimeout(400)
    await p.keyboard.press('Escape')
    await p.reload()
    await p.waitForSelector('.composer textarea')
    await p.keyboard.press('Control+,')
    await p.waitForTimeout(500)
    const off = (await p.getAttribute('.toggle', 'aria-checked')) === 'false'
    await p.click('.preferences nav button:has-text("任务与权限")')
    await p.waitForTimeout(200)
    ok('设置存下', off && (await p.inputValue('.stepper input >> nth=1')) === '4')
    await p.keyboard.press('Escape')
    await p.waitForTimeout(400)
    await p.keyboard.press('Control+k')
    await p.keyboard.type('助')
    await p.keyboard.press('Enter')
    await p.waitForTimeout(500)
    ok('查找切换', (await p.locator('.top .title').innerText()).includes('助理'))
    await p.keyboard.press('Control+\\')
    await p.waitForTimeout(700)
    ok('收起侧栏', (await p.locator('.sidebar').evaluate(e => e.offsetWidth)) === 0)
    await p.click('.unfold')
    await p.waitForTimeout(700)
    await p.setViewportSize({ width: 700, height: 620 })
    await p.waitForTimeout(600)
    await p.click('.unfold')
    await p.waitForTimeout(600)
    ok('窄窗口抽屉', (await p.locator('.sidebar').evaluate(e => e.getBoundingClientRect().left)) === 0)
  },
}

const slow = +(process.env.SLOW || 1)
const root = fs.mkdtempSync(path.join(os.tmpdir(), 'kkbots-ui-'))
const bin = path.join(root, 'kkbots')
let failed = 0

async function run(name) {
  const dir = path.join(root, name)
  const server = spawn(bin, ['serve', '--port', '0'], {
    env: { ...process.env, KKBOTS_DEMO: '1', KKBOTS_DATA: path.join(dir, 'data'), KKBOTS_WORKDIR: path.join(dir, 'work'), KKBOTS_WEB_TOKEN: 'ui-token' },
    stdio: ['ignore', 'pipe', 'inherit'],
  })
  const log = []
  const ok = (what, v) => {
    log.push(`  ${v ? '✓' : '✗'} ${what}`)
    if (!v) failed++
  }
  let browser, p
  try {
    const url = await new Promise((resolve, reject) => {
      let out = ''
      server.stdout.on('data', d => {
        out += d
        const m = out.match(/http:\/\/127\.0\.0\.1:\d+\/\?token=[\w-]+/)
        if (m) resolve(m[0])
      })
      server.on('exit', () => reject(new Error('应用没有启动')))
    })
    browser = await chromium.launch()
    p = await browser.newPage({ viewport: { width: 1180, height: 780 } })
    p.setDefaultTimeout(12000 * slow)
    const wait = p.waitForTimeout.bind(p)
    p.waitForTimeout = ms => wait(ms * slow)
    p.on('console', m => /error|warning/.test(m.type()) && ok('控制台报错：' + m.text(), false))
    p.on('pageerror', e => ok('页面报错：' + e.stack.slice(0, 300), false))
    const send = async text => {
      const box = p.locator('.composer textarea')
      await box.fill(text)
      await box.press('Enter')
    }
    // 等所有人都干完。
    const idle = async () => {
      await p.waitForTimeout(500)
      await p.waitForFunction(() => !document.querySelector('.turn.live, .go.stop, .queue'), null, { timeout: 40000 * slow })
      await p.waitForTimeout(700)
    }
    await p.goto(url)
    await p.waitForSelector('.composer textarea')
    await p.waitForTimeout(500)
    await tests[name]({ p, send, idle, ok, work: path.join(dir, 'work') })
  } catch (e) {
    ok('中断：' + e.message.split('\n').slice(0, 3).join(' | '), false)
    await p?.screenshot({ path: path.join(root, `fail-${name}.png`) }).catch(() => {})
  }
  console.log(name + '\n' + log.join('\n'))
  await browser?.close()
  server.kill()
}

;(async () => {
  execFileSync('go', ['build', '-o', bin, '.'], { cwd: path.join(__dirname, '../..'), stdio: 'inherit' })
  const names = process.argv.slice(2).length ? process.argv.slice(2) : Object.keys(tests)
  await Promise.all(names.map(run))
  if (failed) {
    console.log(`${failed} 处不对，截图在 ${root}`)
    process.exit(1)
  }
  fs.rmSync(root, { recursive: true, force: true })
  console.log('全部通过')
})()
