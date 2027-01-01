// SPDX-License-Identifier: AGPL-3.0-only
const assert = require('node:assert/strict')
const fs = require('node:fs/promises')
const http = require('node:http')
const path = require('node:path')
const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright')

const root = path.resolve(process.env.VITE_OUT_DIR || path.join(__dirname, '../dist-tauri'))
const mime = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.png': 'image/png' }
const server = http.createServer(async (req, res) => {
  const file = path.resolve(root, '.' + (req.url === '/' ? '/index.html' : req.url))
  if (!file.startsWith(root + path.sep)) return res.writeHead(403).end()
  try {
    const data = await fs.readFile(file)
    res.writeHead(200, { 'Content-Type': mime[path.extname(file)] }).end(data)
  } catch { res.writeHead(404).end() }
})

async function main() {
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
  const browser = await chromium.launch({ channel: 'msedge', headless: true })
  try {
    const page = await browser.newPage()
    const errors = []
    page.on('pageerror', error => errors.push(error.message))
    await page.clock.install()
    await page.addInitScript(() => {
      const handlers = {}
      const running = { id: 'test-task', type: 'AV_SCAN', status: 'EXECUTING' }
      let documentHidden = false
      Object.defineProperty(document, 'hidden', { get: () => documentHidden })
      window.test = {
        counts: { status: 0, list: 0, hardware: 0, messages: 0, scans: 0 },
        tasks: sessionStorage.getItem('snapshot') ? [] : [running],
        canReachCore: true,
        invokeEvent: (name, payload) => handlers[name]?.({ payload }),
        release: null,
        setDocumentHidden: hidden => {
          documentHidden = hidden
          document.dispatchEvent(new Event('visibilitychange'))
        },
        complete: () => { running.status = 'SUCCESS' },
        push: sessionStorage.getItem('testPush') === 'true',
        epoch: 'a',
        watchRequests: [],
        stopped: [],
        requestIds: [],
        pendingWatch: null,
      }
      window.__TAURI__ = {
        event: { listen: async (name, callback) => { handlers[name] = callback } },
        core: {
          invoke: async (command, args) => {
            const { counts, tasks } = window.test
            switch (command) {
              case 'window_ready': return true
              case 'window_snapshot': return JSON.parse(sessionStorage.getItem('snapshot'))
              case 'wait_core_change': {
                if (!window.test.push) throw Error('Core change stream unavailable')
                window.test.watchRequests.push(args)
                const epoch = window.test.epoch
                if (!args.cursor) return { cursor: epoch + '-1', tasksVersion: epoch + '-1', status: { abilityAlive: true, capabilities: ['AV_SCAN'] } }
                return new Promise((resolve, reject) => { window.test.pendingWatch = { resolve, reject } })
              }
              case 'stop_core_watch': {
                window.test.stopped.push(args.key)
                return
              }
              case 'window_release': window.test.release = args; return
              case 'window_close':
              case 'window_minimize': return window.test.invokeEvent('main-window-active', false)
              case 'get_status':
                counts.status++
                return { ok: true, data: { abilityAlive: window.test.canReachCore, capabilities: ['AV_STATUS', 'DEVICE_INFO', 'MESSAGE_STATUS', 'AV_SCAN'] } }
              case 'get_hardware_usage': counts.hardware++; return { capturedAt: Date.now() }
              case 'list_local_tasks': counts.list++; return { tasks: structuredClone(tasks) }
              case 'start_local_task': {
                window.test.requestIds.push(args.requestId)
                if (args.action === 'MESSAGE_STATUS') counts.messages++
                if (args.action === 'AV_SCAN') counts.scans++
                const result = args.action === 'DEVICE_INFO' ? { boards: [] }
                  : args.action === 'MESSAGE_STATUS' ? { items: [{ id: 'test-message', mode: 'normal', state: 'displayed', createdAt: Date.now() }] }
                  : {}
                const task = { id: crypto.randomUUID(), type: args.action, status: 'SUCCESS', result, updatedAt: Date.now() }
                tasks.unshift(task)
                return structuredClone(task)
              }
            }
          },
        },
      }
    })

    const counts = () => page.evaluate(() => window.test.counts)
    const show = () => page.evaluate(() => window.test.invokeEvent('main-window-active', true))
    const hide = () => page.getByRole('button', { name: '收起到托盘', exact: true }).click()
    const tools = () => page.getByRole('navigation').getByRole('button', { name: '工具箱' }).click()
    const release = generation => page.evaluate(generation => {
      window.test.invokeEvent('main-window-release', generation)
      return window.test.release
    }, generation)

    await page.goto(`http://127.0.0.1:${server.address().port}`)
    await tools()
    await page.locator('.tool-card').filter({ hasText: '硬件清单' }).click()
    await page.waitForFunction(() => window.test.counts.hardware === 1)
    await page.getByRole('button', { name: '最小化', exact: true }).click()
    const minimized = await counts()
    await page.clock.runFor(12000)
    assert.deepEqual(await counts(), minimized)
    await show()
    assert.equal((await counts()).status, minimized.status + 1)
    assert.equal((await counts()).hardware, minimized.hardware + 1)
    assert.equal((await counts()).list, minimized.list + 1)
    console.log('PASS: minimize pauses status, hardware and task reads; restore immediately refreshes each once')

    await page.evaluate(() => window.test.setDocumentHidden(true))
    const documentHidden = await counts()
    await page.clock.runFor(12000)
    assert.deepEqual(await counts(), documentHidden)
    await page.evaluate(() => window.test.setDocumentHidden(false))
    assert.equal((await counts()).hardware, documentHidden.hardware + 1)
    console.log('PASS: document visibility independently pauses and resumes polling')

    await tools()
    await page.locator('.tool-card').filter({ hasText: '消息通知' }).click()
    await page.waitForFunction(() => window.test.counts.messages === 1)
    await page.getByLabel('消息正文', { exact: true }).fill('未发送的公告')
    await hide()
    const hidden = await counts()
    await page.evaluate(() => window.test.complete())
    await page.clock.runFor(12000)
    assert.deepEqual(await counts(), hidden)
    assert.deepEqual(await release(11), { generation: 11, snapshot: null })
    await show()
    assert.equal(await page.getByLabel('消息正文', { exact: true }).inputValue(), '未发送的公告')
    assert.equal((await counts()).messages, hidden.messages + 1)
    console.log('PASS: hidden polls stop, task completion persists, messages resync, draft blocks release')

    await page.getByLabel('消息正文', { exact: true }).fill('')
    await hide()
    const allowed = await release(12)
    assert.equal(allowed.snapshot.page, 'tools')
    assert.equal(allowed.snapshot.operation, 'messages')
    for (let index = 0; index < 4; index++) {
      await show()
      await hide()
    }
    await show()
    const visible = await counts()
    await page.clock.runFor(11000)
    const after = await counts()
    assert.equal(after.status - visible.status, 1)
    assert.equal(after.messages - visible.messages, 4)
    console.log('PASS: rapid cycles keep one poller per resource at the configured interval')

    await page.evaluate(() => sessionStorage.setItem('snapshot', JSON.stringify({ page: 'antivirus', operation: 'quick-scan' })))
    await page.reload()
    await page.getByRole('heading', { name: '快速查杀', exact: true }).waitFor()
    await page.clock.runFor(3000)
    assert.equal((await counts()).scans, 0)
    assert.deepEqual(errors, [])
    console.log('PASS: reconstructed scan page does not submit another scan')

    await page.evaluate(() => {
      sessionStorage.removeItem('snapshot')
      sessionStorage.setItem('testPush', 'true')
    })
    await page.reload()
    await page.waitForFunction(() => !!window.test.pendingWatch)
    assert.deepEqual(await page.evaluate(() => ({
      counts: window.test.counts, cursors: window.test.watchRequests.map(item => item.cursor)
    })), {
      counts: { status: 0, list: 1, hardware: 0, messages: 0, scans: 0 }, cursors: ['', 'a-1']
    })
    await page.evaluate(() => {
      window.test.complete()
      window.test.pendingWatch.resolve({ cursor: 'a-2', tasksVersion: 'a-2' })
    })
    await page.waitForFunction(() => window.test.watchRequests.some(item => item.cursor === 'a-2'))
    assert.equal((await counts()).list, 2)
    await page.clock.runFor(12000)
    assert.equal((await counts()).status, 0)
    assert.equal((await counts()).list, 2)
    const oldKey = await page.evaluate(() => window.test.watchRequests[0].key)
    await hide()
    assert.deepEqual(await page.evaluate(() => window.test.stopped), [oldKey])
    await show()
    await page.evaluate(() => window.test.pendingWatch.resolve({ cursor: 'a-3', tasksVersion: 'a-3' }))
    await page.waitForFunction(key => window.test.watchRequests.some(item => item.key !== key && item.cursor === 'a-1'), oldKey)
    assert.equal((await counts()).list, 3)
    console.log('PASS: Core revisions refresh tasks without polling; hide unsubscribes and rapid reopen discards stale updates')

    await page.evaluate(() => {
      window.test.epoch = 'b'
      window.test.pendingWatch.reject(Error('Core restarted'))
    })
    await page.waitForFunction(() => window.test.counts.status === 1)
    await page.waitForFunction(() => window.test.watchRequests.some(item => item.cursor === 'b-1'))
    assert.equal((await counts()).list, 5)
    await page.evaluate(async () => {
      await window.ocm.startTask('AV_SCAN', {}, true)
      await window.ocm.startTask('AV_SCAN', {}, true)
    })
    const requestIds = await page.evaluate(() => window.test.requestIds)
    assert.equal(requestIds.length, 2)
    assert.equal(new Set(requestIds).size, 2)
    assert.ok(requestIds.every(id => /^ui-[0-9a-f]{32}$/.test(id)))
    assert.deepEqual(errors, [])
    console.log('PASS: Core restart enables fallback then reloads a fresh snapshot; each explicit submit has a distinct request ID')
  } finally {
    await browser.close()
  }
}

main().catch(error => { console.error(error); process.exitCode = 1 }).finally(() => server.close())
