<script setup lang="ts">
import { onMounted, ref } from 'vue'
import {
  Settings as SettingsIcon,
  Save,
  Lock,
  Shield,
  Bot,
  Eye,
  EyeOff,
  RefreshCw,
  CheckCircle2,
  AlertTriangle,
  Sparkles,
} from 'lucide-vue-next'
import { apiFetch, AuthRequiredError, clearDesktopToken, isDesktop, setDesktopToken } from '../api'
import type { AppSettings } from '../types'

const { passwordForced = false } = defineProps<{
  passwordForced?: boolean
}>()

const emit = defineEmits<{
  (e: 'auth-required'): void
  (e: 'password-changed', enabled: boolean): void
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
const savingAI = ref(false)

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
      '开启后本服务会同时监听所有 IPv6 地址（包括公网 IPv6），局域网和公网 IPv6 设备都可能直接访问本服务端口，存在服务暴露风险。\n\n建议先设置管理密码（飞牛端已默认启用）并确认了解相关风险，仍要开启吗？'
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
    const res = await apiFetch<{ ok: boolean; admin_password_enabled: boolean; desktop_token?: string }>(
      '/api/console/admin-password',
      { method: 'POST', body: JSON.stringify({ password }) }
    )
    if (res.desktop_token) setDesktopToken(res.desktop_token)
    if (settings.value) {
      settings.value.admin_password_enabled = !!res.admin_password_enabled
    }
    newPassword.value = ''
    confirmPassword.value = ''
    emit('password-changed', true)
    showToast('管理密码已更新')
  } catch (e: any) {
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '操作失败', true)
  } finally {
    savingPassword.value = false
  }
}

async function disableAdminPassword() {
  if (!window.confirm('关闭后，局域网内任何设备无需登录即可访问控制台、查看完整 API 密钥并修改设置。确定关闭管理密码吗？')) return
  savingPassword.value = true
  try {
    await apiFetch<{ ok: boolean }>('/api/console/admin-password', { method: 'DELETE' })
    clearDesktopToken()
    if (settings.value) settings.value.admin_password_enabled = false
    emit('password-changed', false)
    showToast('已关闭管理密码，当前免密访问')
  } catch (e: any) {
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '操作失败', true)
  } finally {
    savingPassword.value = false
  }
}

async function toggleAI(e: Event) {
  const el = e.target as HTMLInputElement
  if (!settings.value || savingAI.value) return
  const target = el.checked
  savingAI.value = true
  try {
    const res = await apiFetch<{ ok: boolean; ai_enabled: boolean }>('/api/console/ai-toggle', {
      method: 'POST',
      body: JSON.stringify({ enabled: target }),
    })
    settings.value.ai_enabled = !!res.ai_enabled
    el.checked = settings.value.ai_enabled
    showToast(settings.value.ai_enabled ? 'AI 调用已开启' : 'AI 调用已关闭')
  } catch (e: any) {
    el.checked = settings.value.ai_enabled
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '操作失败', true)
  } finally {
    savingAI.value = false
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
                  关闭时仅监听 IPv4。开启后会同时监听本机所有 IPv6 地址（包括公网 IPv6），局域网和公网 IPv6 设备都可能直接访问本服务端口，存在服务暴露风险。建议先设置管理密码（飞牛端已默认启用），并确认路由器与防火墙策略后再开启。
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
            class="h-10 w-10 rounded-2xl flex items-center justify-center"
            :class="settings.ai_enabled ? 'bg-indigo-500/15 text-indigo-600 dark:text-indigo-300' : 'bg-slate-500/10 text-slate-500 dark:text-slate-400'"
          >
            <Bot class="h-5 w-5" />
          </div>
          <div>
            <h3 class="font-bold text-base flex items-center gap-2">
              <span>AI 调用（MCP 服务）</span>
              <span
                class="text-[11px] px-2 py-0.5 rounded-full border font-medium"
                :class="settings.ai_enabled ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300 border-emerald-500/20' : 'bg-slate-500/10 text-slate-500 border-slate-500/20'"
              >
                {{ settings.ai_enabled ? '已开启' : '已关闭' }}
              </span>
            </h3>
            <p class="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              允许 AI 助手（如 Claude、Cursor、Cherry Studio 等）通过 MCP 接口直接搜索资源并检验优选。默认关闭，开启后可在左侧「AI 调用」获取配置与提示词。
            </p>
            <p class="text-[11px] text-slate-400 dark:text-slate-500 mt-0.5">
              此开关仅控制 <code class="font-mono">/mcp</code>；REST 接口 <code class="font-mono">/api/v1</code> 仍由 API 密钥校验，不受影响。
            </p>
          </div>
        </div>
        <label class="flex items-center gap-2.5 text-sm cursor-pointer shrink-0">
          <span class="text-xs text-slate-500 dark:text-slate-400">{{ savingAI ? '处理中...' : '启用 AI 调用' }}</span>
          <input
            type="checkbox"
            :checked="settings.ai_enabled"
            @change="toggleAI"
            :disabled="savingAI"
            class="w-4 h-4 rounded shrink-0"
          />
        </label>
      </div>
    </section>

    <section v-if="settings" class="glass-card rounded-2xl p-3.5 sm:p-4 space-y-3">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div class="flex items-center gap-3">
          <div
            class="h-10 w-10 rounded-2xl flex items-center justify-center"
            :class="settings.admin_password_enabled ? 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-300' : 'bg-amber-500/15 text-amber-600 dark:text-amber-300'"
          >
            <Lock class="h-5 w-5" />
          </div>
          <div>
            <h3 class="font-bold text-base flex items-center gap-2">
              <span>管理密码（{{ settings.admin_password_enabled ? (passwordForced ? '飞牛端默认启用' : '已启用') : '未启用' }}）</span>
              <span
                class="text-[11px] px-2 py-0.5 rounded-full border font-medium"
                :class="settings.admin_password_enabled ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300 border-emerald-500/20' : 'bg-amber-500/10 text-amber-700 dark:text-amber-300 border-amber-500/20'"
              >
                {{ settings.admin_password_enabled ? '访问保护已开启' : '当前免密访问' }}
              </span>
            </h3>
            <p v-if="settings.admin_password_enabled" class="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              未登录无法查看完整 API 密钥，也不能修改设置、订阅与收藏。管理密码只保护本控制台，不影响对外 API 的密钥校验。
            </p>
            <p v-else class="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              当前无需登录即可访问控制台、查看完整 API 密钥并修改设置。可在此设置管理密码加强局域网访问保护，之后也能随时关闭。
            </p>
            <p v-if="settings.admin_password_enabled && passwordForced" class="text-[11px] text-slate-400 dark:text-slate-500 mt-0.5">
              飞牛 FPK 版默认强制启用管理密码且不可关闭。首次安装的初始密码见应用数据目录 initial_password.txt 或应用日志；修改密码后该文件会自动删除。
            </p>
            <p v-else-if="settings.admin_password_enabled" class="text-[11px] text-slate-400 dark:text-slate-500 mt-0.5">
              密码仅保存在本机数据库中（哈希存储）。如遗忘，可删除数据目录 juhe.db 中 settings 表的 admin_password_hash 记录后重启恢复免密。
            </p>
          </div>
        </div>
      </div>

      <form @submit.prevent="submitSetPassword" class="flex flex-col sm:flex-row gap-2.5 sm:items-end">
        <div class="flex-1 relative">
          <label class="block text-xs text-slate-500 mb-1">
            {{ settings.admin_password_enabled ? '修改管理密码' : '设置管理密码' }}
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
          <span>{{ savingPassword ? '处理中...' : (settings.admin_password_enabled ? '更新密码' : '启用管理密码') }}</span>
        </button>
        <button
          v-if="settings.admin_password_enabled && !passwordForced"
          type="button"
          @click="disableAdminPassword"
          :disabled="savingPassword"
          class="btn-secondary shrink-0 py-2.5"
        >
          <span>关闭管理密码</span>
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
