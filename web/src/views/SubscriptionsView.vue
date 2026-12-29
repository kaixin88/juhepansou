<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import {
  Plus,
  RefreshCw,
  Trash2,
  Copy,
  Sparkles,
  Bookmark,
  AlertTriangle,
  Check,
  Link2,
} from 'lucide-vue-next'
import {
  apiFetch,
  AuthRequiredError,
  copyText,
  detectPlatformFromURL,
  extractPasscode,
  formatTime,
  withPasscode,
} from '../api'
import {
  getPlatformMeta,
  getStatusMeta,
  effectiveStatus,
  type LinkSubscription,
} from '../types'

function itemStatus(item: LinkSubscription): string {
  return effectiveStatus(item.status, item.pwd || extractPasscode(item.url))
}

function itemPwd(item: LinkSubscription): string {
  return (item.pwd || extractPasscode(item.url) || '').trim()
}

const props = defineProps<{ refreshSeed?: number }>()
const emit = defineEmits<{
  (e: 'unread-changed', n: number): void
  (e: 'auth-required'): void
}>()

type FilterKey = 'all' | 'update' | 'valid' | 'pwd_required' | 'invalid' | 'other'

const loading = ref(false)
const checkingAll = ref(false)
const links = ref<LinkSubscription[]>([])
const hasUpdateTotal = ref(0)
const filter = ref<FilterKey>('all')
const activeGroup = ref('')
const verifyingId = ref('')
const deletingId = ref('')

const form = reactive({
  url: '',
  title: '',
  pwd: '',
  group: '',
  autoCheck: true,
})
const saving = ref(false)

const toast = ref('')
const toastType = ref<'ok' | 'warn' | 'err'>('ok')
let toastTimer: number | undefined

function showToast(msg: string, type: 'ok' | 'warn' | 'err' = 'ok') {
  toast.value = msg
  toastType.value = type
  if (toastTimer) window.clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => {
    toast.value = ''
  }, 2600)
}

function errToast(e: any, fallback: string) {
  if (e instanceof AuthRequiredError) emit('auth-required')
  else showToast(e?.message || fallback, 'err')
}

const detectedPlatform = computed(() => detectPlatformFromURL(form.url))
const detectedLabel = computed(() => getPlatformMeta(detectedPlatform.value).label)
const detectedPwd = computed(() => (form.pwd || extractPasscode(form.url) || '').trim())

function sortLinks(list: LinkSubscription[]): LinkSubscription[] {
  return [...list].sort((a, b) => {
    if (!!a.has_update !== !!b.has_update) return a.has_update ? -1 : 1
    return (b.updated_at || '').localeCompare(a.updated_at || '')
  })
}

function applyList(items: LinkSubscription[], total?: number) {
  links.value = sortLinks(items)
  hasUpdateTotal.value = typeof total === 'number' ? total : links.value.filter((x) => x.has_update).length
  emit('unread-changed', hasUpdateTotal.value)
}

async function loadLinks() {
  loading.value = true
  try {
    const res = await apiFetch<{ ok: boolean; items: LinkSubscription[]; has_update_total?: number }>(
      '/api/console/subscriptions/links'
    )
    applyList(res.items || [], res.has_update_total)
  } catch (e: any) {
    errToast(e, '加载失败')
  } finally {
    loading.value = false
  }
}

async function saveLink() {
  const url = form.url.trim()
  if (!url) {
    showToast('请先粘贴网盘分享链接', 'warn')
    return
  }
  if (!/^(https?:\/\/|magnet:)/i.test(url)) {
    showToast('请输入以 http(s):// 或 magnet: 开头的分享链接', 'warn')
    return
  }
  saving.value = true
  try {
    const res = await apiFetch<{ ok: boolean; item: LinkSubscription }>('/api/console/subscriptions/links', {
      method: 'POST',
      body: JSON.stringify({
        url,
        title: form.title.trim(),
        pwd: detectedPwd.value,
        group_name: form.group.trim(),
        auto_check: form.autoCheck,
      }),
    })
    const saved = res.item
    const idx = links.value.findIndex((x) => x.id === saved.id)
    const next = [...links.value]
    if (idx >= 0) next[idx] = saved
    else next.unshift(saved)
    applyList(next)
    form.url = ''
    form.title = ''
    form.pwd = ''
    showToast(saved.last_checked_at ? `已收藏并检测：${getStatusMeta(itemStatus(saved)).label}` : '已收藏，稍后自动检测', 'ok')
  } catch (e: any) {
    errToast(e, '收藏失败')
  } finally {
    saving.value = false
  }
}

async function checkLink(item: LinkSubscription) {
  if (verifyingId.value) return
  verifyingId.value = item.id
  try {
    const res = await apiFetch<{ ok: boolean; item: LinkSubscription; has_update_total?: number }>(
      `/api/console/subscriptions/links/${encodeURIComponent(item.id)}/check`,
      { method: 'POST' }
    )
    const updated = res.item
    const next = links.value.map((x) => (x.id === updated.id ? updated : x))
    applyList(next, res.has_update_total)
    if (updated.has_update) {
      showToast(`发现更新：${updated.update_note || '内容有变化'}`, 'warn')
    } else {
      showToast(`检测完成：${getStatusMeta(itemStatus(updated)).label}`, itemStatus(updated) === 'valid' ? 'ok' : 'warn')
    }
  } catch (e: any) {
    errToast(e, '检测失败')
  } finally {
    verifyingId.value = ''
  }
}

async function checkAll() {
  if (checkingAll.value || links.value.length === 0) return
  checkingAll.value = true
  try {
    const res = await apiFetch<{ ok: boolean; items: LinkSubscription[]; has_update_total?: number }>(
      '/api/console/subscriptions/links/check-all',
      { method: 'POST' }
    )
    applyList(res.items || [], res.has_update_total)
    const updates = hasUpdateTotal.value
    showToast(updates > 0 ? `检测完成：${updates} 个收藏有更新` : '检测完成：暂无更新', updates > 0 ? 'warn' : 'ok')
  } catch (e: any) {
    errToast(e, '检测失败')
  } finally {
    checkingAll.value = false
  }
}

async function ackUpdate(item: LinkSubscription) {
  try {
    const res = await apiFetch<{ ok: boolean; has_update_total?: number }>(
      `/api/console/subscriptions/links/${encodeURIComponent(item.id)}/ack`,
      { method: 'POST' }
    )
    item.has_update = false
    applyList(links.value, res.has_update_total)
    showToast('已标为已读', 'ok')
  } catch (e: any) {
    errToast(e, '操作失败')
  }
}

async function removeLink(item: LinkSubscription) {
  if (deletingId.value) return
  if (!window.confirm(`确定删除收藏「${item.title || item.url}」？`)) return
  deletingId.value = item.id
  try {
    await apiFetch(`/api/console/subscriptions/links/${encodeURIComponent(item.id)}`, { method: 'DELETE' })
    applyList(links.value.filter((x) => x.id !== item.id))
    showToast('已删除收藏', 'ok')
  } catch (e: any) {
    errToast(e, '删除失败')
  } finally {
    deletingId.value = ''
  }
}

function itemLink(item: LinkSubscription): string {
  return withPasscode(item.url, (item.pwd || extractPasscode(item.url) || '').trim(), item.platform)
}

async function copyItemLink(item: LinkSubscription) {
  const ok = await copyText(itemLink(item))
  showToast(ok ? '链接已复制' : '复制失败，请手动复制', ok ? 'ok' : 'err')
}

const groupOptions = computed(() =>
  Array.from(new Set(links.value.map((x) => (x.group_name || '').trim()).filter(Boolean))).sort()
)

const baseLinks = computed(() =>
  activeGroup.value ? links.value.filter((x) => (x.group_name || '').trim() === activeGroup.value) : links.value
)

const counts = computed(() => {
  const c = { all: baseLinks.value.length, update: 0, valid: 0, pwd_required: 0, invalid: 0, other: 0 }
  for (const l of baseLinks.value) {
    if (l.has_update) c.update++
    switch (itemStatus(l)) {
      case 'valid':
        c.valid++
        break
      case 'pwd_required':
        c.pwd_required++
        break
      case 'invalid':
        c.invalid++
        break
      default:
        c.other++
    }
  }
  return c
})

const filteredLinks = computed(() => {
  switch (filter.value) {
    case 'update':
      return baseLinks.value.filter((x) => x.has_update)
    case 'valid':
      return baseLinks.value.filter((x) => itemStatus(x) === 'valid')
    case 'pwd_required':
      return baseLinks.value.filter((x) => itemStatus(x) === 'pwd_required')
    case 'invalid':
      return baseLinks.value.filter((x) => itemStatus(x) === 'invalid')
    case 'other':
      return baseLinks.value.filter((x) => !['valid', 'pwd_required', 'invalid'].includes(itemStatus(x)))
    default:
      return baseLinks.value
  }
})

const filterChips = computed(() => [
  { key: 'all' as FilterKey, label: '全部', n: counts.value.all },
  { key: 'update' as FilterKey, label: '有更新', n: counts.value.update },
  { key: 'valid' as FilterKey, label: '有效', n: counts.value.valid },
  { key: 'pwd_required' as FilterKey, label: '需提取码', n: counts.value.pwd_required },
  { key: 'invalid' as FilterKey, label: '已失效', n: counts.value.invalid },
  { key: 'other' as FilterKey, label: '其他', n: counts.value.other },
])

// When the user pastes a URL containing ?pwd=xxxx, surface the code in the input.
watch(
  () => form.url,
  (u) => {
    const code = extractPasscode(u)
    if (code && !form.pwd) form.pwd = code
  }
)

watch(
  () => props.refreshSeed,
  () => {
    if (!checkingAll.value) void loadLinks()
  }
)

onMounted(loadLinks)
</script>

<template>
  <div class="space-y-4">
    <!-- Header -->
    <section class="glass-card rounded-2xl p-3.5 sm:p-5 relative overflow-hidden">
      <div class="pointer-events-none absolute -right-12 -top-12 h-48 w-48 rounded-full bg-gradient-to-br from-amber-500/15 to-indigo-500/10 blur-2xl"></div>
      <div class="relative flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div class="min-w-0">
          <h2 class="text-lg sm:text-2xl font-bold tracking-tight flex items-center gap-2">
            <Bookmark class="h-5 w-5 text-indigo-500 shrink-0" />
            <span>常用分享地址收藏</span>
          </h2>
          <p class="text-xs sm:text-sm text-slate-500 dark:text-slate-400 mt-1">
            保存常用分享链接，后台每 6 小时自动检测链接状态和分享内容；有变化会标记「有更新」。
          </p>
        </div>
        <div class="flex items-center gap-2 shrink-0">
          <button
            @click="checkAll"
            :disabled="checkingAll || links.length === 0"
            class="btn-primary text-xs sm:text-sm py-2"
            title="立即重新检测全部收藏"
          >
            <RefreshCw class="h-4 w-4" :class="{ 'animate-spin': checkingAll }" />
            <span>{{ checkingAll ? '检测中…' : '全部检测' }}</span>
          </button>
          <button @click="loadLinks" :disabled="loading" class="btn-secondary py-2" title="刷新列表">
            <RefreshCw class="h-4 w-4" :class="{ 'animate-spin': loading }" />
            <span class="hidden sm:inline">刷新</span>
          </button>
        </div>
      </div>
    </section>

    <!-- Quick add form -->
    <form @submit.prevent="saveLink" class="glass-card rounded-2xl p-3 sm:p-4 space-y-2.5">
      <div class="flex flex-col sm:flex-row gap-2">
        <div class="relative flex-1 min-w-0">
          <Link2 class="absolute left-3 top-1/2 -translate-y-1/2 h-4 w-4 text-slate-400 pointer-events-none" />
          <input
            v-model="form.url"
            type="url"
            inputmode="url"
            autocomplete="off"
            placeholder="粘贴网盘分享链接（自动识别网盘和提取码）"
            class="input-base pl-9 h-10 text-[15px] sm:text-sm"
          />
        </div>
        <button type="submit" :disabled="saving" class="btn-primary h-10 shrink-0 px-4">
          <RefreshCw v-if="saving" class="h-4 w-4 animate-spin" />
          <Plus v-else class="h-4 w-4" />
          <span>{{ saving ? '保存中…' : '保存收藏' }}</span>
        </button>
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-3 gap-2">
        <input v-model="form.title" type="text" placeholder="标题（可选）" class="input-base min-w-0" />
        <input v-model="form.pwd" type="text" placeholder="提取码（链接带会自动识别）" class="input-base min-w-0" />
        <input v-model="form.group" type="text" placeholder="分组（可选，如 剧集 / 软件）" class="input-base min-w-0" />
      </div>
      <div class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-[11px] text-slate-500 dark:text-slate-400">
        <label class="inline-flex items-center gap-1.5 cursor-pointer select-none">
          <input v-model="form.autoCheck" type="checkbox" class="h-3.5 w-3.5 rounded accent-indigo-600" />
          <span>保存时立即检测链接，并纳入后台定时巡检</span>
        </label>
        <span v-if="form.url.trim()" class="inline-flex items-center gap-1.5">
          <span>识别为</span>
          <span
            class="inline-flex items-center rounded-md px-1.5 py-0.5 text-[11px] font-semibold"
            :class="[getPlatformMeta(detectedPlatform).bg, getPlatformMeta(detectedPlatform).text]"
          >
            {{ detectedLabel }}
          </span>
          <span v-if="detectedPwd" class="font-mono text-amber-600 dark:text-amber-300">提取码 {{ detectedPwd }}</span>
        </span>
      </div>
    </form>

    <!-- Filter chips -->
    <div class="flex items-center gap-1.5 overflow-x-auto no-scrollbar -mx-1 px-1">
      <button
        v-for="c in filterChips"
        :key="c.key"
        type="button"
        class="chip shrink-0"
        :class="{ 'chip-active': filter === c.key }"
        @click="filter = c.key"
      >
        <span>{{ c.label }}</span>
        <span class="tabular-nums opacity-70">{{ c.n }}</span>
      </button>
    </div>

    <!-- Group chips -->
    <div v-if="groupOptions.length > 0" class="flex items-center gap-1.5 overflow-x-auto no-scrollbar -mx-1 px-1">
      <button
        type="button"
        class="chip shrink-0"
        :class="{ 'chip-active': activeGroup === '' }"
        @click="activeGroup = ''"
      >
        全部分组
      </button>
      <button
        v-for="g in groupOptions"
        :key="g"
        type="button"
        class="chip shrink-0"
        :class="{ 'chip-active': activeGroup === g }"
        @click="activeGroup = g"
      >
        {{ g }}
      </button>
    </div>

    <!-- Loading skeleton -->
    <div v-if="loading && links.length === 0" class="glass-card rounded-2xl p-3 space-y-2">
      <div v-for="i in 3" :key="i" class="h-10 rounded-xl bg-slate-500/8 dark:bg-slate-800/60 animate-pulse"></div>
    </div>

    <!-- Empty: no bookmarks at all -->
    <div
      v-else-if="links.length === 0"
      class="glass-card rounded-2xl p-8 text-center text-sm text-slate-500 dark:text-slate-400"
    >
      <div class="mx-auto h-12 w-12 rounded-2xl bg-indigo-500/10 text-indigo-600 dark:text-indigo-300 flex items-center justify-center">
        <Bookmark class="h-5 w-5" />
      </div>
      <p class="mt-3 font-semibold text-slate-700 dark:text-slate-200">还没有收藏的分享地址</p>
      <p class="mt-1 text-xs">在搜索结果的某一项右侧点击「收藏」图标，或在上方粘贴分享链接保存，之后就会自动检测更新。</p>
    </div>

    <!-- Empty filter -->
    <div
      v-else-if="filteredLinks.length === 0"
      class="glass-card rounded-2xl p-6 text-center text-sm text-slate-500 dark:text-slate-400"
    >
      当前筛选条件下没有收藏，<button type="button" class="text-indigo-600 dark:text-indigo-300 underline" @click="filter = 'all'">查看全部</button>
    </div>

    <!-- Bookmark list -->
    <section v-else class="glass-card rounded-2xl p-1.5 sm:p-2 divide-y divide-slate-200/60 dark:divide-slate-800/60" aria-label="常用分享收藏">
      <article v-for="item in filteredLinks" :key="item.id" class="px-2 sm:px-3 py-2 sm:py-2.5">
        <div class="flex items-center gap-1.5 sm:gap-2.5">
          <span
            class="shrink-0 inline-flex items-center justify-center rounded-md px-1.5 py-0.5 text-[11px] font-semibold leading-none h-5 min-w-[2.25rem]"
            :class="[getPlatformMeta(item.platform).bg, getPlatformMeta(item.platform).text]"
          >
            {{ getPlatformMeta(item.platform).short }}
          </span>
          <a
            :href="itemLink(item)"
            target="_blank"
            rel="noopener noreferrer"
            class="flex-1 min-w-0 truncate text-[13px] sm:text-sm font-medium text-slate-800 dark:text-slate-100 hover:text-indigo-600 dark:hover:text-indigo-300"
            :title="item.title || item.url"
          >
            {{ item.title || item.url }}
          </a>
          <span
            v-if="item.has_update"
            class="shrink-0 inline-flex items-center gap-0.5 rounded-full border border-amber-500/30 bg-amber-500/15 px-1.5 h-5 text-[11px] font-semibold text-amber-700 dark:text-amber-300"
          >
            <Sparkles class="h-3 w-3" />
            <span>有更新</span>
          </span>
          <span
            v-if="itemPwd(item)"
            class="hidden sm:inline-flex shrink-0 items-center rounded-md bg-amber-500/10 px-1.5 py-0.5 text-[11px] font-mono text-amber-700 dark:text-amber-300"
          >
            {{ itemPwd(item) }}
          </span>
          <span
            class="shrink-0 inline-flex items-center gap-1 rounded-full border px-1.5 sm:px-2 h-5 text-[11px] font-medium leading-none"
            :class="getStatusMeta(itemStatus(item)).cls"
            :title="getStatusMeta(itemStatus(item)).label"
          >
            <span class="h-1.5 w-1.5 rounded-full" :style="{ background: getStatusMeta(itemStatus(item)).dot }"></span>
            <span>{{ getStatusMeta(itemStatus(item)).short }}</span>
          </span>
          <div class="flex items-center shrink-0 -mr-0.5">
            <button
              type="button"
              @click="copyItemLink(item)"
              class="p-1.5 rounded-lg text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 hover:bg-slate-500/10"
              title="复制链接"
              aria-label="复制链接"
            >
              <Copy class="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              @click="checkLink(item)"
              :disabled="!!verifyingId || checkingAll"
              class="p-1.5 rounded-lg text-slate-400 hover:text-indigo-600 dark:hover:text-indigo-300 hover:bg-slate-500/10 disabled:opacity-40"
              title="重新检测这个链接"
              aria-label="重新检测"
            >
              <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': verifyingId === item.id }" />
            </button>
            <button
              type="button"
              @click="removeLink(item)"
              :disabled="deletingId === item.id"
              class="p-1.5 rounded-lg text-slate-400 hover:text-rose-600 dark:hover:text-rose-400 hover:bg-rose-500/10 disabled:opacity-40"
              title="删除收藏"
              aria-label="删除收藏"
            >
              <Trash2 class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>

        <!-- Update note / meta line -->
        <div
          v-if="item.has_update || item.update_note"
          class="mt-1.5 sm:pl-[4.35rem] flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px] sm:text-xs"
        >
          <span v-if="item.group_name" class="rounded bg-slate-500/10 px-1 py-0.5">{{ item.group_name }}</span>
          <span v-if="item.has_update" class="inline-flex items-center gap-1 font-medium text-amber-700 dark:text-amber-300">
            <Sparkles class="h-3 w-3 shrink-0" />
            <span>更新：{{ item.update_note || '检测到变化' }}<template v-if="item.update_at"> · {{ formatTime(item.update_at) }}</template></span>
          </span>
          <span v-else class="text-slate-400">
            上次更新：{{ item.update_note }}<template v-if="item.update_at"> · {{ formatTime(item.update_at) }}</template>
          </span>
          <button
            v-if="item.has_update"
            type="button"
            @click="ackUpdate(item)"
            class="btn-ghost py-0.5 px-1.5 text-[11px] text-indigo-600 dark:text-indigo-300"
          >
            知道了
          </button>
          <span class="text-slate-400 dark:text-slate-500">
            {{ item.content_summary ? `内容：${item.content_summary} · ` : '' }}检测于 {{ formatTime(item.last_checked_at) }}
          </span>
        </div>
        <div v-else class="mt-1 sm:pl-[4.35rem] flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[11px] text-slate-400 dark:text-slate-500">
          <span v-if="item.content_summary">内容：{{ item.content_summary }} · </span>
          <span>检测于 {{ formatTime(item.last_checked_at) }}</span>
          <span v-if="item.group_name" class="rounded bg-slate-500/10 px-1 py-0.5">{{ item.group_name }}</span>
          <span v-if="item.status_msg && itemStatus(item) !== 'valid'" class="truncate max-w-full">· {{ item.status_msg }}</span>
        </div>
      </article>
    </section>

    <p class="text-[11px] text-slate-400 dark:text-slate-500 px-1">
      提示：链接失效、恢复有效，或分享内容变化都会标记「有更新」；夸克、百度、迅雷支持内容级变化检测（分享文件数量/大小/名称变化）。
    </p>

    <!-- Toast -->
    <div
      v-if="toast"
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
      <span>{{ toast }}</span>
    </div>
  </div>
</template>