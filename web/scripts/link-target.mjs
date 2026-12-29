import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import ts from 'typescript'

const source = await readFile(new URL('../src/linkTarget.ts', import.meta.url), 'utf8')
const compiled = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ES2022, target: ts.ScriptTarget.ES2022 } }).outputText
const { isExternalDocumentLink } = await import(`data:text/javascript;base64,${Buffer.from(compiled).toString('base64')}`)

const base = 'https://terminal.example.test/session/abc'
for (const href of [
  'https://other.example.org/a',
  'http://other.example.org:8080/a',
  '//other.example.org/a',
  'HTTPS://OTHER.EXAMPLE.ORG/a',
]) assert.equal(isExternalDocumentLink(href, base), true, href)
for (const href of [
  '/', '/api/health', '#top', '?q=1', '',
  'https://terminal.example.test/x',
  'https://terminal.example.test:443/x',
  'mailto:ops@example.org',
  'javascript:alert(1)',
  'data:text/html,hi',
  '/share/session-token',
]) assert.equal(isExternalDocumentLink(href, base), false, href)
