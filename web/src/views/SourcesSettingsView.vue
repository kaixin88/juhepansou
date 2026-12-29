<script setup lang="ts">
import { onMounted, ref } from 'vue'
import {
  Settings as SettingsIcon,
  Save,
  Lock,
  Shield,
  Eye,
  EyeOff,
  RefreshCw,
  CheckCircle2,
  AlertTriangle,
  Sparkles,
} from 'lucide-vue-next'
import { apiFetch, AuthRequiredError, isDesktop } from '../api'
import type { AppSettings } from '../types'

const emit = defineEmits<{
  (e: 'auth-required'): void
}>()

const loading = ref(false)
const toast = ref('')
const toastError = ref(false)

function showToast(msg: string, isErr = false) {
  toast.value = msg
  toastError.value = isErr
  window.setTimeout(() => {
    if (toast.value === msg) toast.value = ''
  }, 2600)
}

const settings = ref<AppSettings | null>(null)
const desktopMode = isDesktop()
const savingSettings = ref(false)
const newPassword = ref('')
const confirmPassword = ref('')
const showPassword = ref(false)
const savingPassword = ref(false)

async function loadSettings() {
  loading.value = true
  try {
    const res = await apiFetch<{ ok: boolean; settings: AppSettings }>('/api/console/settings')
    settings.value = res.settings
  } catch (e: any) {
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '加载失败', true)
  } finally {
    loading.value = false
  }
}

async function saveSettings() {
  if (!settings.value) return
  savingSettings.value = true
  try {
    const res = await apiFetch<{ ok: boolean; settings: AppSettings; warning?: string }>('/api/console/settings', {
      method: 'PUT',
      body: JSON.stringify(settings.value),
    })
    settings.value = res.settings
    if (res.warning) showToast(res.warning, true)
    else showToast('设置已保存')
  } catch (e: any) {
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '保存失败', true)
  } finally {
    savingSettings.value = false
  }
}

function onToggleListenIPv6(e: Event) {
  const el = e.target as HTMLInputElement
  if (el.checked) {
    const ok = window.confirm(
      '开启后本服务会同时监听所有 IPv6 地址（包括公网 IPv6），局域网和公网 IPv6 设备都可能直接访问本服务端口，存在服务暴露风险。\n\n请确认已修改默认管理密码并了解相关风险，仍要开启吗？'
    )
    if (!ok) {
      el.checked = false
      return
    }
  }
  if (settings.value) settings.value.listen_ipv6 = el.checked
}

async function applyAdminPassword(password: string) {
  savingPassword.value = true
  try {
    const res = await apiFetch<{ ok: boolean; admin_password_enabled: boolean }>(
      '/api/console/admin-password',
      { method: 'POST', body: JSON.stringify({ password }) }
    )
    if (settings.value) {
      settings.value.admin_password_enabled = !!res.admin_password_enabled
    }
    newPassword.value = ''
    confirmPassword.value = ''
    showToast('管理密码已更新')
  } catch (e: any) {
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '操作失败', true)
  } finally {
    savingPassword.value = false
  }
}

function submitSetPassword() {
  const pw = newPassword.value.trim()
  if (pw.length < 4) {
    showToast('管理密码至少需要 4 位字符', true)
    return
  }
  if (pw !== confirmPassword.value.trim()) {
    showToast('两次输入的密码不一致', true)
    return
  }
  applyAdminPassword(pw)
}

onMounted(loadSettings)
</script>

<template>
  <div class="space-y-5">
    <section class="glass-card rounded-2xl p-3.5 sm:p-4 relative overflow-hidden">
      <div
        class="pointer-events-none absolute -right-12 -top-12 h-48 w-48 rounded-full bg-gradient-to-br from-cyan-500/20 to-indigo-500/10 blur-2xl"
      ></div>
      <div class="relative flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div class="space-y-1">
          <h2 class="text-xl sm:text-2xl font-bold tracking-tight">系统设置</h2>
          <p class="text-sm text-slate-500 dark:text-slate-400">日常使用偏好与安全设置，修改即刻生效。</p>
        </div>
        <button @click="loadSettings" :disabled="loading" class="btn-secondary shrink-0">
          <RefreshCw class="h-4 w-4" :class="{ 'animate-spin': loading }" />
          <span>刷新</span>
        </button>
      </div>
    </section>

    <section v-if="settings" class="glass-card rounded-2xl p-3.5 sm:p-4 space-y-3">
      <div class="flex items-center justify-between gap-3">
        <div>
          <h3 class="font-bold text-base flex items-center gap-2">
            <SettingsIcon class="h-4 w-4 text-indigo-500" />
            <span>搜索与订阅偏好</span>
          </h3>
          <p class="text-xs text-slate-500 dark:text-slate-400 mt-0.5">全站默认行为配置。</p>
        </div>
        <button @click="saveSettings" :disabled="savingSettings" class="btn-primary">
          <RefreshCw v-if="savingSettings" class="h-4 w-4 animate-spin" />
          <Save v-else class="h-4 w-4" />
          <span>保存设置</span>
        </button>
      </div>

      <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
        <div class="rounded-2xl bg-slate-500/5 dark:bg-slate-800/40 border border-slate-200/60 dark:border-slate-800/60 p-4 space-y-3">
          <div class="text-xs font-semibold text-slate-700 dark:text-slate-200">搜索与收藏巡检</div>
          <label class="flex items-center justify-between gap-3 text-sm cursor-pointer">
            <div>
              <div class="font-medium">自动检测分享链接</div>
              <div class="text-xs text-slate-500">搜索时逐条检测链接，并定时巡检收藏的分享地址</div>
            </div>
            <input type="checkbox" v-model="settings.verify_enabled" class="w-4 h-4 rounded shrink-0" />
          </label>
          <label class="flex items-center justify-between gap-3 text-sm cursor-pointer">
            <div>
              <div class="font-medium">收藏后台自动巡检</div>
              <div class="text-xs text-slate-500">每 6 小时检测收藏的分享地址，有状态或内容变化会标记「有更新」</div>
            </div>
            <input type="checkbox" v-model="settings.auto_sub_check_enabled" class="w-4 h-4 rounded shrink-0" />
          </label>
        </div>

        <div class="rounded-2xl bg-slate-500/5 dark:bg-slate-800/40 border border-slate-200/60 dark:border-slate-800/60 p-4 space-y-2">
          <div class="text-xs font-semibold text-slate-700 dark:text-slate-200">检测说明</div>
          <p class="text-xs text-slate-500 leading-relaxed">
            搜索结果会逐条匿名检测链接，检测完一条展示一条；失效或暂无法确认的链接会被自动过滤，不会出现在结果列表中。
          </p>
          <p class="text-xs text-slate-500 leading-relaxed">
            关闭「自动检测分享链接」后，后台巡检会暂停；搜索结果仍会按需检测。
          </p>
        </div>

        <div class="rounded-2xl bg-slate-500/5 dark:bg-slate-800/40 border border-slate-200/60 dark:border-slate-800/60 p-4 space-y-3 md:col-span-2">
          <div class="text-xs font-semibold text-slate-700 dark:text-slate-200">网络（可选）</div>
          <div>
            <label class="block text-xs text-slate-500 mb-1">
              出口代理地址（HTTP / SOCKS5，如 <code class="font-mono">http://127.0.0.1:7890</code>，留空直连）
            </label>
            <input v-model="settings.proxy_url" type="text" placeholder="留空则默认直连" class="input-base py-1.5 text-sm font-mono" />
          </div>
          <div v-if="!desktopMode" class="rounded-xl border border-amber-500/30 bg-amber-500/5 p-3 space-y-2">
            <label class="flex items-start justify-between gap-3 cursor-pointer">
              <div class="space-y-1">
                <div class="text-sm font-medium flex items-center gap-1.5">
                  <AlertTriangle class="h-4 w-4 text-amber-500 shrink-0" />
                  <span>允许 IPv6 访问（默认关闭）</span>
                </div>
                <p class="text-xs text-slate-500 dark:text-slate-400 leading-relaxed">
                  关闭时仅监听 IPv4。开启后会同时监听本机所有 IPv6 地址（包括公网 IPv6），局域网和公网 IPv6 设备都可能直接访问本服务端口，存在服务暴露风险。请先修改默认管理密码，并确认路由器与防火墙策略后再开启。
                </p>
              </div>
              <input
                type="checkbox"
                :checked="settings.listen_ipv6"
                @change="onToggleListenIPv6"
                class="w-4 h-4 rounded shrink-0 mt-1"
              />
            </label>
            <p class="text-[11px] text-slate-400 dark:text-slate-500">保存设置后立即生效，无需重启服务。</p>
          </div>
        </div>
      </div>
    </section>

    <section v-if="settings" class="glass-card rounded-2xl p-3.5 sm:p-4 space-y-3">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div class="flex items-center gap-3">
          <div
            class="h-10 w-10 rounded-2xl flex items-center justify-center bg-emerald-500/15 text-emerald-600 dark:text-emerald-300"
          >
            <Lock class="h-5 w-5" />
          </div>
          <div>
            <h3 class="font-bold text-base">管理密码（访问保护已开启）</h3>
            <p class="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              未登录无法查看完整 API 密钥，也不能修改设置、订阅与收藏。管理密码只保护本控制台，不影响对外 API 的密钥校验。
            </p>
            <p class="text-[11px] text-slate-400 dark:text-slate-500 mt-0.5">
              首次安装的初始密码见应用数据目录 initial_password.txt 或应用日志；修改密码后该文件会自动删除。
            </p>
          </div>
        </div>
      </div>

      <form @submit.prevent="submitSetPassword" class="flex flex-col sm:flex-row gap-2.5 sm:items-end">
        <div class="flex-1 relative">
          <label class="block text-xs text-slate-500 mb-1">
            修改管理密码
          </label>
          <input
            v-model="newPassword"
            :type="showPassword ? 'text' : 'password'"
            autocomplete="new-password"
            placeholder="至少 4 位字符"
            class="input-base pr-10"
          />
          <button
            type="button"
            @click="showPassword = !showPassword"
            class="absolute right-2.5 bottom-2.5 text-slate-400 hover:text-slate-600"
          >
            <EyeOff v-if="showPassword" class="h-4 w-4" />
            <Eye v-else class="h-4 w-4" />
          </button>
        </div>
        <div class="flex-1 relative">
          <label class="block text-xs text-slate-500 mb-1">确认新密码</label>
          <input
            v-model="confirmPassword"
            :type="showPassword ? 'text' : 'password'"
            autocomplete="new-password"
            placeholder="再次输入新密码"
            class="input-base pr-10"
          />
        </div>
        <button type="submit" :disabled="savingPassword" class="btn-primary shrink-0 py-2.5">
          <Shield class="h-4 w-4" />
          <span>{{ savingPassword ? '处理中...' : '更新密码' }}</span>
        </button>
      </form>
    </section>

    <div
      v-if="toast"
      class="fixed bottom-20 lg:bottom-6 right-5 z-50 px-4 py-2.5 rounded-2xl shadow-xl text-sm font-medium flex items-center gap-2 card-enter"
      :class="toastError ? 'bg-rose-600 text-white' : 'bg-slate-900 dark:bg-white text-white dark:text-slate-900'"
    >
      <AlertTriangle v-if="toastError" class="h-4 w-4" />
      <CheckCircle2 v-else class="h-4 w-4 text-emerald-400 dark:text-emerald-600" />
      <span>{{ toast }}</span>
    </div>
  </div>
</template>
