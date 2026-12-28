import assert from 'node:assert/strict'
import { fileURLToPath } from 'node:url'
import { createServer } from 'vite'
import { chromium } from 'playwright-core'

const entry = `
import { createApp, h, ref } from 'vue'
import ElementPlus from 'element-plus'
import AgentDialog from '/src/components/AgentDialog.vue'
import '/src/styles.css'
import '/src/styles-refresh.css'
import '/src/styles-polish.css'
const open = ref(false)
window.agentHarness = { open() { open.value = true } }
createApp({ render: () => h(AgentDialog, {
  modelValue: open.value,
  'onUpdate:modelValue': value => { open.value = value },
  host: { id: 'approval-host', name: '测试主机', address: 'test.invalid', username: 'dev', credentialID: 'saved' },
}) }).use(ElementPlus).mount('#app')
`
const server = await createServer({
  root: fileURLToPath(new URL('..', import.meta.url)),
  server: { host: '127.0.0.1', port: 0 },
  optimizeDeps: { esbuildOptions: { target: 'esnext' } },
  plugins: [{
    name: 'agent-performance-fixture',
    resolveId(id) { if (id === '/__agent_performance__.js') return id },
    load(id) { if (id === '/__agent_performance__.js') return entry },
    configureServer(vite) {
      vite.middlewares.use('/__agent_performance__.html', (_request, response) => {
        response.setHeader('Content-Type', 'text/html')
        response.end('<div id="app"></div><script type="module" src="/__agent_performance__.js"></script>')
      })
    },
  }],
})
let browser
try {
  await server.listen()
  browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || '/usr/bin/chromium', args: ['--no-sandbox'] })
  const page = await browser.newPage({ viewport: { width: 1280, height: 820 } })
  const errors = []
  page.on('pageerror', error => errors.push(error.message))
  await page.route('**/api/**', route => {
    const path = new URL(route.request().url()).pathname
    const json = path === '/api/csrf' ? { token: 'fixture' }
      : path === '/api/agent/models' ? { models: [{ id: 'fixture-model', contextWindow: 128000 }], defaultModel: 'fixture-model' }
      : { state: 'connected', aiConfigured: true, model: 'fixture-model' }
    return route.fulfill({ json })
  })
  await page.routeWebSocket('**/ws/hosts/*/agent', socket => {
    socket.send(JSON.stringify({ type: 'ready', taskLoop: true }))
    socket.onMessage(raw => {
      const request = JSON.parse(String(raw))
      if (request.type !== 'run') return
      const event = task => socket.send(JSON.stringify({ type: 'task', requestID: request.requestID, task }))
      event({ type: 'assistant_start', state: 'running' })
      for (let index = 0; index < 500; index++) {
        event({ type: 'assistant_delta', delta: `输出片段 ${index} ${'abcdefghij'.repeat(20)}\n` })
      }
      event({ type: 'assistant_end', response: { message: '流式压力任务完成' } })
      socket.send(JSON.stringify({ type: 'done', requestID: request.requestID, run: {
        state: 'completed', message: '流式压力任务完成', verification: '',
        history: [{ role: 'user', content: '流式压力任务' }, { role: 'assistant', content: '流式压力任务完成' }],
      } }))
    })
  })
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/__agent_performance__.html`)
  await page.waitForFunction(() => Boolean(window.agentHarness))
  await page.evaluate(() => {
    const messages = Array.from({ length: 120 }, (_, index) => ({
      id: `seed-${index}`,
      role: index % 2 ? 'assistant' : 'user',
      content: `## 消息 ${index}\n\n${'较长的 Markdown 内容 **加粗** 与 `代码`。\n'.repeat(600)}`,
    }))
    localStorage.setItem('velin-agent-conversations:approval-host', JSON.stringify([{
      id: 'large-conversation', title: '长会话', updatedAt: new Date().toISOString(), messages, history: [], proposals: [],
    }]))
    window.__agentGaps = []
    let previous = performance.now()
    window.__agentGapTimer = setInterval(() => {
      const now = performance.now()
      window.__agentGaps.push(now - previous)
      previous = now
    }, 16)
  })
  const openStarted = Date.now()
  await page.evaluate(() => window.agentHarness.open())
  const dialog = page.getByRole('dialog', { name: '后台 Agent · 测试主机', exact: true })
  await dialog.locator('.agent-chat-message').first().waitFor({ timeout: 10_000 })
  const openElapsed = Date.now() - openStarted
  await page.waitForTimeout(350)
  const initialCount = await dialog.locator('.agent-chat-message').count()
  assert.ok(initialCount > 0 && initialCount <= 30, 'large conversations must start with a bounded recent window')
  const performanceMetrics = await page.evaluate(() => ({
    maxGap: Math.max(...window.__agentGaps),
    chatHTML: document.querySelector('.agent-chat-log')?.innerHTML.length || 0,
  }))
  assert.ok(openElapsed < 2_000, `opening a large Agent conversation blocked for ${openElapsed} ms`)
  assert.ok(performanceMetrics.maxGap < 1_000, `Agent rendering stalled the main thread for ${performanceMetrics.maxGap} ms`)
  assert.ok(performanceMetrics.chatHTML < 500_000, `Agent conversation produced ${performanceMetrics.chatHTML} HTML characters`)
  assert.ok(await dialog.locator('.agent-large-message').count() > 0, 'oversized Markdown must use bounded plain-text rendering')
  const scrollState = await dialog.locator('.agent-window-body').evaluate(element => {
    element.scrollTop = 0
    return { top: element.scrollTop, height: element.scrollHeight, client: element.clientHeight }
  })
  assert.equal(scrollState.top, 0, 'large Agent conversation must remain scrollable')
  assert.ok(scrollState.height > scrollState.client, 'large Agent conversation must preserve its scroll range')
  const earlier = dialog.locator('.agent-load-earlier')
  assert.match(await earlier.textContent(), /还有 \d+ 条/)
  await earlier.click()
  await page.waitForFunction(count => document.querySelectorAll('.agent-chat-message').length > count, initialCount)
  assert.ok(await dialog.locator('.agent-chat-message').count() > initialCount, 'load earlier must reveal another bounded batch')
  await page.evaluate(() => { window.__agentGaps = [] })
  const input = dialog.getByPlaceholder('输入要在主机上完成的任务')
  await input.fill('流式压力任务')
  await input.press('Enter')
  await page.waitForFunction(() => document.querySelector('.agent-task-status')?.dataset.state === 'completed')
  await page.waitForTimeout(450)
  const streamingMaxGap = await page.evaluate(() => Math.max(...window.__agentGaps))
  assert.ok(streamingMaxGap < 1_000, `streaming Agent output stalled the main thread for ${streamingMaxGap} ms`)
  assert.deepEqual(errors, [])
  console.log(`PASS: long Agent conversations open in ${openElapsed} ms with a ${Math.round(performanceMetrics.maxGap)} ms max gap; 500 streamed deltas stay under ${Math.round(streamingMaxGap)} ms`)
} finally {
  await browser?.close()
  await server.close()
}
