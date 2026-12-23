import { useEffect, useMemo, useRef, useState } from 'react'
import ReactMarkdown from 'react-markdown'
import { Link, Route, Routes, useLocation } from 'react-router-dom'
import './App.css'

const GITHUB_RELEASES_URL =
  'https://api.github.com/repos/Grizak/Wick/releases?per_page=100'

type ReleaseAsset = {
  name: string
  size: number
  browser_download_url: string
}

type WickRelease = {
  version: string
  htmlUrl: string
  publishedAt?: string
  prerelease: boolean
  assets: ReleaseAsset[]
}

type ChangeEntry = {
  id: string
  title: string
  version?: string
  date?: string
  content: string
}

type ChangeIndexItem =
  | string
  | {
      name?: string
      path?: string
      file?: string
      title?: string
      version?: string
      date?: string
      content?: string
      body?: string
    }

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function getIndexItems(value: unknown): ChangeIndexItem[] {
  if (Array.isArray(value)) {
    return value.filter(
      (item): item is ChangeIndexItem =>
        typeof item === 'string' || isRecord(item),
    ) as ChangeIndexItem[]
  }
  if (!isRecord(value)) return []

  for (const key of ['changelogs', 'entries', 'files', 'items']) {
    if (Array.isArray(value[key])) return getIndexItems(value[key])
  }

  return Object.entries(value).map(([name, item]) => {
    if (typeof item === 'string') return { name, content: item }
    if (isRecord(item)) return { ...item, name: String(item.name ?? name) }
    return { name }
  })
}

function getItemString(item: ChangeIndexItem, key: string): string | undefined {
  if (typeof item === 'string') return undefined
  const value = item[key as keyof typeof item]
  return typeof value === 'string' ? value : undefined
}

function getItemPath(item: ChangeIndexItem): string | undefined {
  if (typeof item === 'string') return item
  return item.path ?? item.file ?? item.name
}

function changelogPath(path: string): string {
  const normalized = path.trim().replace(/^\/+/, '')
  if (!normalized || normalized === 'changelog') return '/changelog'
  if (normalized.startsWith('changelog/')) return `/${normalized}`

  const safePath = normalized
    .split('/')
    .filter((part) => part && part !== '.' && part !== '..')
    .map(encodeURIComponent)
    .join('/')
  return `/changelog/${safePath}`
}

function isHtmlDocument(content: string): boolean {
  return /^<(?:!doctype\s+html|html\b)/i.test(content.trimStart())
}

function titleFromMarkdown(content: string): string {
  const heading = content.match(/^\s*#\s+(.+)$/m)
  return heading?.[1]?.trim() ?? 'Release notes'
}

function sortChangelogs(entries: ChangeEntry[]): ChangeEntry[] {
  return entries.sort((left, right) => {
    if (left.date && right.date) {
      return Date.parse(right.date) - Date.parse(left.date)
    }
    return (right.version ?? '').localeCompare(left.version ?? '', undefined, {
      numeric: true,
    })
  })
}

function withoutTitleHeading(content: string, title: string): string {
  const lines = content.replace(/\r\n/g, '\n').split('\n')
  const headingIndex = lines.findIndex((line) => /^\s*#\s+/.test(line))
  if (headingIndex < 0 || lines[headingIndex].replace(/^\s*#\s+/, '').trim() !== title) {
    return content
  }
  lines.splice(headingIndex, 1)
  return lines.join('\n').trimStart()
}

function versionFromTitle(title: string): string | undefined {
  return title.match(/\bv?\d+\.\d+(?:\.\d+)?(?:[-+][\w.-]+)?\b/)?.[0]
}

function normalizeVersion(version: string): string {
  return version.replace(/^v/, '')
}

function formatDate(value?: string): string | undefined {
  if (!value) return undefined
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return new Intl.DateTimeFormat('en', {
    month: 'long',
    day: 'numeric',
    year: 'numeric',
  }).format(date)
}

function formatSize(bytes?: number): string | undefined {
  if (typeof bytes !== 'number' || bytes <= 0) return undefined
  return `${(bytes / 1_000_000).toFixed(1)} MB`
}

async function fetchJson(url: string): Promise<unknown> {
  const response = await fetch(url)
  if (!response.ok) throw new Error(`Request failed (${response.status})`)
  return response.json() as Promise<unknown>
}

async function fetchChangelogFile(item: ChangeIndexItem): Promise<ChangeEntry> {
  const content = getItemString(item, 'content') ?? getItemString(item, 'body')
  const path = getItemPath(item)
  if (content === undefined && !path) {
    throw new Error('A changelog entry is missing its file path or content.')
  }
  const responseText =
    content ??
    (path
      ? await (async () => {
          const response = await fetch(changelogPath(path))
          if (!response.ok) {
            throw new Error(`${path}: request failed (${response.status})`)
          }
          const text = await response.text()
          if (isHtmlDocument(text)) {
            throw new Error(`${path}: expected changelog content, received HTML`)
          }
          return text
        })()
      : '')
  const title = getItemString(item, 'title') ?? titleFromMarkdown(responseText)

  return {
    id: path ?? title,
    title,
    version: getItemString(item, 'version') ?? versionFromTitle(title),
    date: getItemString(item, 'date'),
    content: withoutTitleHeading(responseText.replace(/^\uFEFF/, ''), title),
  }
}

async function loadChangelogs(): Promise<ChangeEntry[]> {
  const [indexResult, directResult] = await Promise.allSettled([
    fetchJson('/changelog.index.json'),
    fetch('/changelog'),
  ])
  let directEntry: ChangeEntry | undefined

  if (directResult.status === 'fulfilled' && directResult.value.ok) {
    const response = directResult.value
    const text = await response.text()
    if (!isHtmlDocument(text)) {
      const contentType = response.headers.get('content-type') ?? ''
      if (contentType.includes('application/json')) {
        try {
          const directItems = getIndexItems(JSON.parse(text) as unknown)
          if (directItems.length > 0) {
            const entries = await Promise.all(directItems.map(fetchChangelogFile))
            if (entries.length > 0) return sortChangelogs(entries)
          }
        } catch {
          directEntry = undefined
        }
      } else if (text.trim()) {
        directEntry = {
          id: 'changelog',
          title: titleFromMarkdown(text),
          version: versionFromTitle(titleFromMarkdown(text)),
          content: withoutTitleHeading(text, titleFromMarkdown(text)),
        }
      }
    }
  }

  if (indexResult.status === 'fulfilled') {
    const items = getIndexItems(indexResult.value)
    if (items.length > 0) {
      const entries = await Promise.all(items.map(fetchChangelogFile))
      return sortChangelogs(entries)
    }
  }

  if (directEntry) return [directEntry]
  if (indexResult.status === 'rejected') throw indexResult.reason
  throw new Error('No changelog entries were found.')
}

async function loadWickReleases(): Promise<WickRelease[]> {
  const value = await fetchJson(GITHUB_RELEASES_URL)
  if (!Array.isArray(value)) {
    throw new Error('GitHub returned an invalid releases list.')
  }
  if (value.length === 0) {
    throw new Error('No Wick releases were found on GitHub.')
  }

  return value.map((item): WickRelease => {
    if (
      !isRecord(item) ||
      typeof item.tag_name !== 'string' ||
      typeof item.html_url !== 'string' ||
      typeof item.prerelease !== 'boolean' ||
      !Array.isArray(item.assets)
    ) {
      throw new Error('GitHub returned an incomplete release.')
    }

    const assets = item.assets.map((asset): ReleaseAsset => {
      if (
        !isRecord(asset) ||
        typeof asset.name !== 'string' ||
        typeof asset.size !== 'number' ||
        typeof asset.browser_download_url !== 'string'
      ) {
        throw new Error(`GitHub returned an invalid asset for ${item.tag_name}.`)
      }

      return {
        name: asset.name,
        size: asset.size,
        browser_download_url: asset.browser_download_url,
      }
    })

    return {
      version: normalizeVersion(item.tag_name),
      htmlUrl: item.html_url,
      publishedAt:
        typeof item.published_at === 'string' ? item.published_at : undefined,
      prerelease: item.prerelease,
      assets,
    }
  })
}

function MarkdownContent({ content }: { content: string }) {
  return (
    <div className="markdown-content">
      <ReactMarkdown>{content}</ReactMarkdown>
    </div>
  )
}

function ChangelogResults({
  loading,
  error,
  changelogs,
  entries,
}: {
  loading: boolean
  error: string
  changelogs: ChangeEntry[]
  entries: ChangeEntry[]
}) {
  if (loading) {
    return <div className="status-card"><span className="spinner" /> Loading the latest notes…</div>
  }
  if (error && changelogs.length === 0) {
    return (
      <div className="status-card error-card">
        <span className="status-symbol">!</span>
        <span><strong>Changelog unavailable</strong><small>{error}</small></span>
      </div>
    )
  }
  if (entries.length === 0) {
    return (
      <div className="status-card">
        {changelogs.length ? 'No updates match that search.' : 'No changelog entries have been published yet.'}
      </div>
    )
  }

  return (
    <div className="changelog-list">
      {entries.map((entry, index) => (
        <article className="changelog-entry" key={`${entry.id}-${index}`}>
          <div className="entry-marker"><span /></div>
          <div className="entry-main">
            <div className="entry-meta">
              {entry.version && <span className="version-pill">v{normalizeVersion(entry.version)}</span>}
              {formatDate(entry.date) && <time>{formatDate(entry.date)}</time>}
              {!entry.date && <span className="entry-label">{index === 0 ? 'LATEST NOTES' : 'RELEASE NOTES'}</span>}
            </div>
            <h3>{entry.title}</h3>
            <MarkdownContent content={entry.content} />
          </div>
          <span className="entry-index">{String(index + 1).padStart(2, '0')}</span>
        </article>
      ))}
    </div>
  )
}

function ScrollToHash() {
  const { hash, pathname } = useLocation()

  useEffect(() => {
    if (!hash) return
    document.getElementById(decodeURIComponent(hash.slice(1)))?.scrollIntoView()
  }, [hash, pathname])

  return null
}

function ReleaseDownloads({ release }: { release: WickRelease }) {
  if (release.assets.length === 0) {
    return <p className="empty-note">No downloadable builds listed for this version.</p>
  }

  return (
    <>
      <div className="download-grid">
        {release.assets.map((asset) => (
          <a
            className="download-link"
            href={asset.browser_download_url}
            key={asset.name}
            rel="noreferrer"
            target="_blank"
          >
            <span className="download-icon" aria-hidden="true">↓</span>
            <span className="download-copy">
              <strong>{asset.name}</strong>
              <small>GitHub release asset</small>
            </span>
            <span className="download-size">{formatSize(asset.size)}</span>
          </a>
        ))}
      </div>
    </>
  )
}

function App() {
  const searchInput = useRef<HTMLInputElement>(null)
  const [changelogs, setChangelogs] = useState<ChangeEntry[]>([])
  const [releases, setReleases] = useState<WickRelease[]>([])
  const [changelogError, setChangelogError] = useState('')
  const [releaseError, setReleaseError] = useState('')
  const [loadingChangelogs, setLoadingChangelogs] = useState(true)
  const [loadingReleases, setLoadingReleases] = useState(true)
  const [selectedVersion, setSelectedVersion] = useState('')
  const [search, setSearch] = useState('')

  useEffect(() => {
    let active = true
    loadChangelogs()
      .then((entries) => {
        if (active) setChangelogs(entries)
      })
      .catch((error: unknown) => {
        if (active) {
          setChangelogError(
            error instanceof Error ? error.message : 'Unable to load changelogs.',
          )
        }
      })
      .finally(() => {
        if (active) setLoadingChangelogs(false)
      })

    loadWickReleases()
      .then((loadedReleases) => {
        if (active) {
          setReleases(loadedReleases)
          setSelectedVersion(
            loadedReleases.find((release) => !release.prerelease)?.version ??
              loadedReleases[0]?.version ??
              '',
          )
        }
      })
      .catch((error: unknown) => {
        if (active) {
          setReleaseError(
            error instanceof Error ? error.message : 'Unable to load releases.',
          )
        }
      })
      .finally(() => {
        if (active) setLoadingReleases(false)
      })

    return () => {
      active = false
    }
  }, [])

  useEffect(() => {
    function focusSearch(event: KeyboardEvent) {
      if (
        event.key === '/' &&
        !event.ctrlKey &&
        !event.metaKey &&
        !event.altKey &&
        !(event.target instanceof HTMLInputElement) &&
        !(event.target instanceof HTMLTextAreaElement) &&
        !(event.target instanceof HTMLElement && event.target.isContentEditable)
      ) {
        event.preventDefault()
        searchInput.current?.focus()
      }
    }

    window.addEventListener('keydown', focusSearch)
    return () => window.removeEventListener('keydown', focusSearch)
  }, [])

  const filteredChangelogs = useMemo(() => {
    const query = search.trim().toLowerCase()
    if (!query) return changelogs
    return changelogs.filter((entry) =>
      `${entry.title} ${entry.version ?? ''} ${entry.content}`
        .toLowerCase()
        .includes(query),
    )
  }, [changelogs, search])

  const selectedRelease = releases.find(
    (release) => release.version === selectedVersion,
  )
  const latestStableRelease = releases.find((release) => !release.prerelease)
  const latestChangelogs = changelogs.slice(0, 3)

  return (
    <div className="site-shell">
      <header className="topbar">
        <Link className="brand" to="/" aria-label="Wick home">
          <span className="brand-mark" aria-hidden="true">w</span>
          <span>wick<span className="brand-period">.</span></span>
        </Link>
        <nav className="nav-links" aria-label="Main navigation">
          <a href="https://github.com/Grizak/Wick" rel="noreferrer" target="_blank">
            GitHub <span aria-hidden="true">↗</span>
          </a>
          <Link to="/changelogs">
            Changelog
          </Link>
          <a href="/blog/">Blog</a>
          <Link className="nav-cta" to="/#downloads">
            Get Wick <span aria-hidden="true">↗</span>
          </Link>
        </nav>
      </header>

      <main>
        <ScrollToHash />
        <Routes>
          <Route
            path="/"
            element={
              <>
        <section className="hero">
          <div className="hero-copy">
            <div className="eyebrow"><span className="live-dot" /> THE WICK CHANGELOG</div>
            <h1>Small language.<br /><span>Big ideas.</span></h1>
            <p>
              A running log of what’s new in Wick — the language that gets out
              of your way and lets you build.
            </p>
            <Link className="hero-link" to="/#updates">Explore the updates <span aria-hidden="true">↓</span></Link>
          </div>
          <div className="hero-art" aria-hidden="true">
            <div className="orbit orbit-one" />
            <div className="orbit orbit-two" />
            <div className="hero-glyph">w<span>.</span></div>
            <div className="hero-chip chip-one">WICK / LANG</div>
            <div className="hero-chip chip-two">COMPILE · RUN · REPEAT</div>
            <div className="hero-star">✳</div>
          </div>
          <div className="hero-foot">
            <span>MADE FOR CURIOSITY</span>
            <span>OPEN SOURCE <span className="hero-foot-mark">✳</span> ALWAYS EVOLVING</span>
          </div>
        </section>

        <section className="updates-section" id="updates">
          <div className="section-heading">
            <div>
              <p className="section-kicker">FROM THE WORKBENCH</p>
              <h2>Latest updates<span className="lime-period">.</span></h2>
            </div>
          </div>

          <ChangelogResults
            changelogs={changelogs}
            entries={latestChangelogs}
            error={changelogError}
            loading={loadingChangelogs}
          />
          {!loadingChangelogs && changelogs.length > 3 && (
            <div className="updates-more">
              <Link to="/changelogs">View all {changelogs.length} changelogs <span aria-hidden="true">→</span></Link>
            </div>
          )}
        </section>

        <section className="release-section" id="downloads">
          <div className="release-intro">
            <p className="section-kicker">READY WHEN YOU ARE</p>
            <h2>Pick your<br />Wick<span className="lime-period">.</span></h2>
            <p className="release-description">
              Every release, in one place. Choose a version and grab the right
              build for your machine.
            </p>
            <a
              className="release-github"
              href="https://github.com/Grizak/Wick/releases"
              rel="noreferrer"
              target="_blank"
            >
              Browse on GitHub <span aria-hidden="true">↗</span>
            </a>
            <div className="release-decoration" aria-hidden="true">W</div>
          </div>
          <div className="release-panel">
            <div className="release-panel-header">
              <div>
                <p className="section-kicker">AVAILABLE BUILDS</p>
                <h3>Downloads</h3>
              </div>
              <span className="registry-status"><span className="live-dot" /> LIVE ON GITHUB</span>
            </div>
            {loadingReleases ? (
              <div className="status-card"><span className="spinner" /> Checking GitHub Releases…</div>
            ) : releaseError ? (
              <div className="status-card error-card">
                <span className="status-symbol">!</span>
                <span><strong>Couldn’t load releases</strong><small>{releaseError}</small></span>
              </div>
            ) : (
              <>
                <div className="version-picker">
                  <label htmlFor="version-select">VERSION</label>
                  <select
                    id="version-select"
                    onChange={(event) => setSelectedVersion(event.target.value)}
                    value={selectedVersion}
                  >
                    {releases.map((release) => (
                      <option key={release.version} value={release.version}>
                        {release.version}
                        {release === latestStableRelease
                          ? ' — Latest'
                          : release.prerelease
                            ? ' — Pre-release'
                            : ''}
                      </option>
                    ))}
                  </select>
                  <span aria-hidden="true">⌄</span>
                </div>
                {selectedRelease && (
                  <div className="selected-release">
                    <div className="selected-release-title">
                      <span className="release-version">v{selectedRelease.version}</span>
                      <span className="latest-tag">
                        {selectedRelease === latestStableRelease
                          ? 'LATEST'
                          : selectedRelease.prerelease
                            ? 'PRE-RELEASE'
                            : 'RELEASE'}
                      </span>
                    </div>
                    <p>
                      {formatDate(selectedRelease.publishedAt)
                        ? `Published ${formatDate(selectedRelease.publishedAt)}`
                        : 'Wick compiler release'}
                    </p>
                    <ReleaseDownloads release={selectedRelease} />
                  </div>
                )}
              </>
            )}
            <div className="install-note">
              <span aria-hidden="true">⌘</span>
              <p>Want the source? <a href="https://github.com/Grizak/Wick" rel="noreferrer" target="_blank">Build Wick from GitHub <span aria-hidden="true">↗</span></a></p>
            </div>
          </div>
        </section>
              </>
            }
          />
          <Route
            path="/changelogs"
            element={
              <section className="updates-section changelog-page">
                <div className="section-heading">
                  <div>
                    <p className="section-kicker">THE WICK CHANGELOG</p>
                    <h2>All updates<span className="lime-period">.</span></h2>
                  </div>
                  <label className="search-box">
                    <span className="search-icon" aria-hidden="true">⌕</span>
                    <input
                      aria-label="Search changelogs"
                      onChange={(event) => setSearch(event.target.value)}
                      placeholder="Search updates"
                      ref={searchInput}
                      type="search"
                      value={search}
                    />
                    <kbd>/</kbd>
                  </label>
                </div>
                <ChangelogResults
                  changelogs={changelogs}
                  entries={filteredChangelogs}
                  error={changelogError}
                  loading={loadingChangelogs}
                />
              </section>
            }
          />
          <Route
            path="*"
            element={
              <section className="updates-section changelog-page">
                <p className="section-kicker">PAGE NOT FOUND</p>
                <h2>That page isn’t here<span className="lime-period">.</span></h2>
                <Link to="/">Back to Wick home</Link>
              </section>
            }
          />
        </Routes>
      </main>

      <footer className="footer">
        <Link className="brand footer-brand" to="/" aria-label="Wick home">
          <span className="brand-mark" aria-hidden="true">w</span><span>wick<span className="brand-period">.</span></span>
        </Link>
        <span>AN OPEN LANGUAGE FOR OPEN MINDS.</span>
        <a href="https://github.com/Grizak/Wick" rel="noreferrer" target="_blank">MADE IN THE OPEN <span aria-hidden="true">↗</span></a>
      </footer>
    </div>
  )
}

export default App
