<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  Search,
  X,
  Copy,
  RefreshCw,
  Bookmark,
  BookmarkPlus,
  BookmarkCheck,
  Sparkles,
  ShieldCheck,
  AlertTriangle,
  Radio,
  Check,
} from 'lucide-vue-next'
import {
  apiFetch,
  streamSearch,
  copyText,
  formatTime,
  parseTimeMs,
  AuthRequiredError,
  extractPasscode,
  withPasscode,
  isFixedEdition,
} from '../api'
import {
  PLATFORMS,
  getPlatformMeta,
  getStatusMeta,
  effectiveStatus,
  type SearchResponse,
  type UnifiedResource,
  type ResourceLink,
  type StreamLinkPayload,
  type StreamProgress,
  type SourceConfigItem,
} from '../types'

const props = defineProps<{ prefill: string; seed: number; bookmarkSeed: number; authenticated: boolean }>()
const emit = defineEmits<{ (e: 'subscribe'): void; (e: 'bookmark-saved'): void; (e: 'auth-required'): void }>()

const query = ref('')
const selectedPlatform = ref('')
const sortMode = ref<'relevance' | 'updated'>('relevance')
const selectedSource = ref('')
const sourceChoices = ref<SourceConfigItem[]>([])
const fixedEdition = isFixedEdition()

async function loadSourceChoices() {
  if (fixedEdition || !props.authenticated) {
    sourceChoices.value = []
    return
  }
  try {
    const res = await apiFetch<{ sources: SourceConfigItem[] }>('/api/console/sources-config')
    sourceChoices.value = (res.sources || []).filter((s) => s.enabled)
  } catch {
    // 来源下拉加载失败不影响正常搜索（默认全部来源）。
  }
}

interface ResultRow {
  key: string
  rank: number
  index: number
  item: UnifiedResource
  link: ResourceLink
}

const hasSearched = ref(false)
const loading = ref(false)
const rows = ref<ResultRow[]>([])
const response = ref<SearchResponse | null>(null)
const errorMsg = ref('')
const inputRef = ref<HTMLInputElement | null>(null)
const abortCtrl = ref<AbortController | null>(null)
const requestSeq = ref(0)

const stats = ref<StreamProgress>({
  checked: 0,
  usable: 0,
  hidden: 0,
  pending: 0,
  target: 30,
  took_ms: 0,
})

const savedKeys = ref<Set<string>>(new Set())
const verifyingKey = ref('')

const HISTORY_KEY = 'qidian_recent_searches'
const recentQueries = ref<string[]>([])

function loadRecentQueries() {
  try {
    const raw = JSON.parse(localStorage.getItem(HISTORY_KEY) || '[]')
    if (Array.isArray(raw)) recentQueries.value = raw.filter((x) => typeof x === 'string' && x.trim()).slice(0, 8)
  } catch {
    recentQueries.value = []
  }
}

function rememberQuery(q: string) {
  const v = q.trim()
  if (!v) return
  recentQueries.value = [v, ...recentQueries.value.filter((x) => x !== v)].slice(0, 8)
  try {
    localStorage.setItem(HISTORY_KEY, JSON.stringify(recentQueries.value))
  } catch {
    // localStorage may be disabled in private mode
  }
}

function clearRecentQueries() {
  recentQueries.value = []
  try {
    localStorage.removeItem(HISTORY_KEY)
  } catch {
    // ignore
  }
}

function pickRecentQuery(q: string) {
  query.value = q
  runSearch(true)
}

const toastMsg = ref('')
const toastType = ref<'ok' | 'warn' | 'err'>('ok')
let toastTimer: number | undefined

function showToast(msg: string, type: 'ok' | 'warn' | 'err' = 'ok') {
  toastMsg.value = msg
  toastType.value = type
  if (toastTimer) window.clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => {
    toastMsg.value = ''
  }, 2400)
}

function linkKey(l: ResourceLink) {
  return `${l.platform}:${l.share_id || l.url}`
}

function rowKey(item: UnifiedResource, l: ResourceLink) {
  return `${item.id}|${linkKey(l)}`
}

function linkPasscode(link: ResourceLink): string {
  return (link.pwd || extractPasscode(link.url) || '').trim()
}

function linkHref(row: ResultRow): string {
  return withPasscode(row.link.url, linkPasscode(row.link), row.link.platform)
}

function rowMeta(row: ResultRow) {
  return getPlatformMeta(row.link.platform || row.item.platforms?.[0])
}

function rowStatus(row: ResultRow) {
  return getStatusMeta(effectiveStatus(row.link.status, linkPasscode(row.link)))
}

function upsertRow(item: UnifiedResource, l: ResourceLink, rank: number, index: number) {
  const key = rowKey(item, l)
  const existing = rows.value.find((r) => r.key === key)
  if (existing) {
    existing.link = l
    existing.item = { ...item, links: [l] }
    existing.rank = Math.min(existing.rank, rank)
  } else {
    rows.value.push({ key, rank, index, item: { ...item, links: [l] }, link: l })
  }
  rows.value.sort((a, b) => a.rank - b.rank || a.index - b.index)
}

function handleLink(payload: StreamLinkPayload) {
  upsertRow(payload.item, payload.link, payload.rank ?? rows.value.length, payload.index ?? rows.value.length + 1)
  stats.value = {
    ...stats.value,
    checked: payload.checked ?? stats.value.checked,
    usable: payload.usable ?? rows.value.length,
    hidden: payload.hidden ?? stats.value.hidden,
    pending: payload.pending ?? stats.value.pending,
    target: payload.target ?? stats.value.target,
    searching: false,
    took_ms: payload.took_ms ?? stats.value.took_ms,
  }
}

function handleProgress(p: StreamProgress) {
  stats.value = { ...stats.value, ...p }
}

function buildParams(): string {
  const p = new URLSearchParams()
  p.set('q', query.value.trim())
  p.set('page_size', '30')
  p.set('verify', 'stream')
  if (sortMode.value) p.set('sort', sortMode.value)
  if (selectedSource.value) p.set('sources', selectedSource.value)
  return p.toString()
}

async function runSearch(recordHistory = false) {
  const q = query.value.trim()
  if (!q) {
    // 首页 / 空关键词不请求后端，也不展示任何资源。
    hasSearched.value = false
    rows.value = []
    response.value = null
    errorMsg.value = ''
    return
  }
  if (recordHistory) rememberQuery(q)
  if (abortCtrl.value) abortCtrl.value.abort()
  const seq = ++requestSeq.value
  abortCtrl.value = new AbortController()
  hasSearched.value = true
  loading.value = true
  rows.value = []
  response.value = null
  errorMsg.value = ''
  stats.value = { checked: 0, usable: 0, hidden: 0, pending: 0, target: 30, took_ms: 0, searching: true }

  try {
    await streamSearch(`/api/console/search/stream?${buildParams()}`, {
      signal: abortCtrl.value.signal,
      onLink: (payload: StreamLinkPayload) => {
        if (seq !== requestSeq.value) return
        handleLink(payload)
      },
      onProgress: (p: StreamProgress) => {
        if (seq !== requestSeq.value) return
        handleProgress(p)
      },
      onComplete: (payload: SearchResponse) => {
        if (seq !== requestSeq.value) return
        response.value = payload
        // JSON fallback path (no SSE): flatten verified items into rows.
        if (rows.value.length === 0 && payload.items?.length) {
          let rank = 0
          let idx = 0
          for (const item of payload.items) {
            for (const l of item.links || []) {
              const eff = effectiveStatus(l.status, l.pwd)
              if (eff === 'valid') {
                rank++
                idx++
                const key = rowKey(item, l)
                if (rows.value.some((r) => r.key === key)) continue
                rows.value.push({ key, rank: rank * 100000, index: idx, item: { ...item, links: [l] }, link: l })
              }
            }
          }
          rows.value.sort((a, b) => a.rank - b.rank || a.index - b.index)
        }
        stats.value = {
          ...stats.value,
          checked: payload.verified_count ?? stats.value.checked,
          hidden: payload.filtered_count ?? stats.value.hidden,
          usable: rows.value.length,
          pending: 0,
          done: true,
          searching: false,
          took_ms: payload.took_ms ?? stats.value.took_ms,
        }
        loading.value = false
      },
    })
  } catch (e: any) {
    if (e?.name === 'AbortError') return
    if (e instanceof AuthRequiredError) {
      emit('auth-required')
      return
    }
    if (seq === requestSeq.value) {
      errorMsg.value = e?.message || '搜索请求失败，请检查服务状态'
    }
  } finally {
    if (seq === requestSeq.value) {
      loading.value = false
      stats.value = { ...stats.value, searching: false, pending: 0 }
    }
  }
}

function submitSearch() {
  if (!query.value.trim()) {
    inputRef.value?.focus()
    showToast('请输入关键词后再搜索', 'warn')
    hasSearched.value = false
    rows.value = []
    response.value = null
    return
  }
  runSearch(true)
}

function clearSearch() {
  if (abortCtrl.value) abortCtrl.value.abort()
  requestSeq.value++
  query.value = ''
  selectedPlatform.value = ''
  sortMode.value = 'relevance'
  hasSearched.value = false
  loading.value = false
  rows.value = []
  response.value = null
  errorMsg.value = ''
  inputRef.value?.focus()
}

function pickPlatform(id: string) {
  selectedPlatform.value = selectedPlatform.value === id ? '' : id
}

async function copyWithToast(text: string, label = '已复制') {
  if (!text) return
  const ok = await copyText(text)
  showToast(ok ? label : '复制失败，请手动复制', ok ? 'ok' : 'err')
}

function onOpenRow(row: ResultRow) {
  const pwd = linkPasscode(row.link)
  if (pwd) {
    // 打开链接的同时把提取码放进剪贴板，防止部分网盘无法从 URL 自动带码。
    void copyText(pwd)
  }
}

function copyLink(row: ResultRow) {
  void copyWithToast(linkHref(row), '链接已复制')
}

async function reverifyRow(row: ResultRow) {
  if (verifyingKey.value) return
  verifyingKey.value = row.key
  try {
    const res = await apiFetch<{ ok: boolean; links: ResourceLink[] }>('/api/console/verify', {
      method: 'POST',
      body: JSON.stringify({ force: true, links: [row.link] }),
    })
    const updated = res.links?.[0]
    if (!updated) return
    const eff = effectiveStatus(updated.status, updated.pwd || linkPasscode(row.link))
    if (eff === 'valid') {
      row.link = { ...row.link, ...updated }
      if (row.link.status === 'pwd_required') row.link.status = 'valid'
      row.item = {
        ...row.item,
        links: [row.link],
        updated_at: updated.updated_at || row.item.updated_at,
      }
      showToast(`${rowMeta(row).label} 检测完成：有效`, 'ok')
    } else {
      // 失效 / 无法确认的链接不再留在列表中。
      const hidden = (response.value?.filtered_count || stats.value.hidden) + 1
      rows.value = rows.value.filter((r) => r.key !== row.key)
      stats.value = { ...stats.value, hidden }
      if (response.value) response.value.filtered_count = hidden
      showToast(`链接${updated.status === 'invalid' ? '已失效' : '暂无法确认'}，已从列表移除`, 'warn')
    }
  } catch (e: any) {
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '检测失败', 'err')
  } finally {
    verifyingKey.value = ''
  }
}

async function loadSavedLinks() {
  if (!props.authenticated) {
    savedKeys.value = new Set()
    return
  }
  try {
    const res = await apiFetch<{ items?: Array<{ platform?: string; share_id?: string; url?: string }> }>(
      '/api/console/subscriptions/links',
    )
    const next = new Set<string>()
    for (const item of res.items || []) {
      next.add(linkKey({ platform: item.platform || '', share_id: item.share_id || '', url: item.url || '' } as ResourceLink))
    }
    savedKeys.value = next
  } catch (e: any) {
    if (e instanceof AuthRequiredError) emit('auth-required')
  }
}

function isSaved(row: ResultRow): boolean {
  return savedKeys.value.has(linkKey(row.link))
}

async function saveBookmark(row: ResultRow) {
  const key = linkKey(row.link)
  if (savedKeys.value.has(key)) {
    emit('subscribe')
    return
  }
  // Optimistically flip the bookmark icon so the tap gives instant feedback;
  // the backend persists (and immediately verifies) the saved share link.
  savedKeys.value = new Set(savedKeys.value).add(key)
  try {
    await apiFetch('/api/console/subscriptions/links', {
      method: 'POST',
      body: JSON.stringify({
        title: row.item.title,
        url: row.link.url,
        platform: row.link.platform,
        share_id: row.link.share_id,
        pwd: linkPasscode(row.link),
        group_name: '',
        note: row.item.size || '',
        auto_check: true,
      }),
    })
    emit('bookmark-saved')
    showToast('已收藏，可在「分享收藏」定期查看更新', 'ok')
  } catch (e: any) {
    const reverted = new Set(savedKeys.value)
    reverted.delete(key)
    savedKeys.value = reverted
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '收藏失败', 'err')
  }
}

function handleKeydown(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    inputRef.value?.focus()
  }
}

watch(
  () => props.seed,
  async (v) => {
    if (v > 0 && props.prefill) {
      query.value = props.prefill
      await nextTick()
      runSearch(true)
    }
  },
  { immediate: true }
)

watch(
  () => props.authenticated,
  (ok) => {
    if (ok) {
      void loadSavedLinks()
      void loadSourceChoices()
    } else {
      savedKeys.value = new Set()
      sourceChoices.value = []
    }
  },
)

watch(sortMode, () => {
  if (hasSearched.value && query.value.trim()) {
    runSearch()
  }
})

watch(selectedSource, () => {
  if (hasSearched.value && query.value.trim()) {
    runSearch()
  }
})

onMounted(() => {
  loadRecentQueries()
  if (props.authenticated) {
    void loadSavedLinks()
    void loadSourceChoices()
  }
  window.addEventListener('keydown', handleKeydown)
  window.addEventListener('focus', loadSavedLinks)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleKeydown)
  window.removeEventListener('focus', loadSavedLinks)
  if (abortCtrl.value) abortCtrl.value.abort()
  if (toastTimer) window.clearTimeout(toastTimer)
})

watch(
  () => props.bookmarkSeed,
  () => {
    void loadSavedLinks()
  },
)

const platformOptions = computed(() => PLATFORMS.filter((p) => p.id !== 'other' && p.id !== 'direct'))
const hasRows = computed(() => rows.value.length > 0)
const displayRows = computed(() => {
  if (sortMode.value !== 'updated') return rows.value
  return [...rows.value].sort((a, b) => {
    const ta = a.item.tier || (a.item.from_99pan ? 1 : 2)
    const tb = b.item.tier || (b.item.from_99pan ? 1 : 2)
    if (ta !== tb) return ta - tb
    const pa = a.item.from_99pan ? 1 : 0
    const pb = b.item.from_99pan ? 1 : 0
    if (pa !== pb) return pb - pa
    const diff = parseTimeMs(b.item.updated_at) - parseTimeMs(a.item.updated_at)
    return diff || a.rank - b.rank
  })
})
const platformCounts = computed<Record<string, number>>(() => {
  const counts: Record<string, number> = {}
  for (const row of displayRows.value) {
    const platform = row.link.platform || row.item.platforms?.[0] || 'other'
    counts[platform] = (counts[platform] || 0) + 1
  }
  return counts
})
const platformRows = computed(() => {
  if (!selectedPlatform.value) return displayRows.value
  return displayRows.value.filter(
    (row) => (row.link.platform || row.item.platforms?.[0]) === selectedPlatform.value,
  )
})
const hiddenCount = computed(() => response.value?.filtered_count ?? stats.value.hidden)
const checkedCount = computed(() => response.value?.verified_count ?? stats.value.checked)
const tookMs = computed(() => response.value?.took_ms ?? stats.value.took_ms)
const omittedCount = computed(() => response.value?.omitted_count ?? 0)
const activePlatformLabel = computed(() => (selectedPlatform.value ? getPlatformMeta(selectedPlatform.value).label : ''))
</script>

<template>
  <div class="space-y-4">
    <!-- Hero Search Box -->
    <section class="glass-card rounded-2xl sm:rounded-3xl p-3.5 sm:p-5 relative overflow-hidden">
      <div class="absolute -top-24 -right-20 h-56 w-56 rounded-full bg-indigo-500/12 blur-3xl pointer-events-none"></div>
      <div class="absolute -bottom-24 -left-16 h-48 w-48 rounded-full bg-cyan-500/10 blur-3xl pointer-events-none"></div>

      <div class="relative space-y-3">
        <div class="flex items-center justify-between gap-2">
          <div class="flex items-center gap-1.5 text-xs font-medium text-indigo-600 dark:text-indigo-300 min-w-0">
            <Sparkles class="h-3.5 w-3.5 shrink-0" />
            <span class="truncate">多平台聚合 · 逐条检测 · 只展示可用链接</span>
          </div>
          <button @click="emit('subscribe')" class="btn-secondary text-xs shrink-0 py-1.5 px-2.5" title="查看常用分享地址收藏">
            <Bookmark class="h-3.5 w-3.5" />
            <span class="hidden sm:inline">分享收藏</span>
          </button>
        </div>

        <!-- Search Input -->
        <form @submit.prevent="submitSearch" class="relative flex items-center gap-2">
          <div class="relative flex-1 min-w-0">
            <Search class="absolute left-3.5 top-1/2 -translate-y-1/2 h-[18px] w-[18px] text-slate-400 pointer-events-none" />
            <input
              ref="inputRef"
              v-model="query"
              type="search"
              enterkeyhint="search"
              autocomplete="off"
              autocapitalize="off"
              spellcheck="false"
              placeholder="输入你要找的内容"
              class="w-full h-12 sm:h-13 pl-10 pr-10 rounded-2xl border border-slate-200/90 dark:border-slate-700/80 bg-white dark:bg-slate-900 text-[15px] sm:text-base text-slate-900 dark:text-slate-100 placeholder:text-slate-400 outline-none focus:border-indigo-500 focus:ring-[3px] focus:ring-indigo-500/15 transition"
              @keydown.esc="clearSearch"
            />
            <button
              v-if="query"
              type="button"
              @click="clearSearch"
              class="absolute right-2.5 top-1/2 -translate-y-1/2 p-1.5 rounded-full text-slate-400 hover:text-slate-600 hover:bg-slate-500/10"
              title="清空"
              aria-label="清空搜索"
            >
              <X class="h-4 w-4" />
            </button>
          </div>
          <button type="submit" class="btn-primary h-12 sm:h-13 px-4 sm:px-6 rounded-2xl shrink-0" :disabled="loading">
            <RefreshCw v-if="loading" class="h-4 w-4 animate-spin" />
            <Search v-else class="h-4 w-4" />
            <span class="hidden sm:inline">{{ loading ? '搜索中' : '搜索' }}</span>
          </button>
        </form>

        <!-- Platform chips (single scrollable row, with live result counts) -->
        <div class="flex items-center gap-1.5 overflow-x-auto no-scrollbar -mx-1 px-1 pb-0.5">
          <button
            type="button"
            class="chip shrink-0"
            :class="{ 'chip-active': selectedPlatform === '' }"
            @click="selectedPlatform = ''"
          >
            <span>全部网盘</span>
            <span
              v-if="hasSearched"
              class="rounded-full px-1 text-[10px] leading-4 tabular-nums"
              :class="selectedPlatform === '' ? 'bg-indigo-500/15 text-indigo-600 dark:text-indigo-300' : 'bg-slate-500/10 text-slate-500 dark:text-slate-400'"
            >
              {{ displayRows.length }}
            </span>
          </button>
          <button
            v-for="p in platformOptions"
            :key="p.id"
            type="button"
            class="chip shrink-0"
            :class="{
              'chip-active': selectedPlatform === p.id,
              'opacity-45': hasSearched && selectedPlatform !== p.id && (platformCounts[p.id] || 0) === 0,
            }"
            :disabled="hasSearched && selectedPlatform !== p.id && (platformCounts[p.id] || 0) === 0"
            @click="pickPlatform(p.id)"
          >
            <span class="h-1.5 w-1.5 rounded-full" :style="{ background: p.dot }"></span>
            <span>{{ p.short }}</span>
            <span
              v-if="hasSearched"
              class="rounded-full px-1 text-[10px] leading-4 tabular-nums"
              :class="selectedPlatform === p.id
                ? 'bg-indigo-500/15 text-indigo-600 dark:text-indigo-300'
                : (platformCounts[p.id] || 0) > 0
                  ? 'bg-slate-500/10 text-slate-600 dark:text-slate-300'
                  : 'bg-slate-500/5 text-slate-400'"
            >
              {{ platformCounts[p.id] || 0 }}
            </span>
          </button>
        </div>

        <!-- Recent searches (local only) -->
        <div
          v-if="recentQueries.length > 0"
          class="flex items-center gap-1.5 overflow-x-auto no-scrollbar -mx-1 px-1 text-[11px] text-slate-400 dark:text-slate-500"
        >
          <span class="shrink-0">最近搜过</span>
          <button
            v-for="q in recentQueries"
            :key="q"
            type="button"
            @click="pickRecentQuery(q)"
            class="shrink-0 max-w-[10rem] truncate rounded-full border border-slate-200/80 dark:border-slate-700/70 px-2 py-0.5 text-slate-600 dark:text-slate-300 hover:border-indigo-400 hover:text-indigo-600 dark:hover:text-indigo-300 transition-colors"
          >
            {{ q }}
          </button>
          <button
            type="button"
            @click="clearRecentQueries"
            class="shrink-0 px-1.5 py-0.5 text-slate-400 hover:text-rose-500"
            title="清空最近搜索"
          >
            清空
          </button>
        </div>

        <!-- Sort / filters -->
        <div class="flex items-center justify-between gap-2 flex-wrap">
          <div class="flex items-center gap-2 flex-wrap">
            <div class="flex items-center gap-1 rounded-xl bg-slate-500/5 dark:bg-slate-800/50 p-0.5">
              <button
                type="button"
                class="px-2.5 py-1 rounded-lg text-xs font-medium transition-colors"
                :class="sortMode === 'relevance' ? 'bg-white dark:bg-slate-700 text-indigo-600 dark:text-indigo-300 shadow-sm' : 'text-slate-500 dark:text-slate-400'"
                @click="sortMode = 'relevance'"
              >
                综合排序
              </button>
              <button
                type="button"
                class="px-2.5 py-1 rounded-lg text-xs font-medium transition-colors"
                :class="sortMode === 'updated' ? 'bg-white dark:bg-slate-700 text-indigo-600 dark:text-indigo-300 shadow-sm' : 'text-slate-500 dark:text-slate-400'"
                @click="sortMode = 'updated'"
              >
                最新更新
              </button>
            </div>
            <select
              v-if="!fixedEdition"
              v-model="selectedSource"
              class="h-7 max-w-[11rem] rounded-lg border border-slate-200/80 dark:border-slate-700/80 bg-white dark:bg-slate-900 px-2 text-xs text-slate-600 dark:text-slate-300 outline-none focus:border-indigo-500"
              title="选择搜索源；等级与启用状态可在「系统设置 → 搜索源与优先级」中调整"
            >
              <option value="">全部搜索源</option>
              <option v-for="s in sourceChoices" :key="s.id" :value="s.id">
                {{ s.name }}{{ s.level === 1 ? ' · 一级' : '' }}
              </option>
            </select>
          </div>
        </div>
      </div>
    </section>

    <!-- Landing hint: no resources are shown before an explicit search -->
    <section v-if="!hasSearched" class="glass-card rounded-2xl p-5 sm:p-8 text-center">
      <div class="mx-auto h-12 w-12 rounded-2xl bg-indigo-500/10 text-indigo-600 dark:text-indigo-300 flex items-center justify-center">
        <Search class="h-5 w-5" />
      </div>
      <h2 class="mt-3 text-base sm:text-lg font-bold">输入你要找的内容，开始聚合搜索</h2>
      <p class="mt-1 text-sm text-slate-500 dark:text-slate-400">
        搜索多个网盘来源，逐条检测后只展示可访问的链接。
      </p>
      <div class="mt-4 grid grid-cols-1 sm:grid-cols-3 gap-2 max-w-2xl mx-auto text-left">
        <div class="rounded-xl bg-slate-500/5 dark:bg-slate-800/40 px-3 py-2.5 flex items-start gap-2">
          <Radio class="h-4 w-4 text-emerald-500 mt-0.5 shrink-0" />
          <div>
            <div class="text-xs font-semibold">边检测边出结果</div>
            <div class="text-[11px] text-slate-500 dark:text-slate-400 mt-0.5">每检测完一条可用链接立即展示，无需干等</div>
          </div>
        </div>
        <div class="rounded-xl bg-slate-500/5 dark:bg-slate-800/40 px-3 py-2.5 flex items-start gap-2">
          <ShieldCheck class="h-4 w-4 text-indigo-500 mt-0.5 shrink-0" />
          <div>
            <div class="text-xs font-semibold">失效链接不进列表</div>
            <div class="text-[11px] text-slate-500 dark:text-slate-400 mt-0.5">未检测、已失效或无法确认的链接都会被过滤</div>
          </div>
        </div>
        <div class="rounded-xl bg-slate-500/5 dark:bg-slate-800/40 px-3 py-2.5 flex items-start gap-2">
          <BookmarkCheck class="h-4 w-4 text-amber-500 mt-0.5 shrink-0" />
          <div>
            <div class="text-xs font-semibold">收藏后自动盯更新</div>
            <div class="text-[11px] text-slate-500 dark:text-slate-400 mt-0.5">常用分享地址定期检测状态和内容变化</div>
          </div>
        </div>
      </div>
    </section>

    <!-- Search results -->
    <template v-else>
      <!-- Status / progress strip -->
      <div class="flex flex-wrap items-center justify-between gap-2 px-1 text-xs text-slate-500 dark:text-slate-400">
        <div class="flex items-center gap-2 min-w-0">
          <template v-if="loading">
            <RefreshCw class="h-3.5 w-3.5 animate-spin text-indigo-500 shrink-0" />
            <span v-if="rows.length === 0" class="truncate">
              {{ (stats.held ?? 0) > 0 ? '正在优先加载搜索结果…' : '正在搜索并逐条检测链接…' }}
              <template v-if="checkedCount > 0">已完成 {{ checkedCount }} 条</template>
            </span>
            <span v-else class="truncate">
              <template v-if="selectedPlatform">当前 {{ activePlatformLabel }} <b class="text-slate-700 dark:text-slate-200">{{ platformRows.length }}</b> 条 / </template>
              已找到 <b class="text-emerald-600 dark:text-emerald-400">{{ rows.length }}</b> 条可用链接，继续检测中
              <template v-if="hiddenCount > 0">（已过滤 {{ hiddenCount }} 条）</template>
            </span>
          </template>
          <template v-else>
            <span>
              <template v-if="selectedPlatform">
                当前 {{ activePlatformLabel }} <b class="text-slate-800 dark:text-slate-200">{{ platformRows.length }}</b> 条 / 共
              </template>
              <template v-else>共</template>
              <b class="text-slate-800 dark:text-slate-200">{{ rows.length }}</b> 条可用链接
              <template v-if="checkedCount > 0"> · 已检测 {{ checkedCount }} 条</template>
              <template v-if="hiddenCount > 0"> · 已过滤 {{ hiddenCount }} 条失效/无法确认</template>
              <template v-if="omittedCount > 0"> · 另有 {{ omittedCount }} 条可用未展开</template>
              <template v-if="tookMs > 0"> · 耗时 {{ (tookMs / 1000).toFixed(1) }}s</template>
              <template v-if="omittedCount === 0 && rows.length >= 50"> · 已展示前 50 条</template>
            </span>
          </template>
        </div>
        <div v-if="loading" class="w-full sm:w-36 h-1 rounded-full bg-slate-500/10 overflow-hidden">
          <div class="h-full w-1/3 rounded-full bg-gradient-to-r from-indigo-500 to-cyan-500 animate-shimmer"></div>
        </div>
      </div>

      <!-- Error -->
      <div
        v-if="errorMsg"
        class="rounded-2xl border border-rose-500/30 bg-rose-500/10 px-4 py-3 text-sm text-rose-700 dark:text-rose-300 flex items-center gap-2"
      >
        <AlertTriangle class="h-4 w-4 shrink-0" />
        <span>{{ errorMsg }}</span>
      </div>

      <!-- Skeleton while first results are pending -->
      <div v-if="loading && rows.length === 0" class="glass-card rounded-2xl p-3 space-y-2">
        <div v-for="i in 5" :key="i" class="h-9 rounded-xl bg-slate-500/8 dark:bg-slate-800/60 animate-pulse flex items-center gap-2 px-3">
          <span class="h-4 w-9 rounded bg-slate-500/15"></span>
          <span class="h-3.5 flex-1 max-w-[60%] rounded bg-slate-500/15"></span>
          <span class="h-4 w-10 rounded-full bg-slate-500/10"></span>
        </div>
        <p class="text-[11px] text-slate-400 text-center pt-1">{{ (stats.held ?? 0) > 0 ? '正在优先加载搜索结果，请稍候…' : '检测完成后会自动逐条显示，请稍候…' }}</p>
      </div>

      <!-- Selected platform is still waiting for a matching verified link -->
      <div
        v-if="loading && hasRows && platformRows.length === 0"
        class="glass-card rounded-2xl px-4 py-3 flex flex-wrap items-center justify-between gap-2 text-xs text-slate-500 dark:text-slate-400"
      >
        <div class="flex items-center gap-2 min-w-0">
          <RefreshCw class="h-3.5 w-3.5 animate-spin text-indigo-500 shrink-0" />
          <span>当前筛选（{{ activePlatformLabel }}）暂未发现可用链接，仍在继续检测其它结果…</span>
        </div>
        <button type="button" @click="selectedPlatform = ''" class="btn-secondary shrink-0 text-xs">
          查看全部网盘（已找到 {{ rows.length }} 条）
        </button>
      </div>

      <!-- Flat single-row-per-link list -->
      <section v-if="platformRows.length > 0" class="glass-card rounded-2xl p-1.5 sm:p-2 space-y-0.5" aria-label="搜索结果">
        <article
          v-for="(row, displayIndex) in platformRows"
          :key="row.key"
          class="group flex items-center gap-1.5 sm:gap-2.5 px-2 sm:px-3 py-1.5 rounded-xl transition-colors hover:bg-indigo-500/[0.06] dark:hover:bg-indigo-500/10"
        >
          <span class="hidden sm:inline-block w-5 text-right text-[11px] tabular-nums text-slate-400 shrink-0">{{ displayIndex + 1 }}</span>
          <span
            class="shrink-0 inline-flex items-center justify-center rounded-md px-1.5 py-0.5 text-[11px] font-semibold leading-none h-5 min-w-[2.25rem]"
            :class="[rowMeta(row).bg, rowMeta(row).text]"
          >
            {{ rowMeta(row).short }}
          </span>
          <a
            :href="linkHref(row)"
            target="_blank"
            rel="noopener noreferrer"
            class="flex-1 min-w-0 truncate text-[13px] sm:text-sm font-medium text-slate-800 dark:text-slate-100 group-hover:text-indigo-600 dark:group-hover:text-indigo-300"
            :title="row.item.title"
            @click="onOpenRow(row)"
          >
            {{ row.item.title }}
          </a>
          <button
            v-if="linkPasscode(row.link)"
            type="button"
            @click="copyWithToast(linkPasscode(row.link), '提取码已复制')"
            class="hidden sm:inline-flex shrink-0 items-center gap-0.5 rounded-md bg-amber-500/10 px-1.5 py-0.5 text-[11px] font-mono text-amber-700 dark:text-amber-300 hover:bg-amber-500/20"
            title="点击复制提取码"
          >
            {{ linkPasscode(row.link) }}
          </button>
          <span
            class="shrink-0 inline-flex items-center gap-1 rounded-full border px-1.5 sm:px-2 h-5 text-[11px] font-medium leading-none"
            :class="rowStatus(row).cls"
            :title="row.link.status_msg || rowStatus(row).label"
          >
            <span class="h-1.5 w-1.5 rounded-full" :style="{ background: rowStatus(row).dot }"></span>
            <span>{{ rowStatus(row).short }}</span>
          </span>
          <span class="hidden lg:inline-block w-[4.75rem] text-right text-[11px] text-slate-400 tabular-nums shrink-0 truncate whitespace-nowrap">
            {{ row.item.size || (row.item.year ? row.item.year + '年' : '') }}
          </span>
          <span class="hidden lg:inline-block w-28 text-right text-[11px] text-slate-400 tabular-nums shrink-0 whitespace-nowrap">
            {{ formatTime(row.item.updated_at) }}
          </span>
          <div class="flex items-center shrink-0 -mr-0.5">
            <button
              type="button"
              @click="copyLink(row)"
              class="hidden sm:inline-flex p-1.5 rounded-lg text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 hover:bg-slate-500/10"
              title="复制链接"
              aria-label="复制链接"
            >
              <Copy class="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              @click="saveBookmark(row)"
              class="p-1.5 rounded-lg hover:bg-slate-500/10"
              :class="isSaved(row) ? 'text-indigo-500' : 'text-slate-400 hover:text-indigo-500'"
              :title="isSaved(row) ? '已收藏，点击查看分享收藏' : '收藏常用分享'"
              :aria-label="isSaved(row) ? '已收藏' : '收藏常用分享'"
            >
              <BookmarkCheck v-if="isSaved(row)" class="h-3.5 w-3.5" />
              <BookmarkPlus v-else class="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              @click="reverifyRow(row)"
              :disabled="!!verifyingKey"
              class="hidden sm:inline-flex p-1.5 rounded-lg text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 hover:bg-slate-500/10 disabled:opacity-40"
              title="重新检测这个链接"
              aria-label="重新检测"
            >
              <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': verifyingKey === row.key }" />
            </button>
          </div>
        </article>
      </section>

      <!-- Selected platform has no usable links -->
      <div
        v-if="!loading && hasRows && platformRows.length === 0 && !errorMsg"
        class="glass-card rounded-2xl p-6 text-center text-sm text-slate-500 dark:text-slate-400"
      >
        <p class="font-semibold text-slate-700 dark:text-slate-200">当前网盘暂无可用链接</p>
        <p class="mt-1 text-xs">共找到 {{ rows.length }} 条可用链接，分布在其它网盘。</p>
        <button
          type="button"
          @click="selectedPlatform = ''"
          class="mt-3 inline-flex items-center rounded-lg border border-indigo-500/40 px-3 py-1.5 text-xs font-medium text-indigo-600 dark:text-indigo-300 hover:bg-indigo-500/10 transition-colors"
        >
          查看全部网盘
        </button>
      </div>

      <!-- Empty after completion -->
      <div
        v-if="!loading && !hasRows && !errorMsg"
        class="glass-card rounded-2xl p-8 text-center text-sm text-slate-500 dark:text-slate-400"
      >
        <p class="font-semibold text-slate-700 dark:text-slate-200">没有找到可用链接</p>
        <p class="mt-1 text-xs">
          <template v-if="checkedCount > 0">已检测 {{ checkedCount }} 条，其中 {{ hiddenCount }} 条失效或无法确认，已全部过滤。</template>
          可以换个关键词、去掉网盘筛选再试试。
        </p>
      </div>
    </template>

    <!-- Toast -->
    <div
      v-if="toastMsg"
      class="fixed bottom-20 lg:bottom-6 right-4 sm:right-6 z-50 max-w-[85vw] px-4 py-2.5 rounded-2xl shadow-xl text-sm font-medium flex items-center gap-2 card-enter"
      :class="
        toastType === 'err'
          ? 'bg-rose-600 text-white'
          : toastType === 'warn'
            ? 'bg-amber-500 text-white'
            : 'bg-slate-900 dark:bg-white text-white dark:text-slate-900'
      "
    >
      <Check v-if="toastType === 'ok'" class="h-4 w-4" />
      <AlertTriangle v-else class="h-4 w-4" />
      <span>{{ toastMsg }}</span>
    </div>
  </div>
</template>