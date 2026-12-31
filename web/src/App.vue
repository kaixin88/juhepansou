<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import {
  Search,
  Bookmark,
  KeyRound,
  Database,
  Bot,
  Sun,
  Moon,
  Cloud,
  Lock,
  LogOut,
  RefreshCw,
  Sparkles,
  ShieldCheck,
  X,
} from 'lucide-vue-next'
import {
  apiFetch,
  AuthRequiredError,
  clearDesktopToken,
  desktopDataDir,
  isDesktop,
  isFixedEdition,
  openDesktopDataDir,
  setDesktopToken,
} from './api'
import SearchView from './views/SearchView.vue'
import SubscriptionsView from './views/SubscriptionsView.vue'
import ApiKeysView from './views/ApiKeysView.vue'
import AICallView from './views/AICallView.vue'
import SourcesSettingsView from './views/SourcesSettingsView.vue'

type Tab = 'search' | 'ai' | 'subs' | 'api' | 'sources'

const activeTab = ref<Tab>('search')
const darkMode = ref(false)
const authRequired = ref(false)
const authenticated = ref(false)
const authChecked = ref(false)
const passwordForced = ref(false)
const setupRequired = ref(false)
const loginDialogOpen = ref(false)
const pendingTab = ref<Tab | null>(null)
const passwordInput = ref('')
const setupPassword = ref('')
const setupConfirm = ref('')
const authError = ref('')
const authLoading = ref(false)
const unreadCount = ref(0)
const searchPrefill = ref('')
const mobileSearchSeed = ref(0)
const bookmarkSeed = ref(0)
const subsSeed = ref(0)
const desktopMode = ref(isDesktop())
const fixedEdition = ref(isFixedEdition())
const desktopDataPath = ref(desktopDataDir())

function goTab(tab: Tab) {
  if (tab !== 'search' && !authChecked.value) {
    pendingTab.value = tab
    return
  }
  if (tab !== 'search' && authRequired.value && !authenticated.value) {
    pendingTab.value = tab
    loginDialogOpen.value = true
    return
  }
  activeTab.value = tab
  if (tab === 'search') bookmarkSeed.value++
}

function applyTheme(dark: boolean) {
  darkMode.value = dark
  document.documentElement.classList.toggle('dark', dark)
  localStorage.setItem('qidian_theme', dark ? 'dark' : 'light')
}

function toggleTheme() {
  applyTheme(!darkMode.value)
}

async function checkAuthAndUnread() {
  try {
    const st = await apiFetch<{
      admin_password_enabled: boolean
      authenticated: boolean
      setup_required?: boolean
      password_forced?: boolean
      ai_enabled?: boolean
      desktop?: boolean
    }>('/api/auth/status')
    desktopMode.value = st.desktop === true || isDesktop()
    if (desktopMode.value) desktopDataPath.value = desktopDataDir()
    passwordForced.value = st.password_forced === true
    authRequired.value = st.admin_password_enabled
    authenticated.value = st.authenticated || !st.admin_password_enabled
    setupRequired.value = st.setup_required === true
    authChecked.value = true
    if (st.desktop && !st.authenticated) clearDesktopToken()
    if (pendingTab.value) {
      if (authRequired.value && !authenticated.value) {
        loginDialogOpen.value = true
      } else {
        activeTab.value = pendingTab.value
        pendingTab.value = null
      }
    }
    if (authRequired.value && !authenticated.value) {
      unreadCount.value = 0
      return
    }
    const linksRes = await apiFetch<{ has_update_total?: number }>('/api/console/subscriptions/links')
    unreadCount.value = linksRes.has_update_total || 0
  } catch (e) {
    if (e instanceof AuthRequiredError) {
      authRequired.value = true
      authenticated.value = false
    }
    authChecked.value = true
  }
}

async function submitLogin() {
  authError.value = ''
  if (!passwordInput.value.trim()) {
    authError.value = '请输入管理密码'
    return
  }
  authLoading.value = true
  try {
    const res = await apiFetch<{ ok: boolean; desktop_token?: string }>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ password: passwordInput.value }),
    })
    if (res?.desktop_token) setDesktopToken(res.desktop_token)
    passwordInput.value = ''
    authError.value = ''
    authenticated.value = true
    loginDialogOpen.value = false
    if (pendingTab.value) {
      activeTab.value = pendingTab.value
      pendingTab.value = null
    }
    await checkAuthAndUnread()
  } catch (e: any) {
    authError.value = e?.message || '登录失败'
  } finally {
    authLoading.value = false
  }
}

async function submitSetup() {
  authError.value = ''
  const pw = setupPassword.value.trim()
  if (pw.length < 8) {
    authError.value = '管理密码至少 8 位'
    return
  }
  if (!/[A-Za-z]/.test(pw) || !/\d/.test(pw)) {
    authError.value = '管理密码需同时包含字母和数字'
    return
  }
  if (pw !== setupConfirm.value.trim()) {
    authError.value = '两次输入的密码不一致'
    return
  }
  authLoading.value = true
  try {
    const res = await apiFetch<{ ok: boolean; desktop_token?: string }>('/api/auth/setup', {
      method: 'POST',
      body: JSON.stringify({ password: pw, confirm: setupConfirm.value.trim() }),
    })
    if (res?.desktop_token) setDesktopToken(res.desktop_token)
    setupPassword.value = ''
    setupConfirm.value = ''
    authError.value = ''
    setupRequired.value = false
    authRequired.value = true
    authenticated.value = true
    loginDialogOpen.value = false
    if (pendingTab.value) {
      activeTab.value = pendingTab.value
      pendingTab.value = null
    }
    await checkAuthAndUnread()
  } catch (e: any) {
    authError.value = e?.message || '设置失败'
  } finally {
    authLoading.value = false
  }
}

async function logout() {
  try {
    await apiFetch('/api/auth/logout', { method: 'POST' })
  } catch {
    // ignore
  }
  if (desktopMode.value) clearDesktopToken()
  authenticated.value = false
  loginDialogOpen.value = false
  pendingTab.value = null
  unreadCount.value = 0
  activeTab.value = 'search'
}

function closeLogin() {
  loginDialogOpen.value = false
  pendingTab.value = null
  authError.value = ''
}

function handleAuthRequired() {
  authenticated.value = false
  loginDialogOpen.value = true
}
function handlePasswordChanged(enabled: boolean) {
  authRequired.value = enabled
  authenticated.value = true
  loginDialogOpen.value = false
}

const navItems = computed(() => [
  { id: 'search' as Tab, label: '聚合搜索', short: '搜索', desc: '搜索网盘资源', icon: Search, badge: 0 },
  { id: 'ai' as Tab, label: 'AI 调用', short: 'AI', desc: 'MCP · 让 AI 助手直接搜', icon: Bot, badge: 0 },
  { id: 'subs' as Tab, label: '分享收藏', short: '收藏', desc: '常用地址 · 自动检测更新', icon: Bookmark, badge: unreadCount.value },
  { id: 'api' as Tab, label: 'API 与密钥', short: '密钥', desc: '接口 / OpenAPI / MCP', icon: KeyRound, badge: 0 },
  { id: 'sources' as Tab, label: '设置', short: '设置', desc: '偏好 / 安全', icon: Database, badge: 0 },
])

const pageTitle = computed(() => {
  switch (activeTab.value) {
    case 'search':
      return '聚合搜索'
    case 'ai':
      return 'AI 调用'
    case 'subs':
      return '常用分享收藏'
    case 'api':
      return 'API 与密钥'
    case 'sources':
      return '系统设置'
  }
})

onMounted(() => {
  const saved = localStorage.getItem('qidian_theme')
  if (saved === 'dark') applyTheme(true)
  else if (saved === 'light') applyTheme(false)
  else applyTheme(window.matchMedia?.('(prefers-color-scheme: dark)').matches ?? false)
  checkAuthAndUnread()
})
</script>

<template>
  <div class="min-h-screen flex flex-col lg:flex-row">
    <!-- Desktop Sidebar -->
    <aside
      class="hidden lg:flex lg:flex-col lg:w-64 xl:w-68 shrink-0 sticky top-0 h-screen border-r border-slate-200/70 dark:border-slate-800/70 glass-panel p-4"
    >
      <!-- Brand -->
      <div class="flex items-center gap-3 px-2 py-1.5">
        <div
          class="h-10 w-10 rounded-2xl bg-gradient-to-br from-indigo-500 via-indigo-600 to-cyan-500 flex items-center justify-center text-white shadow-lg shadow-indigo-500/25 shrink-0"
        >
          <Cloud class="h-5 w-5" />
        </div>
        <div class="min-w-0">
          <div class="flex items-center gap-1.5">
            <div class="font-bold text-base tracking-tight leading-tight">起点聚合网盘搜索</div>
            <span
              v-if="desktopMode"
              class="shrink-0 text-[9px] font-semibold px-1.5 py-0.5 rounded-md bg-indigo-500/10 text-indigo-600 dark:text-indigo-300 border border-indigo-500/20"
            >
              {{ fixedEdition ? 'fixed' : '桌面版' }}
            </span>
          </div>
          <div class="text-[11px] text-slate-500 dark:text-slate-400 truncate">多平台聚合 · 逐条检测 · 分享收藏</div>
        </div>
      </div>

      <!-- Nav -->
      <nav class="mt-6 flex-1 space-y-1.5">
        <button
          v-for="item in navItems"
          :key="item.id"
          @click="goTab(item.id)"
          class="w-full flex items-center gap-3 px-3 py-2.5 rounded-2xl text-left transition-all"
          :class="
            activeTab === item.id
              ? 'bg-gradient-to-r from-indigo-500/15 via-indigo-500/10 to-cyan-500/10 text-indigo-700 dark:text-indigo-200 border border-indigo-500/30 shadow-sm'
              : 'text-slate-600 dark:text-slate-400 hover:bg-slate-500/8 hover:text-slate-900 dark:hover:text-slate-100 border border-transparent'
          "
        >
          <component :is="item.icon" class="h-[18px] w-[18px] shrink-0" />
          <div class="min-w-0 flex-1">
            <div class="text-sm font-semibold leading-tight flex items-center gap-2">
              <span>{{ item.label }}</span>
              <span
                v-if="item.badge > 0"
                class="inline-flex items-center justify-center min-w-[18px] h-[18px] px-1 rounded-full text-[10px] font-bold bg-rose-500 text-white"
              >
                {{ item.badge > 99 ? '99+' : item.badge }}
              </span>
            </div>
            <div class="text-[11px] text-slate-400 dark:text-slate-500 truncate mt-0.5">{{ item.desc }}</div>
          </div>
        </button>
      </nav>

      <!-- Footer principles & theme -->
      <div class="space-y-3 pt-4 border-t border-slate-200/60 dark:border-slate-800/60">
        <div class="rounded-2xl bg-slate-500/5 dark:bg-slate-800/40 p-3 text-[11px] text-slate-500 dark:text-slate-400 space-y-1.5">
          <div class="flex items-center gap-1.5 font-medium text-slate-700 dark:text-slate-200">
            <ShieldCheck class="h-3.5 w-3.5 text-emerald-500" />
            <span>不登录网盘 · 零 Cookie</span>
          </div>
          <p class="leading-relaxed">不保存任何网盘账号信息，所有保存/转存/下载操作均跳转浏览器完成。</p>
        </div>

        <div class="flex items-center gap-2">
          <button @click="toggleTheme" class="btn-secondary flex-1 justify-center" title="切换深浅色主题">
            <Sun v-if="darkMode" class="h-4 w-4 text-amber-400" />
            <Moon v-else class="h-4 w-4 text-indigo-500" />
            <span>{{ darkMode ? '浅色模式' : '深色模式' }}</span>
          </button>
          <button
            v-if="authRequired && authenticated"
            @click="logout"
            class="btn-secondary"
            title="退出管理密码会话"
          >
            <LogOut class="h-4 w-4" />
          </button>
        </div>
      </div>
    </aside>

    <!-- Main Content Area -->
    <div class="flex-1 flex flex-col min-w-0 min-h-screen">
      <!-- Mobile / Top Header -->
      <header
        class="lg:hidden sticky top-0 z-30 glass-panel border-b border-slate-200/70 dark:border-slate-800/70 px-4 py-3 flex items-center justify-between"
      >
        <div class="flex items-center gap-2.5">
          <div
            class="h-8 w-8 rounded-xl bg-gradient-to-br from-indigo-500 to-cyan-500 flex items-center justify-center text-white shadow-md shadow-indigo-500/25"
          >
            <Cloud class="h-4 w-4" />
          </div>
          <div>
            <div class="font-bold text-sm leading-tight">起点聚合网盘搜索</div>
            <div class="text-[10px] text-slate-500 dark:text-slate-400">{{ pageTitle }}</div>
          </div>
        </div>
        <div class="flex items-center gap-1.5">
          <button @click="toggleTheme" class="btn-ghost p-2" title="切换主题">
            <Sun v-if="darkMode" class="h-4 w-4 text-amber-400" />
            <Moon v-else class="h-4 w-4 text-indigo-500" />
          </button>
          <button
            v-if="authRequired && authenticated"
            @click="logout"
            class="btn-ghost p-2"
            title="退出管理密码会话"
          >
            <LogOut class="h-4 w-4" />
          </button>
        </div>
      </header>

      <!-- Desktop Top Bar -->
      <header
        class="hidden lg:flex sticky top-0 z-20 h-14 px-8 items-center justify-between glass-panel border-b border-slate-200/60 dark:border-slate-800/60"
      >
        <div class="flex items-center gap-2.5">
          <h1 class="text-base font-bold">{{ pageTitle }}</h1>
          <span class="text-xs text-slate-400 dark:text-slate-500">·</span>
          <span class="text-xs text-slate-500 dark:text-slate-400 flex items-center gap-1">
            <Sparkles class="h-3.5 w-3.5 text-indigo-500" />
            多平台聚合 · 逐条检测 · 去重排序
          </span>
        </div>
        <div class="flex items-center gap-2 text-xs text-slate-500 dark:text-slate-400">
          <span class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full bg-emerald-500/10 text-emerald-700 dark:text-emerald-300 border border-emerald-500/20 font-medium">
            <span class="h-1.5 w-1.5 rounded-full bg-emerald-500 animate-pulse"></span>
            {{ desktopMode ? '桌面版运行中' : '服务运行中' }}
          </span>
        </div>
      </header>

      <!-- Page Content -->
      <main class="flex-1 px-3 sm:px-6 lg:px-8 py-4 lg:py-6 pb-24 lg:pb-8 max-w-[1440px] w-full mx-auto min-w-0">
        <SearchView
          v-show="activeTab === 'search'"
          :prefill="searchPrefill"
          :seed="mobileSearchSeed"
          :bookmark-seed="bookmarkSeed"
          :authenticated="authenticated"
          @subscribe="goTab('subs')"
          @bookmark-saved="subsSeed++"
          @auth-required="handleAuthRequired"
        />
        <AICallView
          v-if="activeTab === 'ai' && authenticated"
          @auth-required="handleAuthRequired"
        />
        <SubscriptionsView
          v-if="activeTab === 'subs' && authenticated"
          :refresh-seed="subsSeed"
          @unread-changed="unreadCount = $event"
          @auth-required="handleAuthRequired"
        />
        <ApiKeysView
          v-if="activeTab === 'api' && authenticated"
          @auth-required="handleAuthRequired"
        />
        <SourcesSettingsView
          v-if="activeTab === 'sources' && authenticated"
          :password-forced="passwordForced"
          @auth-required="handleAuthRequired"
          @password-changed="handlePasswordChanged"
        />
      </main>
    </div>

    <!-- Mobile Bottom Navigation -->
    <nav
      class="lg:hidden fixed bottom-0 inset-x-0 z-30 glass-panel border-t border-slate-200/70 dark:border-slate-800/70 px-2 pt-1.5 pb-[calc(0.375rem+env(safe-area-inset-bottom))] flex items-center justify-around"
    >
      <button
        v-for="item in navItems"
        :key="item.id"
        @click="goTab(item.id)"
        class="relative flex flex-col items-center gap-0.5 px-3 py-1.5 rounded-xl transition-colors"
        :class="activeTab === item.id ? 'text-indigo-600 dark:text-indigo-300 font-semibold' : 'text-slate-500 dark:text-slate-400'"
      >
        <component :is="item.icon" class="h-5 w-5" />
        <span class="text-[11px]">{{ item.short }}</span>
        <span
          v-if="item.badge > 0"
          class="absolute top-0.5 right-1.5 min-w-[16px] h-[16px] px-1 rounded-full text-[9px] font-bold bg-rose-500 text-white flex items-center justify-center"
        >
          {{ item.badge > 99 ? '99+' : item.badge }}
        </span>
      </button>
    </nav>

    <!-- First-run Admin Password Setup Dialog -->
    <div
      v-if="setupRequired && authRequired && !authenticated && loginDialogOpen"
      class="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/55 backdrop-blur-sm p-4"
    >
      <div class="glass-card w-full max-w-sm rounded-3xl p-6 space-y-4 bg-white dark:bg-slate-900">
        <div class="flex items-center gap-2.5">
          <div class="h-10 w-10 rounded-2xl bg-indigo-500/15 text-indigo-600 dark:text-indigo-300 flex items-center justify-center">
            <Lock class="h-5 w-5" />
          </div>
          <div>
            <h2 class="font-bold text-base">首次进入管理功能：设置管理密码</h2>
            <p class="text-xs text-slate-500 dark:text-slate-400">打开应用和搜索资源无需密码；管理密码用于保护 API 密钥与控制台设置</p>
          </div>
        </div>
        <form @submit.prevent="submitSetup" class="space-y-3">
          <input
            v-model="setupPassword"
            type="password"
            autocomplete="new-password"
            autofocus
            placeholder="设置管理密码（至少 8 位，包含字母和数字）"
            class="input-base"
          />
          <input
            v-model="setupConfirm"
            type="password"
            autocomplete="new-password"
            placeholder="再次输入管理密码"
            class="input-base"
          />
          <p class="text-[11px] leading-relaxed text-slate-500 dark:text-slate-400">
            密码至少 8 位，需同时包含字母和数字。设置后请妥善保管，后续进入管理页面需要用此密码登录。
          </p>
          <p v-if="authError" class="text-xs text-rose-500">{{ authError }}</p>
          <button type="submit" :disabled="authLoading" class="btn-primary w-full py-2.5">
            <RefreshCw v-if="authLoading" class="h-4 w-4 animate-spin" />
            <span>{{ authLoading ? '保存中...' : '设置并进入' }}</span>
          </button>
          <button type="button" @click="closeLogin" class="btn-ghost w-full py-2 text-xs">
            暂不设置，返回搜索
          </button>
        </form>
      </div>
    </div>

    <!-- Admin Password Login Dialog -->
    <div
      v-if="loginDialogOpen && authRequired && !authenticated && !setupRequired"
      class="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/55 backdrop-blur-sm p-4"
    >
      <div class="glass-card w-full max-w-sm rounded-3xl p-6 space-y-4 bg-white dark:bg-slate-900">
        <div class="flex items-center justify-between">
          <div class="flex items-center gap-2.5">
            <div class="h-10 w-10 rounded-2xl bg-indigo-500/15 text-indigo-600 dark:text-indigo-300 flex items-center justify-center">
              <Lock class="h-5 w-5" />
            </div>
            <div>
              <h2 class="font-bold text-base">验证管理密码</h2>
              <p class="text-xs text-slate-500 dark:text-slate-400">仅管理功能需要验证；打开应用和搜索资源不需要密码</p>
            </div>
          </div>
          <button type="button" @click="closeLogin" class="btn-ghost p-1.5" title="关闭">
            <X class="h-4 w-4" />
          </button>
        </div>
        <form @submit.prevent="submitLogin" class="space-y-3">
          <input
            v-model="passwordInput"
            type="password"
            autocomplete="current-password"
            autofocus
            placeholder="请输入管理密码"
            class="input-base"
          />
          <p v-if="authError" class="text-xs text-rose-500">{{ authError }}</p>
          <button type="submit" :disabled="authLoading" class="btn-primary w-full py-2.5">
            <RefreshCw v-if="authLoading" class="h-4 w-4 animate-spin" />
            <span>{{ authLoading ? '验证中...' : '验证' }}</span>
          </button>
        </form>
        <div v-if="desktopMode" class="rounded-2xl bg-indigo-500/5 dark:bg-indigo-500/10 border border-indigo-500/15 p-3 space-y-2">
          <div class="text-[11px] text-slate-500 dark:text-slate-400 leading-relaxed">
            管理密码仅用于保护管理功能，不影响打开应用和搜索。若忘记密码，可打开数据目录，删除
            <span class="font-semibold text-slate-700 dark:text-slate-200">qidian.db</span>
            中 settings 表的
            <span class="font-semibold text-slate-700 dark:text-slate-200">admin_password_hash</span>
            记录后重启应用。数据目录：<span class="break-all">{{ desktopDataPath }}</span>
          </div>
          <button type="button" @click="openDesktopDataDir" class="btn-secondary w-full justify-center px-2 py-1.5 text-[11px]">
            打开数据目录
          </button>
        </div>
        <div v-else-if="passwordForced" class="rounded-2xl bg-indigo-500/5 dark:bg-indigo-500/10 border border-indigo-500/15 p-3 text-[11px] leading-relaxed text-slate-500 dark:text-slate-400">
          飞牛端初始管理密码为 <span class="font-semibold text-slate-700 dark:text-slate-200">123456</span>；登录后可在「设置」中修改为自己的密码。管理密码仅用于保护管理功能，打开应用和搜索资源不需要密码。
        </div>
        <div v-else class="text-[11px] text-slate-400 dark:text-slate-500 flex items-start gap-1.5">
          <X class="h-3.5 w-3.5 shrink-0 mt-0.5" />
          <span>管理密码仅用于保护管理功能，打开应用和搜索资源不需要密码。若遗忘密码，请按应用说明重置后重新设置。</span>
        </div>
      </div>
    </div>
  </div>
</template>
