// Generates the website's integration docs from each starter's own README.
//
// The generated pages are gitignored and rebuilt by `predev` / `prebuild`; the
// README stays the single source of truth. Relative links in a README resolve
// against its module directory (`starter/<name>/`) and are rewritten to
// GitHub URLs, except the README/README_CN language switcher which maps to the
// website's own routes.

import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const websiteRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const repoRoot = path.resolve(websiteRoot, '..')
const starterRoot = path.join(repoRoot, 'starter')
const repoBase = 'https://github.com/go-spring/go-spring'
const rawBase = 'https://raw.githubusercontent.com/go-spring/go-spring/master'

const targets = [
  { readme: 'README.md', outDir: path.join(websiteRoot, 'en/docs/4.integrations') },
  { readme: 'README_CN.md', outDir: path.join(websiteRoot, 'cn/docs/4.integrations') }
]

const linkRe = /(!?)\[([^\]]*)\]\(([^)]+)\)/g

function rewriteTarget(rawTarget, moduleName, isImage) {
  // external URLs, scheme-relative URLs, site-absolute paths and same-page anchors stay put
  if (/^[a-z][a-z0-9+.-]*:|^\/\/|^\//i.test(rawTarget) || rawTarget.startsWith('#')) {
    return rawTarget
  }

  const hashAt = rawTarget.indexOf('#')
  const hash = hashAt >= 0 ? rawTarget.slice(hashAt) : ''
  const targetPath = hashAt >= 0 ? rawTarget.slice(0, hashAt) : rawTarget

  if (targetPath === 'README.md') {
    return `/en/docs/4.integrations/${moduleName}${hash}`
  }
  if (targetPath === 'README_CN.md') {
    return `/docs/4.integrations/${moduleName}${hash}`
  }

  const resolved = path.posix.normalize(path.posix.join('starter', moduleName, targetPath))
  let isDir = targetPath.endsWith('/')
  if (!isDir) {
    try {
      isDir = fs.statSync(path.join(repoRoot, resolved)).isDirectory()
    } catch {
      // target missing on disk: fall back to a blob URL for the file path
    }
  }

  const encoded = encodeURI(resolved)
  const base = isImage
    ? `${rawBase}/${encoded}`
    : `${repoBase}/${isDir ? 'tree' : 'blob'}/master/${encoded}`
  return base + hash
}

function rewriteLinks(markdown, moduleName) {
  let inFence = false
  return markdown
    .split('\n')
    .map((line) => {
      if (/^\s*```/.test(line)) {
        inFence = !inFence
        return line
      }
      if (inFence) {
        return line
      }
      return line.replace(linkRe, (match, bang, text, rawTarget) => {
        const target = rawTarget.trim()
        const rewritten = rewriteTarget(target, moduleName, bang === '!')
        return `${bang}[${text}](${rewritten})`
      })
    })
    .join('\n')
}

const modules = fs
  .readdirSync(starterRoot, { withFileTypes: true })
  .filter((entry) => entry.isDirectory() && fs.existsSync(path.join(starterRoot, entry.name, 'go.mod')))
  .map((entry) => entry.name)
  .sort()

for (const { readme, outDir } of targets) {
  fs.rmSync(outDir, { recursive: true, force: true })
  fs.mkdirSync(outDir, { recursive: true })

  let count = 0
  for (const name of modules) {
    const src = path.join(starterRoot, name, readme)
    if (!fs.existsSync(src)) {
      continue
    }
    const markdown = fs.readFileSync(src, 'utf8')
    fs.writeFileSync(path.join(outDir, `${name}.md`), rewriteLinks(markdown, name))
    count++
  }
  console.log(`[sync-starter-docs] ${path.relative(websiteRoot, outDir)}: ${count} modules`)
}
