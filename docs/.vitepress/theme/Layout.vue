<script setup lang="ts">
import { useData, withBase } from 'vitepress'
import DefaultTheme from 'vitepress/theme'
import sharedRuntimeDemo from '../../assets/mcp-shared-runtime.gif'
import sharedRuntimeStill from '../../assets/mcp-shared-runtime-still.png'
import windowsIcon from '../../assets/platform-windows.svg'
import linuxIcon from '../../assets/platform-linux.png'
import appleIcon from '../../assets/platform-apple.svg'

const { frontmatter } = useData()
const releases = 'https://github.com/kranz-org/kranz/releases'
const platforms = [
  {
    name: 'Windows', icon: windowsIcon, target: 'Windows', format: 'zip',
    architectures: [{ target: 'x86_64', label: 'x64' }, { target: 'arm64', label: 'ARM64' }],
  },
  {
    name: 'Linux', icon: linuxIcon, target: 'Linux', format: 'tar.gz',
    architectures: [{ target: 'x86_64', label: 'x86-64' }, { target: 'arm64', label: 'ARM64' }],
  },
  {
    name: 'macOS', icon: appleIcon, target: 'Darwin', format: 'tar.gz',
    architectures: [{ target: 'arm64', label: 'Apple silicon' }, { target: 'x86_64', label: 'Intel' }],
  },
]
</script>

<template>
  <DefaultTheme.Layout>
    <template #home-hero-before>
      <div v-if="frontmatter.productHero" class="product-home">
        <section class="product-intro" aria-labelledby="product-title">
          <h1 id="product-title">
            {{ frontmatter.productHero.title }}
            <span>{{ frontmatter.productHero.titleContinuation }}</span>
          </h1>
          <p>{{ frontmatter.productHero.summary }}</p>
          <div class="product-actions">
            <a class="product-primary" href="#download">Download Kranz</a>
            <a :href="withBase('/guide/getting-started')">Quickstart</a>
          </div>
        </section>

        <section id="download" class="product-downloads" aria-labelledby="download-title">
          <div class="product-download-heading">
            <h2 id="download-title">Downloads</h2>
            <span>v{{ frontmatter.productHero.release }}</span>
          </div>
          <ul class="platform-downloads">
            <li v-for="platform in platforms" :key="platform.name">
              <h3>
                <img class="platform-icon" :class="{ 'platform-icon--apple': platform.target === 'Darwin' }" :src="platform.icon" width="20" height="20" alt="">
                {{ platform.name }}
              </h3>
              <div class="platform-architectures">
                <a v-for="architecture in platform.architectures"
                   :key="architecture.target"
                   :href="`${releases}/download/v${frontmatter.productHero.release}/kranz_${frontmatter.productHero.release}_${platform.target}_${architecture.target}.${platform.format}`"
                   :aria-label="`Download Kranz for ${platform.name} (${architecture.label})`">
                  {{ architecture.label }}
                  <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                    <path d="M8 2.5v8m-3-3 3 3 3-3M3 12.5v1h10v-1" />
                  </svg>
                </a>
              </div>
            </li>
          </ul>
          <div class="product-download-links">
            <a :href="withBase('/guide/installation')">Installation guide</a>
            <a :href="releases + '/tag/v' + frontmatter.productHero.release">Release notes &amp; checksums</a>
          </div>
        </section>

        <figure class="product-demo">
          <div class="demo-frame">
            <picture>
              <source media="(prefers-reduced-motion: reduce)" :srcset="sharedRuntimeStill">
              <img :src="sharedRuntimeDemo" :alt="frontmatter.productHero.demoAlt" width="1200" height="620">
            </picture>
          </div>
          <figcaption>
            <span>Restarting an API through MCP</span>
            <a :href="withBase('/examples/mcp-shared-runtime')">Run the demo</a>
          </figcaption>
        </figure>
      </div>
    </template>
  </DefaultTheme.Layout>
</template>
