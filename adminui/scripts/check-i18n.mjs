import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { parse } from '@babel/parser'

function* sourceFiles(directory) {
  for (const entry of readdirSync(directory, { withFileTypes: true })) {
    const path = join(directory, entry.name)
    if (entry.isDirectory()) yield* sourceFiles(path)
    else if (/\.tsx?$/.test(entry.name)) yield path
  }
}

function hasText(node) {
  if (node.type === 'StringLiteral') return Boolean(node.value.trim())
  if (node.type === 'TemplateLiteral') return node.quasis.some(part => part.value.cooked?.trim())
  if (node.type === 'ConditionalExpression') return hasText(node.consequent) && hasText(node.alternate)
  return false
}

const languages = ['Vietnamese', 'English']
let checked = 0
let failed = false
for (const path of sourceFiles('src')) {
  const source = parse(readFileSync(path, 'utf8'), {
    sourceType: 'module',
    sourceFilename: path,
    plugins: path.endsWith('.tsx') ? ['typescript', 'jsx'] : ['typescript'],
  })
  function visit(node) {
    // The admin uses t(vi, en) at the call site, with no dictionary lookup.
    if (node.type === 'CallExpression' && node.callee.type === 'Identifier' && node.callee.name === 't') {
      checked++
      const errors = languages.flatMap((language, index) => {
        const value = node.arguments[index]
        if (!value) return [`missing ${language} text`]
        return hasText(value) ? [] : [`${language} text must be a non-empty string or template`]
      })
      if (node.arguments.length > languages.length) errors.push('extra translation arguments')
      if (errors.length) {
        const { line, column } = node.loc.start
        console.error(`${path}:${line}:${column + 1}: ${errors.join(', ')}`)
        failed = true
      }
    }
    for (const child of Object.values(node)) {
      if (Array.isArray(child)) {
        for (const item of child) if (item?.type) visit(item)
      } else if (child?.type) visit(child)
    }
  }
  visit(source)
}

if (checked === 0) {
  console.error('No translation calls found in src.')
  failed = true
}
if (failed) process.exitCode = 1
else console.log(`Checked ${checked} Vietnamese and English translation pairs.`)
