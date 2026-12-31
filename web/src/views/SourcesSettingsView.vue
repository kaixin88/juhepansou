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
  Download,
  Layers,
  RotateCcw,
  Copy,
  Globe,
  ExternalLink,
} from 'lucide-vue-next'
import { apiFetch, AuthRequiredError, clearDesktopToken, isDesktop, isFixedEdition, setDesktopToken, copyText, openExternalURL } from '../api'
import type { AppSettings, CatalogStatus, SourceConfigItem, UpdateApplyResult, UpdateStatus } from '../types'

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
const fixedEdition = isFixedEdition()
const savingSettings = ref(false)
const newPassword = ref('')
const confirmPassword = ref('')
const showPassword = ref(false)
const savingPassword = ref(false)
const savingAI = ref(false)

const catalogStatus = ref<CatalogStatus | null>(null)
const sourceItems = ref<SourceConfigItem[]>([])
const levelOptions = ref<number[]>([1, 2, 3, 4, 5])
const catalogLoading = ref(false)
const catalogSyncing = ref(false)
const savingSourceId = ref('')

const updateInfo = ref<UpdateStatus | null>(null)
const updateChecking = ref(false)
const updateApplying = ref(false)
const updateRestarting = ref(false)
const updatePollMsg = ref('')

function levelLabel(level: number) {
  if (level === 1) return '一级（最高优先级）'
  if (level === 2) return '二级（普通优先级）'
  return `${level} 级`
}

function applySourcesResponse(res: { status?: CatalogStatus; sources?: SourceConfigItem[]; level_options?: number[] }) {
  if (res.status) catalogStatus.value = res.status
  if (Array.isArray(res.sources)) sourceItems.value = res.sources
  if (Array.isArray(res.level_options) && res.level_options.length) levelOptions.value = res.level_options
}

async function loadSourcesConfig() {
  catalogLoading.value = true
  try {
    const res = await apiFetch<any>('/api/console/sources-config')
    applySourcesResponse(res)
  } catch (e: any) {
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '加载搜索源配置失败', true)
  } finally {
    catalogLoading.value = false
  }
}

async function saveSource(item: SourceConfigItem) {
  if (savingSourceId.value) return
  savingSourceId.value = item.id
  try {
    const res = await apiFetch<any>('/api/console/sources-config', {
      method: 'PUT',
      body: JSON.stringify({ id: item.id, level: item.level, enabled: item.enabled }),
    })
    applySourcesResponse(res)
    showToast(`「${item.name}」已保存：${item.enabled ? levelLabel(item.level) : '已停用'}`)
  } catch (e: any) {
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '保存搜索源配置失败', true)
    await loadSourcesConfig()
  } finally {
    savingSourceId.value = ''
  }
}

function onToggleSource(item: SourceConfigItem, e: Event) {
  item.enabled = (e.target as HTMLInputElement).checked
  void saveSource(item)
}

function onLevelSelect(item: SourceConfigItem, e: Event) {
  item.level = Number((e.target as HTMLSelectElement).value)
  void saveSource(item)
}

async function syncCatalog() {
  if (catalogSyncing.value) return
  catalogSyncing.value = true
  try {
    const res = await apiFetch<any>('/api/console/sources-config/sync', { method: 'POST' })
    applySourcesResponse(res)
    if (res.ok) showToast('已同步云端搜索源配置')
    else showToast(res.error || '云端检测失败，已使用内置默认配置', true)
  } catch (e: any) {
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '云端检测失败，已使用内置默认配置', true)
    await loadSourcesConfig()
  } finally {
    catalogSyncing.value = false
  }
}

async function resetSources() {
  if (!window.confirm('确定清除手动调整，恢复云端配置中的默认等级与启用状态吗？')) return
  try {
    const res = await apiFetch<any>('/api/console/sources-config', { method: 'DELETE' })
    applySourcesResponse(res)
    showToast('已恢复默认搜索源配置')
  } catch (e: any) {
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '恢复默认失败', true)
  }
}

async function loadUpdateStatus() {
  try {
    const res = await apiFetch<{ ok: boolean; update: UpdateStatus }>('/api/console/update')
    updateInfo.value = res.update
  } catch {
    // 更新检测失败不影响设置页其它功能。
  }
}

async function checkUpdate() {
  if (updateChecking.value || updateApplying.value) return
  updateChecking.value = true
  updatePollMsg.value = ''
  try {
    const res = await apiFetch<{ ok: boolean; update: UpdateStatus; error?: string }>('/api/console/update/check', { method: 'POST' })
    updateInfo.value = res.update
    if (res.ok) {
      showToast(res.update.has_update ? `发现新版本 v${res.update.latest_version}` : '当前已是最新版本')
    } else {
      showToast(res.error || res.update?.error || '检查更新失败', true)
    }
  } catch (e: any) {
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '检查更新失败', true)
  } finally {
    updateChecking.value = false
  }
}

async function applyUpdate() {
  if (!updateInfo.value || updateApplying.value || updateRestarting.value) return
  const target = updateInfo.value.latest_version || ''
  if (!window.confirm(`确定升级到 v${target}？将自动从最快镜像下载并校验安装包，随后重启应用。`)) return
  updateApplying.value = true
  updatePollMsg.value = '正在从最快镜像下载并校验更新…'
  try {
    const res = await apiFetch<{ ok: boolean; result: UpdateApplyResult; update: UpdateStatus }>('/api/console/update/apply', { method: 'POST' })
    updateInfo.value = res.update
    updatePollMsg.value = res.result.message || '更新已安装，正在重启…'
    updateRestarting.value = true
    updateApplying.value = false
    if (!desktopMode) void pollServerUpgrade(target)
  } catch (e: any) {
    updateApplying.value = false
    updatePollMsg.value = ''
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '升级失败', true)
  }
}

async function pollServerUpgrade(target: string) {
  const deadline = Date.now() + 60000
  while (Date.now() < deadline) {
    await new Promise((r) => window.setTimeout(r, 1500))
    try {
      const res = await apiFetch<{ ok: boolean; version?: string }>('/api/v1/health')
      if (res?.ok && (!target || !res.version || res.version === target)) {
        updatePollMsg.value = `已升级到 v${res.version || target}，正在刷新页面…`
        window.setTimeout(() => window.location.reload(), 900)
        return
      }
    } catch {
      // 服务/容器重启期间连接短暂中断属于正常现象。
    }
  }
  updateRestarting.value = false
  updatePollMsg.value = '等待服务重启超时：请确认 Docker 容器设置了自动重启，或手动重启服务后刷新页面。'
}

async function copyUpgradeHint() {
  const ok = await copyText(updateInfo.value?.upgrade_hint || '')
  showToast(ok ? '升级说明已复制' : '复制失败，请手动选择文本', !ok)
}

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
      '开启后本服务会同时监听所有 IPv6 地址（包括公网 IPv6），局域网和公网 IPv6 设备都可能直接访问本服务端口，存在服务暴露风险。\n\n建议先启用管理密码并确认了解相关风险，仍要开启吗？'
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

async function toggleAdminPassword(e: Event) {
  const el = e.target as HTMLInputElement
  if (!settings.value || savingPassword.value) {
    el.checked = !!settings.value?.admin_password_enabled
    return
  }
  const target = el.checked
  if (!target && !window.confirm('关闭后，局域网内任何设备无需登录即可访问控制台、查看完整 API 密钥并修改设置。确定关闭管理密码吗？')) {
    el.checked = true
    return
  }
  savingPassword.value = true
  try {
    const res = await apiFetch<{ ok: boolean; admin_password_enabled: boolean; desktop_token?: string }>(
      '/api/console/admin-password',
      { method: 'PATCH', body: JSON.stringify({ enabled: target }) }
    )
    if (res.desktop_token) setDesktopToken(res.desktop_token)
    if (settings.value) settings.value.admin_password_enabled = !!res.admin_password_enabled
    el.checked = !!res.admin_password_enabled
    if (res.admin_password_enabled) {
      emit('password-changed', true)
      showToast('管理密码已启用，默认密码 123456，请及时修改')
    } else {
      clearDesktopToken()
      emit('password-changed', false)
      showToast('已关闭管理密码，当前免密访问')
    }
  } catch (e: any) {
    el.checked = !!settings.value?.admin_password_enabled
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
  if (passwordForced && (pw.length < 8 || !/[A-Za-z]/.test(pw) || !/\d/.test(pw))) {
    showToast('管理密码至少 8 位，需同时包含字母和数字', true)
    return
  }
  if (!passwordForced && pw.length < 4) {
    showToast('管理密码至少需要 4 位字符', true)
    return
  }
  if (pw !== confirmPassword.value.trim()) {
    showToast('两次输入的密码不一致', true)
    return
  }
  applyAdminPassword(pw)
}

onMounted(() => {
  void loadSettings()
  if (!fixedEdition) {
    void loadSourcesConfig()
    void loadUpdateStatus()
  }
})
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

    <section v-if="settings && !fixedEdition" class="glass-card rounded-2xl p-3.5 sm:p-4 space-y-3">
      <div class="flex flex-col lg:flex-row lg:items-center justify-between gap-3">
        <div class="flex items-start gap-3">
          <div class="h-10 w-10 rounded-2xl flex items-center justify-center shrink-0 bg-indigo-500/15 text-indigo-600 dark:text-indigo-300">
            <Layers class="h-5 w-5" />
          </div>
          <div>
            <h3 class="font-bold text-base flex items-center gap-2 flex-wrap">
              <span>搜索源与优先级</span>
              <span
                v-if="catalogStatus"
                class="text-[11px] px-2 py-0.5 rounded-full border font-medium"
                :class="catalogStatus.source === 'cloud' ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300 border-emerald-500/20' : 'bg-slate-500/10 text-slate-500 border-slate-500/20'"
              >
                {{ catalogStatus.source === 'cloud' ? '云端配置' : '内置默认' }}
              </span>
            </h3>
            <p class="text-xs text-slate-500 dark:text-slate-400 mt-0.5 leading-relaxed">
              云端仓库 <code class="font-mono">catalog/sources.json</code> 记录搜索源地址与等级。应用首次打开及每天首次打开自动检测云端配置（多镜像节点竞速），无法联网或 JSON 无效时自动使用内置默认，避免出错。
            </p>
          </div>
        </div>
        <div class="flex items-center gap-2 shrink-0">
          <button @click="syncCatalog" :disabled="catalogSyncing || catalogLoading" class="btn-secondary text-xs">
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': catalogSyncing }" />
            <span>{{ catalogSyncing ? '检测中…' : '立即检测云端配置' }}</span>
          </button>
          <button @click="resetSources" :disabled="catalogSyncing || !!savingSourceId" class="btn-secondary text-xs" title="清除手动修改，恢复云端/默认等级与启用状态">
            <RotateCcw class="h-3.5 w-3.5" />
            <span>恢复默认</span>
          </button>
        </div>
      </div>

      <div v-if="catalogStatus" class="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-slate-500 dark:text-slate-400">
        <span>配置版本 <b class="text-slate-700 dark:text-slate-200">#{{ catalogStatus.version }}</b></span>
        <span v-if="catalogStatus.updated_at">更新于 {{ catalogStatus.updated_at }}</span>
        <span>已启用 <b class="text-indigo-600 dark:text-indigo-300">{{ catalogStatus.enabled_count }}</b> / {{ catalogStatus.source_count }} 个源</span>
        <span v-if="catalogStatus.checked_at">上次检测 {{ catalogStatus.checked_at.replace('T', ' ').slice(0, 19) }}</span>
        <span v-if="catalogStatus.mirror_nodes?.length">镜像节点 {{ catalogStatus.mirror_nodes.length }} 个</span>
      </div>
      <div v-if="catalogStatus?.error" class="rounded-xl border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-xs text-amber-700 dark:text-amber-300 leading-relaxed">
        云端检测失败，已自动使用内置默认配置：{{ catalogStatus.error }}
      </div>
      <div class="rounded-xl bg-indigo-500/5 border border-indigo-500/15 px-3 py-2 text-[11px] text-slate-500 dark:text-slate-400 leading-relaxed">
        等级数字越小优先级越高：<b class="text-slate-700 dark:text-slate-200">一级</b>搜索结果始终排在<b class="text-slate-700 dark:text-slate-200">二级</b>之前，同等级时 99盘 优先。初始仅 99盘（99pan.cn）为一级，其余为二级；可随时在下方下拉框修改等级或开关，立即生效并记为手动配置（「恢复默认」可清除手动覆盖）。
      </div>

      <div v-if="sourceItems.length" class="rounded-2xl border border-slate-200/60 dark:border-slate-800/60 divide-y divide-slate-200/60 dark:divide-slate-800/60 overflow-hidden">
        <div
          v-for="item in sourceItems"
          :key="item.id"
          class="flex flex-col sm:flex-row sm:items-center gap-2 sm:gap-3 px-3 py-2.5 bg-slate-500/[0.02] dark:bg-slate-800/20"
        >
          <label class="flex items-center gap-2.5 flex-1 min-w-0 cursor-pointer">
            <input
              type="checkbox"
              :checked="item.enabled"
              @change="onToggleSource(item, $event)"
              :disabled="savingSourceId === item.id"
              class="w-4 h-4 rounded shrink-0"
            />
            <span
              class="shrink-0 inline-flex items-center rounded-md px-1.5 py-0.5 text-[10px] font-semibold"
              :class="item.level === 1 ? 'bg-indigo-500/15 text-indigo-600 dark:text-indigo-300' : 'bg-slate-500/10 text-slate-500 dark:text-slate-400'"
            >
              {{ item.level === 1 ? '一级' : item.level === 2 ? '二级' : item.level + '级' }}
            </span>
            <div class="min-w-0">
              <div class="text-sm font-medium truncate flex items-center gap-1.5">
                <span :class="item.enabled ? '' : 'text-slate-400 line-through'">{{ item.name }}</span>
                <span v-if="item.overridden" class="text-[10px] px-1.5 rounded-full bg-amber-500/10 text-amber-600 dark:text-amber-300 shrink-0">已手动</span>
              </div>
              <div class="text-[11px] text-slate-400 dark:text-slate-500 truncate font-mono">{{ item.base_url }}</div>
              <div v-if="item.note" class="text-[11px] text-slate-400 dark:text-slate-500 truncate">{{ item.note }}</div>
            </div>
          </label>
          <div class="flex items-center gap-2 shrink-0 pl-6 sm:pl-0">
            <select
              :value="item.level"
              @change="onLevelSelect(item, $event)"
              :disabled="savingSourceId === item.id || !!savingSourceId"
              class="h-8 rounded-lg border border-slate-200/80 dark:border-slate-700/80 bg-white dark:bg-slate-900 px-2 text-xs text-slate-700 dark:text-slate-200 outline-none focus:border-indigo-500"
              aria-label="搜索源等级"
            >
              <option v-for="lv in levelOptions" :key="lv" :value="lv">{{ levelLabel(lv) }}</option>
            </select>
          </div>
        </div>
      </div>
      <p v-else-if="catalogLoading" class="text-xs text-slate-400">正在加载搜索源配置…</p>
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
                  关闭时仅监听 IPv4。开启后会同时监听本机所有 IPv6 地址（包括公网 IPv6），局域网和公网 IPv6 设备都可能直接访问本服务端口，存在服务暴露风险。建议先启用管理密码，并确认路由器与防火墙策略后再开启。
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
              <span>管理密码（{{ settings.admin_password_enabled ? (passwordForced ? '飞牛端强制启用' : '已启用') : '未启用' }}）</span>
              <span
                class="text-[11px] px-2 py-0.5 rounded-full border font-medium"
                :class="settings.admin_password_enabled ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300 border-emerald-500/20' : 'bg-amber-500/10 text-amber-700 dark:text-amber-300 border-amber-500/20'"
              >
                {{ settings.admin_password_enabled ? '访问保护已开启' : '当前免密访问' }}
              </span>
            </h3>
            <p v-if="settings.admin_password_enabled" class="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              未登录无法查看完整 API 密钥，也不能修改设置、订阅与收藏。管理密码只保护本控制台，不影响打开应用和搜索，也不影响对外 API 的密钥校验。
            </p>
            <p v-else class="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              当前无需登录即可访问控制台、查看完整 API 密钥并修改设置。可在此开启管理密码加强局域网访问保护，之后也能随时关闭。
            </p>
            <p class="text-[11px] text-slate-400 dark:text-slate-500 mt-0.5">
              <template v-if="passwordForced">飞牛端默认启用管理密码保护；初始管理密码为 123456，登录后可在下方修改为自己的密码（至少 8 位，包含字母和数字）。</template>
              <template v-else>开启时若未设置新密码，默认密码为 123456；开启后可在下方重新设置。密码仅保存在本机数据库中（哈希存储）。</template>
            </p>
          </div>
        </div>
        <label class="flex items-center gap-2.5 text-sm cursor-pointer shrink-0">
          <span class="text-xs text-slate-500 dark:text-slate-400">{{ savingPassword ? '处理中...' : (passwordForced ? '强制保护' : '启用管理密码') }}</span>
          <input
            type="checkbox"
            :checked="settings.admin_password_enabled"
            @change="toggleAdminPassword"
            :disabled="savingPassword || passwordForced"
            class="w-4 h-4 rounded shrink-0"
          />
        </label>
      </div>

      <form v-if="settings.admin_password_enabled" @submit.prevent="submitSetPassword" class="flex flex-col sm:flex-row gap-2.5 sm:items-end">
        <div class="flex-1 relative">
          <label class="block text-xs text-slate-500 mb-1">修改管理密码</label>
          <input
            v-model="newPassword"
            :type="showPassword ? 'text' : 'password'"
            autocomplete="new-password"
            :placeholder="passwordForced ? '至少 8 位，包含字母和数字' : '至少 4 位字符'"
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

    <section v-if="settings && updateInfo && !fixedEdition" class="glass-card rounded-2xl p-3.5 sm:p-4 space-y-3">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div class="flex items-start gap-3">
          <div class="h-10 w-10 rounded-2xl flex items-center justify-center shrink-0 bg-cyan-500/15 text-cyan-600 dark:text-cyan-300">
            <Download class="h-5 w-5" />
          </div>
          <div>
            <h3 class="font-bold text-base flex items-center gap-2 flex-wrap">
              <span>版本更新</span>
              <span class="text-[11px] px-2 py-0.5 rounded-full border font-medium bg-slate-500/10 text-slate-600 dark:text-slate-300 border-slate-500/20">
                v{{ updateInfo.current_version }}
              </span>
              <span
                v-if="updateInfo.supported && updateInfo.has_update"
                class="text-[11px] px-2 py-0.5 rounded-full border font-medium bg-emerald-500/10 text-emerald-700 dark:text-emerald-300 border-emerald-500/20"
              >
                发现新版本 v{{ updateInfo.latest_version }}
              </span>
            </h3>
            <p class="text-xs text-slate-500 dark:text-slate-400 mt-0.5 leading-relaxed">
              通过 GitHub Releases 的多镜像节点测速后选择最快节点下载安装包，并校验文件大小与 SHA256；应用每天首次打开自动检测一次。飞牛端由应用中心统一更新。
            </p>
          </div>
        </div>
        <div class="flex items-center gap-2 shrink-0 flex-wrap">
          <button
            v-if="updateInfo.supported"
            @click="checkUpdate"
            :disabled="updateChecking || updateApplying || updateRestarting"
            class="btn-secondary text-xs"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': updateChecking }" />
            <span>{{ updateChecking ? '检测中…' : '检查更新' }}</span>
          </button>
          <button
            v-if="updateInfo.supported && updateInfo.has_update && updateInfo.auto_update"
            @click="applyUpdate"
            :disabled="updateApplying || updateRestarting || updateChecking"
            class="btn-primary text-xs"
          >
            <RefreshCw v-if="updateApplying || updateRestarting" class="h-3.5 w-3.5 animate-spin" />
            <Download v-else class="h-3.5 w-3.5" />
            <span>{{ updateApplying ? '正在升级…' : updateRestarting ? '正在重启…' : '立即升级' }}</span>
          </button>
          <button
            v-if="updateInfo.supported && updateInfo.has_update && !updateInfo.auto_update && updateInfo.release_url"
            @click="openExternalURL(updateInfo.release_url)"
            class="btn-primary text-xs"
          >
            <Download class="h-3.5 w-3.5" />
            <span>打开下载页</span>
          </button>
        </div>
      </div>

      <div v-if="!updateInfo.supported" class="rounded-xl border border-slate-200/70 dark:border-slate-800/70 bg-slate-500/5 px-3 py-2.5 text-xs text-slate-500 dark:text-slate-400 leading-relaxed">
        飞牛（fnOS）端由应用中心统一检测与更新，不提供应用内更新升级。当前版本 v{{ updateInfo.current_version }}。
      </div>
      <template v-else>
        <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-slate-500 dark:text-slate-400">
          <span v-if="updateInfo.checked_at">上次检测 {{ updateInfo.checked_at.replace('T', ' ').slice(0, 19) }}</span>
          <span v-else>尚未检测更新</span>
          <span v-if="updateInfo.latest_version">最新版本 <b class="text-slate-700 dark:text-slate-200">v{{ updateInfo.latest_version }}</b></span>
          <span v-if="updateInfo.asset_name">安装包 {{ updateInfo.asset_name }}</span>
          <span v-if="updateInfo.asset_size">({{ (updateInfo.asset_size / 1024 / 1024).toFixed(1) }} MB)</span>
        </div>
        <div v-if="updateInfo.error" class="rounded-xl border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-xs text-amber-700 dark:text-amber-300 leading-relaxed">
          {{ updateInfo.error }}
        </div>
        <div
          v-if="updateInfo.has_update && !updateInfo.auto_update && updateInfo.upgrade_hint"
          class="rounded-xl border border-amber-500/30 bg-amber-500/5 px-3 py-2.5 space-y-2"
        >
          <div class="text-xs text-amber-800 dark:text-amber-200 leading-relaxed whitespace-pre-wrap">{{ updateInfo.upgrade_hint }}</div>
          <button @click="copyUpgradeHint" class="btn-secondary text-[11px] py-1 px-2.5">
            <Copy class="h-3 w-3" />
            <span>复制升级说明</span>
          </button>
        </div>
        <div v-if="updatePollMsg" class="rounded-xl border border-indigo-500/25 bg-indigo-500/5 px-3 py-2.5 text-xs text-indigo-700 dark:text-indigo-300 flex items-start gap-2 leading-relaxed">
          <RefreshCw v-if="updateApplying || updateRestarting" class="h-3.5 w-3.5 mt-0.5 animate-spin shrink-0" />
          <CheckCircle2 v-else class="h-3.5 w-3.5 mt-0.5 shrink-0" />
          <span>{{ updatePollMsg }}（升级期间请勿关闭页面或断电）</span>
        </div>
        <details v-if="updateInfo.has_update && updateInfo.notes" class="rounded-xl border border-slate-200/60 dark:border-slate-800/60 bg-slate-500/[0.02] px-3 py-2">
          <summary class="text-xs font-medium text-slate-600 dark:text-slate-300 cursor-pointer">查看 v{{ updateInfo.latest_version }} 更新说明</summary>
          <div class="mt-2 max-h-60 overflow-y-auto whitespace-pre-wrap text-[11px] leading-relaxed text-slate-500 dark:text-slate-400">{{ updateInfo.notes }}</div>
        </details>
      </template>
    </section>

    <section class="glass-card rounded-2xl p-3.5 sm:p-4 space-y-3">
      <div class="flex items-start gap-3">
        <div class="h-10 w-10 rounded-2xl flex items-center justify-center shrink-0 bg-indigo-500/15 text-indigo-600 dark:text-indigo-300">
          <Globe class="h-5 w-5" />
        </div>
        <div class="min-w-0 flex-1 space-y-2">
          <div class="flex items-center gap-2 flex-wrap">
            <h3 class="font-bold text-base">关于项目</h3>
            <span class="text-[11px] px-2 py-0.5 rounded-full border font-medium bg-indigo-500/10 text-indigo-700 dark:text-indigo-300 border-indigo-500/20">
              开源 · 多端支持
            </span>
          </div>
          <p class="text-xs text-slate-500 dark:text-slate-400 leading-relaxed">
            起点聚合网盘搜索是一个多平台聚合网盘搜索工具。同一项目还提供 Windows、macOS、Linux 和 Android 客户端，可在 GitHub 项目主页查看介绍与各端下载。
          </p>
          <div class="flex flex-wrap items-center gap-2">
            <button
              type="button"
              @click="openExternalURL('https://github.com/kaixin88/qidianpansou')"
              class="btn-secondary text-xs"
            >
              <span>GitHub 项目主页</span>
              <ExternalLink class="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              @click="openExternalURL('https://github.com/kaixin88/qidianpansou/releases')"
              class="btn-secondary text-xs"
            >
              <span>查看其他平台客户端</span>
              <ExternalLink class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
      </div>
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
