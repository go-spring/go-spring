import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vitepress'

const websiteRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const repoRoot = path.resolve(websiteRoot, '..')
const repoUrl = 'https://github.com/go-spring/go-spring'

// Import name -> module directory, derived from the Go modules on disk so the
// list cannot drift from the repository.
const goImportModules: Record<string, string> = (() => {
  const modules: Record<string, string> = {}
  const addModule = (relDir: string) => {
    if (fs.existsSync(path.join(repoRoot, relDir, 'go.mod'))) {
      modules[path.basename(relDir)] = relDir
    }
  }
  for (const rootModule of ['spring', 'log', 'stdlib']) {
    addModule(rootModule)
  }
  for (const parent of ['starter', 'gs', 'gs/experimental']) {
    const dir = path.join(repoRoot, parent)
    if (!fs.existsSync(dir)) {
      continue
    }
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
      if (entry.isDirectory()) {
        addModule(`${parent}/${entry.name}`)
      }
    }
  }
  return modules
})()

const goImportPages = fs
  .readdirSync(path.join(websiteRoot, 'go-import'))
  .filter((file) => file.endsWith('.md'))
  .map((file) => file.replace(/\.md$/, ''))

const goImportRewrites = Object.fromEntries(
  goImportPages.map((name) => [`go-import/${name}.md`, `${name}/index.md`])
)

// Starter integration pages are generated from each starter's README by
// scripts/sync-starter-docs.mjs; the sidebar follows the same README set.
const starterIntegrationItems = (readmeFile: string, prefix: string) =>
  fs
    .readdirSync(path.join(repoRoot, 'starter'), { withFileTypes: true })
    .filter((entry) => entry.isDirectory())
    .map((entry) => entry.name)
    .filter(
      (name) =>
        fs.existsSync(path.join(repoRoot, 'starter', name, 'go.mod')) &&
        fs.existsSync(path.join(repoRoot, 'starter', name, readmeFile))
    )
    .sort()
    .map((name) => ({ text: name, link: `${prefix}/docs/4.integrations/${name}` }))

const goImportHeadTags = (relativePath: string) => {
  const moduleName = relativePath
    .replace(/^go-import\//, '')
    .replace(/\/index\.md$/, '')
    .replace(/\.md$/, '')
  const moduleSubdir = goImportModules[moduleName]

  if (!moduleSubdir) {
    return []
  }

  const importPrefix = `go-spring.org/${moduleName}`
  const sourceDir = `${repoUrl}/tree/master/${moduleSubdir}`
  const sourceFile = `${repoUrl}/blob/master/${moduleSubdir}{/dir}/{file}#L{line}`

  return [
    ['meta', { name: 'go-import', content: `${importPrefix} git ${repoUrl} ${moduleSubdir}` }],
    ['meta', {
      name: 'go-source',
      content: `${importPrefix} ${sourceDir} ${sourceDir}{/dir} ${sourceFile}`
    }]
  ]
}

const zhNav = [
  { text: '概览', link: '/docs/0.overview/01-overview' },
  { text: '快速开始', link: '/docs/1.getting-started/getting-started' },
  { text: '指南', link: '/docs/2.guides/01-configuration' },
  { text: '示例', link: '/docs/3.examples/examples' },
  { text: '参与贡献', link: '/docs/6.contributing' }
]

const enNav = [
  { text: 'Overview', link: '/en/docs/0.overview/01-overview' },
  { text: 'Getting Started', link: '/en/docs/1.getting-started/getting-started' },
  { text: 'Guides', link: '/en/docs/2.guides/01-configuration' },
  { text: 'Examples', link: '/en/docs/3.examples/examples' },
  { text: 'Contributing', link: '/en/docs/6.contributing' }
]

const zhSidebar = [
  {
    text: '介绍',
    items: [
      { text: '项目概览', link: '/docs/0.overview/01-overview' },
      { text: 'AI 研发工程化', link: '/docs/0.overview/02-ai-engineering' },
      { text: 'Claude 最佳实践', link: '/docs/0.overview/03-claude-best-practices' },
      { text: '快速开始', link: '/docs/1.getting-started/getting-started' }
    ]
  },
  {
    text: '指南',
    items: [
      { text: '配置管理', link: '/docs/2.guides/01-configuration' },
      { text: 'IoC 容器', link: '/docs/2.guides/02-ioc-container' },
      { text: '应用启动与停止', link: '/docs/2.guides/03-app-start-stop' },
      { text: '日志系统', link: '/docs/2.guides/04-logging' },
      { text: 'HTTP 服务', link: '/docs/2.guides/05-http-server' },
      { text: '组件机制', link: '/docs/2.guides/06-components' },
      { text: '测试支持', link: '/docs/2.guides/07-testing' },
      { text: 'HTTP 代码生成', link: '/docs/2.guides/08-http-gen' }
    ]
  },
  {
    text: '示例',
    items: [
      { text: '示例总览', link: '/docs/3.examples/examples' }
    ]
  },
  {
    text: '集成',
    items: starterIntegrationItems('README_CN.md', '')
  },
  {
    text: '更多',
    items: [
      { text: 'FAQ', link: '/docs/5.faq' },
      { text: '参与贡献', link: '/docs/6.contributing' },
      { text: '更新日志', link: '/docs/7.changelog' }
    ]
  }
]

const enSidebar = [
  {
    text: 'Introduction',
    items: [
      { text: 'Overview', link: '/en/docs/0.overview/01-overview' },
      { text: 'AI Engineering', link: '/en/docs/0.overview/02-ai-engineering' },
      { text: 'Claude Best Practices', link: '/en/docs/0.overview/03-claude-best-practices' },
      { text: 'Getting Started', link: '/en/docs/1.getting-started/getting-started' }
    ]
  },
  {
    text: 'Guides',
    items: [
      { text: 'Configuration', link: '/en/docs/2.guides/01-configuration' },
      { text: 'IoC Container', link: '/en/docs/2.guides/02-ioc-container' },
      { text: 'App Start/Stop', link: '/en/docs/2.guides/03-app-start-stop' },
      { text: 'Logging', link: '/en/docs/2.guides/04-logging' },
      { text: 'HTTP Server', link: '/en/docs/2.guides/05-http-server' },
      { text: 'Components', link: '/en/docs/2.guides/06-components' },
      { text: 'Testing', link: '/en/docs/2.guides/07-testing' },
      { text: 'HTTP Gen', link: '/en/docs/2.guides/08-http-gen' }
    ]
  },
  {
    text: 'Examples',
    items: [
      { text: 'Examples', link: '/en/docs/3.examples/examples' }
    ]
  },
  {
    text: 'Integrations',
    items: starterIntegrationItems('README.md', '/en')
  },
  {
    text: 'More',
    items: [
      { text: 'FAQ', link: '/en/docs/5.faq' },
      { text: 'Contributing', link: '/en/docs/6.contributing' },
      { text: 'Changelog', link: '/en/docs/7.changelog' }
    ]
  }
]

export default defineConfig({
  title: 'Go-Spring',
  description: 'Documentation for Go-Spring',
  head: [['link', { rel: 'icon', href: '/logo.png' }]],
  transformPageData(pageData) {
    pageData.frontmatter.head ??= []
    pageData.frontmatter.head.push(...goImportHeadTags(pageData.relativePath))
  },
  outDir: '../docs',
  cleanUrls: true,
  rewrites: {
    'cn/:path(.*)': ':path',
    ...goImportRewrites
  },
  themeConfig: {
    logo: '/logo.png',
    socialLinks: [
      { icon: 'github', link: 'https://github.com/go-spring/go-spring' }
    ]
  },
  locales: {
    root: {
      label: '简体中文',
      lang: 'zh-CN',
      title: 'Go-Spring',
      description: 'Go-Spring 中文文档',
      themeConfig: {
        nav: zhNav,
        sidebar: zhSidebar
      }
    },
    en: {
      label: 'English',
      lang: 'en-US',
      title: 'Go-Spring',
      description: 'Documentation for Go-Spring',
      themeConfig: {
        nav: enNav,
        sidebar: enSidebar
      }
    }
  }
})
