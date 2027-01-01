import { defineConfig } from 'vitepress'

const base = process.env.DOCS_BASE ?? '/'

export default defineConfig({
  title: 'Kranz',
  description: 'Run your dev stack across local processes, containers, WSL2, and SSH from the terminal, and let your coding agent join the same running services through MCP.',
  base,
  cleanUrls: true,
  lastUpdated: true,
  head: [
    ['meta', { name: 'theme-color', content: '#0b0f15' }],
    ['link', { rel: 'icon', href: `${base}favicon.svg`, type: 'image/svg+xml' }]
  ],
  themeConfig: {
    // The header uses a compact variant whose hub is large enough to read at
    // navigation size; the full mark stays on the home page and in the README.
    logo: {
      light: '/logo-mark-light.svg',
      dark: '/logo-mark.svg',
      alt: 'Kranz'
    },
    siteTitle: 'Kranz',
    nav: [
      { text: 'Download', link: '/#download' },
      { text: 'Guide', link: '/guide/getting-started' },
      { text: 'Reference', link: '/reference/configuration' },
      { text: 'Examples', link: '/examples' },
      { text: 'Releases', link: 'https://github.com/kranz-org/kranz/releases' }
    ],
    sidebar: [
      {
        text: 'Guide',
        items: [
          { text: 'What is Kranz?', link: '/guide/what-is-kranz' },
          { text: 'Installation', link: '/guide/installation' },
          { text: 'Getting started', link: '/guide/getting-started' },
          { text: 'Core concepts', link: '/guide/core-concepts' }
        ]
      },
      {
        text: 'Interfaces',
        items: [
          { text: 'TUI', link: '/guide/tui' },
          { text: 'CLI', link: '/guide/cli-workflow' },
          { text: 'MCP', link: '/guide/mcp' }
        ]
      },
      {
        text: 'Workflows',
        items: [
          { text: 'Configuration', link: '/guide/configuration' },
          { text: 'Environments & containers', link: '/guide/environments' },
          { text: 'Composing configurations', link: '/guide/composition' },
          { text: 'Lifecycle', link: '/guide/lifecycle' },
          { text: 'Actions', link: '/guide/actions' },
          { text: 'Health and dependencies', link: '/guide/health-and-dependencies' },
          { text: 'Logs, runs, and ports', link: '/guide/logs-and-ports' },
          { text: 'Appearance', link: '/guide/appearance' },
          { text: 'Troubleshooting', link: '/guide/troubleshooting' }
        ]
      },
      {
        text: 'Reference',
        items: [
          { text: 'Configuration reference', link: '/reference/configuration' },
          { text: 'Annotated kranz.yaml', link: '/reference/kranz-yaml' },
          { text: 'CLI command reference', link: '/reference/cli' },
          { text: 'MCP server reference', link: '/reference/mcp' },
          { text: 'Keyboard shortcuts', link: '/reference/controls' },
          { text: 'Process Compose', link: '/reference/process-compose' }
        ]
      },
      {
        text: 'Upgrading',
        items: [
          { text: 'Kranz 0.23.0', link: '/releases/0.23.0' },
          { text: 'Kranz 0.22.0', link: '/releases/0.22.0' },
          { text: 'Kranz 0.21.1', link: '/releases/0.21.1' },
          { text: 'Kranz 0.21.0', link: '/releases/0.21.0' },
          { text: 'Kranz 0.20.1', link: '/releases/0.20.1' },
          { text: 'Kranz 0.20.0', link: '/releases/0.20.0' },
          { text: 'Kranz 0.19.1', link: '/releases/0.19.1' },
          { text: 'Kranz 0.19.0', link: '/releases/0.19.0' },
          { text: 'Kranz 0.18.1', link: '/releases/0.18.1' },
          { text: 'Kranz 0.18.0', link: '/releases/0.18.0' },
          { text: 'Kranz 0.17.1', link: '/releases/0.17.1' },
          { text: 'Kranz 0.17.0', link: '/releases/0.17.0' },
          { text: 'Kranz 0.16.5', link: '/releases/0.16.5' },
          { text: 'Upgrading to 0.16.1', link: '/releases/0.16.1' },
          { text: 'Upgrading to 0.15', link: '/releases/0.15.0' },
          { text: 'Upgrading to 0.8', link: '/releases/0.8.0' }
        ]
      },
      {
        text: 'Runnable examples',
        items: [
          { text: 'Choose an example', link: '/examples' },
          { text: 'MoonFlight showcase', link: '/examples/moonflight' },
          { text: 'Environments & topology', link: '/examples/environments' },
          { text: 'Procfile quickstart', link: '/examples/procfile' },
          { text: 'Native YAML', link: '/examples/native' },
          { text: 'Your own log tools', link: '/examples/log-tools' },
          { text: 'Detached lifecycle', link: '/examples/lifecycle' },
          { text: 'Prerequisites', link: '/examples/prerequisites' },
          { text: 'Action parameters', link: '/examples/action-parameters' },
          { text: 'Process Compose', link: '/examples/process-compose' },
          { text: 'Configuration composition', link: '/examples/composition' },
          { text: 'TUI dependency viewer', link: '/examples/dependency-viewer' },
          { text: 'Full dependency graph', link: '/examples/full-stack' },
          { text: 'Runtime ports', link: '/examples/runtime-ports' },
          { text: 'Resource monitor', link: '/examples/resource-monitor' },
          { text: 'Shutdown progress', link: '/examples/shutdown-progress' },
          { text: 'MCP shared runtime', link: '/examples/mcp-shared-runtime' }
        ]
      }
    ],
    socialLinks: [
      { icon: 'github', link: 'https://github.com/kranz-org/kranz' }
    ],
    search: { provider: 'local' },
    footer: {
      message: 'Released under the MIT License.',
      copyright: 'Copyright © Kranz contributors'
    },
    editLink: {
      pattern: 'https://github.com/kranz-org/kranz/edit/main/docs/:path',
      text: 'Edit this page on GitHub'
    }
  }
})
