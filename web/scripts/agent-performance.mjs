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
  await page.routeWebSocket('**/ws/hosts/*/agent', socket => socket.send(JSON.stringify({ type: 'ready' })))
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/__agent_performance__.html`)
  await page.evaluate(() => {
    const messages = Array.from({ length: 180 }, (_, index) => ({
      id: `seed-${index}`,
      role: index % 2 ? 'assistant' : 'user',
      content: `## 消息 ${index}\n\n${'较长的 Markdown 内容 **加粗** 与 代码。\n'.repeat(20)}`,
    }))
    localStorage.setItem('velin-agent-conversations:approval-host', JSON.stringify([{
      id: 'large-conversation', title: '长会话', updatedAt: new Date().toISOString(), messages, history: [], proposals: [],
    }]))
  })
  await page.evaluate(() => window.agentHarness.open())
  const dialog = page.getByRole('dialog', { name: '后台 Agent · 测试主机', exact: true })
  await dialog.locator('.agent-chat-message').first().waitFor()
  assert.equal(await dialog.locator('.agent-chat-message').count(), 60, 'large conversations must initially render only the latest 60 messages')
  const earlier = dialog.locator('.agent-load-earlier')
  assert.match(await earlier.textContent(), /还有 120 条/)
  await earlier.click()
  await page.waitForFunction(() => document.querySelectorAll('.agent-chat-message').length === 120)
  assert.equal(await dialog.locator('.agent-chat-message').count(), 120, 'load earlier must append one bounded batch')
  assert.deepEqual(errors, [])
  console.log('PASS: long Agent conversations render bounded message batches and load earlier history in place')
} finally {
  await browser?.close()
  await server.close()
}
