<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import {
  Bot,
  Copy,
  RefreshCw,
  CheckCircle2,
  AlertTriangle,
  Sparkles,
  Terminal,
  Braces,
  Plug,
  Power,
  ShieldCheck,
  Wand2,
  ListChecks,
  ArrowRight,
} from 'lucide-vue-next'
import { apiFetch, copyText, AuthRequiredError } from '../api'
import type { APIKeyRecord } from '../types'

const emit = defineEmits<{
  (e: 'auth-required'): void
}>()

const loading = ref(false)
const savingToggle = ref(false)
const testing = ref(false)
const aiEnabled = ref(false)
const baseUrl = ref('')
const keys = ref<APIKeyRecord[]>([])
const activeKeyId = ref('')
const activeClient = ref<'generic' | 'claude-code' | 'mcp-remote'>('generic')
const testOk = ref<boolean | null>(null)
const testMessage = ref('')
const toast = ref('')
const toastError = ref(false)

function showToast(msg: string, isErr = false) {
  toast.value = msg
  toastError.value = isErr
  window.setTimeout(() => {
    if (toast.value === msg) toast.value = ''
  }, 2600)
}

const effectiveBaseUrl = computed(() => (baseUrl.value || window.location.origin).replace(/\/$/, ''))
const mcpUrl = computed(() => `${effectiveBaseUrl.value}/mcp`)

const activeKey = computed(() => {
  if (!keys.value.length) return null
  return keys.value.find((k) => k.id === activeKeyId.value) || keys.value[0]
})

const fullKey = computed(() => activeKey.value?.key || '<YOUR_API_KEY>')
const hasKey = computed(() => !!activeKey.value?.key)

async function loadToggle() {
  try {
    const res = await apiFetch<{ ok: boolean; ai_enabled: boolean }>('/api/console/ai-toggle')
    aiEnabled.value = !!res.ai_enabled
  } catch (e: any) {
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '加载 AI 调用状态失败', true)
  }
}

async function loadKeys() {
  try {
    const res = await apiFetch<{ ok: boolean; base_url: string; keys: APIKeyRecord[] }>('/api/console/api-keys')
    baseUrl.value = res.base_url || ''
    keys.value = res.keys || []
    if (!activeKeyId.value && keys.value.length) {
      activeKeyId.value = keys.value[0].id
    } else if (activeKeyId.value && !keys.value.some((k) => k.id === activeKeyId.value)) {
      activeKeyId.value = keys.value[0]?.id || ''
    }
  } catch (e: any) {
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '加载 API 密钥失败', true)
  }
}

async function reloadAll() {
  loading.value = true
  try {
    await Promise.all([loadToggle(), loadKeys()])
  } finally {
    loading.value = false
  }
}

async function toggleAI() {
  if (savingToggle.value) return
  const target = !aiEnabled.value
  savingToggle.value = true
  try {
    const res = await apiFetch<{ ok: boolean; ai_enabled: boolean }>('/api/console/ai-toggle', {
      method: 'POST',
      body: JSON.stringify({ enabled: target }),
    })
    aiEnabled.value = !!res.ai_enabled
    testOk.value = null
    testMessage.value = ''
    showToast(aiEnabled.value ? 'AI 调用已开启，可以连接 MCP 了' : 'AI 调用已关闭')
  } catch (e: any) {
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '切换失败', true)
  } finally {
    savingToggle.value = false
  }
}

async function copy(value: string, label = '已复制') {
  const ok = await copyText(value)
  showToast(ok ? label : '复制失败，请手动选择复制', !ok)
}

const aiPrompt = computed(() => {
  const base = effectiveBaseUrl.value
  const key = fullKey.value
  return `你现在连接了「聚合网盘搜索」的 MCP 服务（地址：${base}/mcp，请求头 X-API-Key: ${key}）。

请严格按以下方法调用，并对结果做检验优选：
1. 搜索资源：调用 search_resources，参数 q 填资源关键词；platform 可选填写平台（如 quark/baidu/aliyun/uc/123/115/tianyi/xunlei/139/pikpak/magnet），only_valid 默认 true，page_size 按需填写（默认 10）。一次搜索会聚合多个来源并自动去重。
2. 检验优选：不要直接照抄原始搜索结果。先用 verify_links 批量复核候选链接当前是否有效；必要时调用 get_item 获取资源详情、提取码和全部平台链接。只推荐复核后仍有效的链接，不推荐已失效或无法确认的结果。
3. 优选规则：优先推荐 有效、带提取码可直接打开、标题与需求最匹配、平台较完整、更新时间较新的结果；同一资源有多个平台时，给出最推荐的 1-3 个并说明理由；剔除重复、无关、纯广告和失效项。
4. 输出格式：按「标题 / 平台 / 有效性 / 提取码 / 分享链接 / 推荐理由」逐条列出，简洁清晰；不要编造链接、提取码或检测结果。
5. 其他可用工具：list_sources 查看数据源状态；list_subscriptions 查看收藏与更新；add_link_subscription 添加长期关注的分享地址并检测。

现在请先调用 search_resources 搜索：「（在这里替换成你想找的资源）」，然后完成链接检验与优选推荐。`
})

const clientTabs = [
  { id: 'generic' as const, label: '通用 Streamable HTTP', icon: Braces, filename: 'mcp.json' },
  { id: 'claude-code' as const, label: 'Claude Code', icon: Terminal, filename: 'bash' },
  { id: 'mcp-remote' as const, label: 'Claude Desktop（stdio）', icon: Plug, filename: 'mcp.json' },
]

const clientSnippets = computed(() => {
  const base = effectiveBaseUrl.value
  const key = fullKey.value
  return {
    generic: JSON.stringify(
      {
        mcpServers: {
          'juhe-pan-search': {
            type: 'streamableHttp',
            url: `${base}/mcp`,
            headers: {
              'X-API-Key': key,
            },
          },
        },
      },
      null,
      2
    ),
    'claude-code': `# 方式一：命令行直接添加（推荐）
claude mcp add --transport http juhe-pan-search "${base}/mcp" \\
  --header "X-API-Key: ${key}"

# 添加后在 Claude Code 里输入 /mcp 查看连接状态；
# 也可以把下面的提示词直接发给它开始搜索。
# 方式二：写入项目根目录 .mcp.json
${JSON.stringify(
  {
    mcpServers: {
      'juhe-pan-search': {
        type: 'http',
        url: `${base}/mcp`,
        headers: {
          'X-API-Key': key,
        },
      },
    },
  },
  null,
  2
)}`,
    'mcp-remote': JSON.stringify(
      {
        mcpServers: {
          'juhe-pan-search': {
            command: 'npx',
            args: [
              '-y',
              'mcp-remote',
              `${base}/mcp`,
              '--header',
              `X-API-Key: ${key}`,
            ],
          },
        },
      },
      null,
      2
    ),
  }
})

const activeSnippet = computed(() => clientSnippets.value[activeClient.value])
const activeClientMeta = computed(() => clientTabs.find((t) => t.id === activeClient.value) || clientTabs[0])
const activeSnippetName = computed(() => {
  if (activeClient.value === 'generic') return 'mcp.json'
  return activeClientMeta.value.filename
})

const tools = [
  {
    name: 'search_resources',
    title: '聚合搜索',
    desc: '多平台聚合搜索网盘资源，自动去重并检测链接有效性。',
    args: 'q 关键词 · platform 平台 · only_valid · page_size',
    icon: Sparkles,
  },
  {
    name: 'verify_links',
    title: '链接复核',
    desc: '批量检测网盘分享链接是否有效，零 Cookie 匿名检测。',
    args: 'urls 链接数组',
    icon: ShieldCheck,
  },
  {
    name: 'get_item',
    title: '资源详情',
    desc: '按资源 ID 获取完整标题、更新时间、提取码与全部平台链接。',
    args: 'id 资源 ID',
    icon: ListChecks,
  },
  {
    name: 'list_sources',
    title: '来源状态',
    desc: '查看当前已配置的资源来源、启用状态与运行情况。',
    args: '无需参数',
    icon: Plug,
  },
  {
    name: 'list_subscriptions',
    title: '查看收藏',
    desc: '查看常用分享地址收藏、链接状态与更新提示。',
    args: '无需参数',
    icon: ListChecks,
  },
  {
    name: 'add_link_subscription',
    title: '添加收藏',
    desc: '添加一条分享地址收藏，并立即检测链接是否有效。',
    args: 'url 分享地址 · title 可选标题',
    icon: ArrowRight,
  },
]

function selectKey(id: string) {
  activeKeyId.value = id
  testOk.value = null
  testMessage.value = ''
}

async function testConnection() {
  if (!aiEnabled.value) {
    showToast('请先开启 AI 调用', true)
    return
  }
  if (!hasKey.value) {
    showToast('请先在「API 与密钥」中创建密钥', true)
    return
  }
  testing.value = true
  testOk.value = null
  testMessage.value = ''
  try {
    const res = await fetch(mcpUrl.value, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Accept: 'application/json, text/event-stream',
        'X-API-Key': activeKey.value!.key,
      },
      body: JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/list' }),
    })
    const text = await res.text()
    let data: any = null
    try {
      data = JSON.parse(text)
    } catch {
      const line = text
        .split(/\r?\n/)
        .find((l) => l.trim().startsWith('data:'))
      if (line) {
        try {
          data = JSON.parse(line.trim().slice(5).trim())
        } catch {
          // ignore
        }
      }
    }
    if (!res.ok) {
      if (data?.ai_disabled) aiEnabled.value = false
      testOk.value = false
      testMessage.value = data?.error || `连接失败（HTTP ${res.status}）`
      return
    }
    if (data?.error) {
      testOk.value = false
      testMessage.value = data.error.message || JSON.stringify(data.error)
      return
    }
    const count = Array.isArray(data?.result?.tools) ? data.result.tools.length : 0
    testOk.value = true
    testMessage.value = count > 0 ? `MCP 连接正常 · ${count} 个工具可用，可以复制下方提示词交给 AI 了` : 'MCP 连接正常'
  } catch (e: any) {
    testOk.value = false
    testMessage.value = e?.message || '连接失败：请确认服务正在运行，且地址与密钥正确'
  } finally {
    testing.value = false
  }
}

onMounted(reloadAll)
</script>

<template>
  <div class="space-y-5">
    <!-- Header Banner -->
    <section class="glass-card rounded-2xl p-3.5 sm:p-4 relative overflow-hidden">
      <div
        class="pointer-events-none absolute -right-16 -top-16 h-56 w-56 rounded-full bg-gradient-to-br from-indigo-500/25 to-cyan-400/10 blur-2xl"
      ></div>
      <div class="relative flex flex-col md:flex-row md:items-center justify-between gap-4">
        <div class="space-y-1.5">
          <div class="inline-flex items-center gap-1.5 text-xs font-semibold text-indigo-600 dark:text-indigo-300">
            <Sparkles class="h-3.5 w-3.5" />
            <span>AI 助手 · MCP 直连 · 自动检验优选</span>
          </div>
          <h2 class="text-xl sm:text-2xl font-bold tracking-tight">AI 调用</h2>
          <p class="text-sm text-slate-500 dark:text-slate-400 max-w-3xl leading-relaxed">
            把聚合搜索直接交给 AI 助手：通过 MCP 调用 <code class="px-1.5 py-0.5 rounded bg-slate-500/10 text-xs font-mono">search_resources</code> 搜索资源，再用
            <code class="px-1.5 py-0.5 rounded bg-slate-500/10 text-xs font-mono">verify_links</code> /
            <code class="px-1.5 py-0.5 rounded bg-slate-500/10 text-xs font-mono">get_item</code>
            复核链接有效性与详情，由 AI 自动完成筛选、去重和优选推荐。
          </p>
        </div>
        <button @click="reloadAll" :disabled="loading" class="btn-secondary shrink-0 self-start md:self-auto">
          <RefreshCw class="h-4 w-4" :class="{ 'animate-spin': loading }" />
          <span>刷新</span>
        </button>
      </div>
    </section>

    <!-- Status & Toggle Card -->
    <section
      class="glass-card rounded-2xl p-3.5 sm:p-4 space-y-4 border"
      :class="aiEnabled ? 'border-emerald-500/30 dark:border-emerald-400/20' : 'border-amber-500/35 dark:border-amber-400/25'"
    >
      <div class="flex flex-col lg:flex-row lg:items-center justify-between gap-4">
        <div class="flex items-start gap-3 min-w-0">
          <div
            class="h-11 w-11 rounded-2xl flex items-center justify-center shrink-0"
            :class="aiEnabled ? 'bg-emerald-500/15 text-emerald-600 dark:text-emerald-300' : 'bg-amber-500/15 text-amber-600 dark:text-amber-300'"
          >
            <Bot class="h-5 w-5" />
          </div>
          <div class="min-w-0 space-y-1">
            <div class="flex items-center gap-2 flex-wrap">
              <h3 class="font-bold text-base">AI 调用（MCP 服务）</h3>
              <span
                class="text-[11px] px-2 py-0.5 rounded-full border font-medium inline-flex items-center gap-1"
                :class="aiEnabled ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300 border-emerald-500/25' : 'bg-amber-500/10 text-amber-700 dark:text-amber-300 border-amber-500/25'"
              >
                <span class="h-1.5 w-1.5 rounded-full" :class="aiEnabled ? 'bg-emerald-500' : 'bg-amber-500'"></span>
                {{ aiEnabled ? '已开启' : '默认关闭' }}
              </span>
            </div>
            <p class="text-xs text-slate-500 dark:text-slate-400 leading-relaxed">
              <template v-if="aiEnabled">
                MCP 服务已就绪，AI 助手可以携带 API 密钥调用 <code class="font-mono">/mcp</code>。REST 接口 <code class="font-mono">/api/v1</code> 始终独立校验密钥。
              </template>
              <template v-else>
                当前未开启，AI 连接 <code class="font-mono">/mcp</code> 会收到 403。开启后即可在下方复制客户端配置与提示词；此开关只控制 MCP，不影响 REST 接口。
              </template>
            </p>
            <div class="flex items-center gap-2 flex-wrap text-[11px] text-slate-500 dark:text-slate-400 pt-0.5">
              <span>MCP 地址：</span>
              <code class="font-mono px-1.5 py-0.5 rounded bg-slate-500/10 text-slate-700 dark:text-slate-200 break-all">{{ mcpUrl }}</code>
              <button @click="copy(mcpUrl, '已复制 MCP 地址')" class="text-indigo-600 dark:text-indigo-300 hover:underline inline-flex items-center gap-1">
                <Copy class="h-3 w-3" />复制
              </button>
            </div>
          </div>
        </div>

        <div class="flex items-center gap-2.5 shrink-0">
          <button
            @click="toggleAI"
            :disabled="savingToggle"
            :class="aiEnabled ? 'btn-secondary' : 'btn-primary'"
          >
            <RefreshCw v-if="savingToggle" class="h-4 w-4 animate-spin" />
            <Power v-else class="h-4 w-4" />
            <span>{{ savingToggle ? '处理中...' : (aiEnabled ? '关闭 AI 调用' : '开启 AI 调用') }}</span>
          </button>
        </div>
      </div>

      <!-- Key selector & connection test -->
      <div class="rounded-2xl bg-slate-500/5 dark:bg-slate-800/40 border border-slate-200/60 dark:border-slate-800/60 p-3.5 flex flex-col lg:flex-row lg:items-center justify-between gap-3">
        <div class="flex flex-col sm:flex-row sm:items-center gap-2.5 min-w-0">
          <span class="text-xs font-semibold text-slate-700 dark:text-slate-200 shrink-0">调用使用的 API 密钥</span>
          <select
            v-if="keys.length"
            :value="activeKeyId"
            @change="selectKey(($event.target as HTMLSelectElement).value)"
            class="input-base py-1.5 text-xs sm:text-sm sm:max-w-xs"
          >
            <option v-for="k in keys" :key="k.id" :value="k.id">
              {{ k.name }} · {{ k.key_masked }}
            </option>
          </select>
          <span v-else class="text-xs text-amber-600 dark:text-amber-300">
            暂无 API 密钥，请先到「API 与密钥」创建
          </span>
        </div>
        <div class="flex flex-col sm:flex-row sm:items-center gap-2.5">
          <div v-if="testMessage" class="text-xs flex items-start gap-1.5 order-2 sm:order-1 sm:max-w-md" :class="testOk ? 'text-emerald-600 dark:text-emerald-300' : 'text-rose-500 dark:text-rose-400'">
            <CheckCircle2 v-if="testOk" class="h-3.5 w-3.5 shrink-0 mt-0.5" />
            <AlertTriangle v-else class="h-3.5 w-3.5 shrink-0 mt-0.5" />
            <span>{{ testMessage }}</span>
          </div>
          <button
            @click="testConnection"
            :disabled="testing || !aiEnabled || !hasKey"
            class="btn-secondary shrink-0 text-xs py-2 order-1 sm:order-2"
            :title="!aiEnabled ? '请先开启 AI 调用' : (!hasKey ? '请先创建 API 密钥' : '发送 tools/list 验证 MCP 连接')"
          >
            <RefreshCw v-if="testing" class="h-3.5 w-3.5 animate-spin" />
            <Plug v-else class="h-3.5 w-3.5" />
            <span>{{ testing ? '测试中...' : '测试 MCP 连接' }}</span>
          </button>
        </div>
      </div>
    </section>

    <!-- How it works -->
    <section class="grid grid-cols-1 md:grid-cols-3 gap-3">
      <div class="glass-card rounded-2xl p-4 flex items-start gap-3">
        <div class="h-8 w-8 rounded-xl bg-indigo-500/15 text-indigo-600 dark:text-indigo-300 flex items-center justify-center shrink-0 text-xs font-bold">1</div>
        <div>
          <div class="font-semibold text-sm">开启 AI 调用</div>
          <p class="text-xs text-slate-500 dark:text-slate-400 mt-1 leading-relaxed">点击上方开关（默认关闭），让 <code class="font-mono">/mcp</code> 接受带密钥的 MCP 请求。</p>
        </div>
      </div>
      <div class="glass-card rounded-2xl p-4 flex items-start gap-3">
        <div class="h-8 w-8 rounded-xl bg-indigo-500/15 text-indigo-600 dark:text-indigo-300 flex items-center justify-center shrink-0 text-xs font-bold">2</div>
        <div>
          <div class="font-semibold text-sm">配置 AI 客户端</div>
          <p class="text-xs text-slate-500 dark:text-slate-400 mt-1 leading-relaxed">按下方对应客户端复制 MCP 配置（地址 + X-API-Key），重启或刷新客户端。</p>
        </div>
      </div>
      <div class="glass-card rounded-2xl p-4 flex items-start gap-3">
        <div class="h-8 w-8 rounded-xl bg-indigo-500/15 text-indigo-600 dark:text-indigo-300 flex items-center justify-center shrink-0 text-xs font-bold">3</div>
        <div>
          <div class="font-semibold text-sm">把提示词发给 AI</div>
          <p class="text-xs text-slate-500 dark:text-slate-400 mt-1 leading-relaxed">复制「AI 调用说明与提示词」，AI 会搜索后用 verify_links / get_item 检验并优选。</p>
        </div>
      </div>
    </section>

    <!-- Prompt Card -->
    <section class="glass-card rounded-2xl p-3.5 sm:p-4 space-y-3">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div class="flex items-center gap-2.5">
          <div class="h-9 w-9 rounded-xl bg-violet-500/15 text-violet-600 dark:text-violet-300 flex items-center justify-center">
            <Wand2 class="h-4 w-4" />
          </div>
          <div>
            <h3 class="font-bold text-base">AI 调用说明与提示词</h3>
            <p class="text-xs text-slate-500 dark:text-slate-400 mt-0.5 flex items-center gap-1.5">
              <ArrowRight class="h-3.5 w-3.5" />
              <span>复制后直接发给已配置 MCP 的 AI 助手，即可调用搜索结果并检验优选。</span>
            </p>
          </div>
        </div>
        <button @click="copy(aiPrompt, '已复制 AI 调用说明与提示词')" class="btn-primary shrink-0">
          <Copy class="h-4 w-4" />
          <span>复制 AI 调用说明</span>
        </button>
      </div>

      <div v-if="!aiEnabled" class="rounded-xl border border-amber-500/30 bg-amber-500/5 px-3 py-2 text-xs text-amber-700 dark:text-amber-300 flex items-start gap-2">
        <AlertTriangle class="h-4 w-4 shrink-0 mt-0.5" />
        <span>AI 调用当前处于关闭状态。请先点击上方「开启 AI 调用」，否则 AI 调用 <code class="font-mono">/mcp</code> 会返回 403「AI 调用功能未开启」。</span>
      </div>

      <div class="relative rounded-2xl bg-slate-950 border border-slate-800 overflow-hidden">
        <div class="flex items-center justify-between px-4 py-2.5 border-b border-slate-800/80 bg-slate-900/60">
          <span class="text-xs font-mono text-slate-400">prompt.txt · 已自动填入当前地址与完整密钥</span>
          <button
            @click="copy(aiPrompt, '已复制 AI 调用说明与提示词')"
            class="inline-flex items-center gap-1.5 text-xs text-slate-300 hover:text-white px-2 py-1 rounded-lg hover:bg-slate-800 transition-colors"
          >
            <Copy class="h-3.5 w-3.5" />
            <span>复制</span>
          </button>
        </div>
        <pre class="p-4 overflow-x-auto max-h-80 text-xs sm:text-[13px] leading-relaxed text-slate-100 font-mono whitespace-pre-wrap break-words"><code>{{ aiPrompt }}</code></pre>
      </div>
      <p class="text-[11px] text-slate-400 dark:text-slate-500">
        提示词包含完整 API 密钥，请只发给你信任的 AI 助手或本地模型；更换密钥后请重新复制。
      </p>
    </section>

    <!-- Client Config -->
    <section class="glass-card rounded-2xl p-3.5 sm:p-4 space-y-3">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div class="flex items-center gap-2.5">
          <div class="h-9 w-9 rounded-xl bg-cyan-500/15 text-cyan-600 dark:text-cyan-300 flex items-center justify-center">
            <Terminal class="h-4 w-4" />
          </div>
          <div>
            <h3 class="font-bold text-base">客户端 MCP 配置</h3>
            <p class="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              Windows 与 macOS 桌面版均提供本地 MCP 地址；其他支持 Streamable HTTP 的客户端也可直接使用。
            </p>
          </div>
        </div>
        <div class="flex items-center gap-1.5 flex-wrap">
          <button
            v-for="tab in clientTabs"
            :key="tab.id"
            @click="activeClient = tab.id"
            class="chip"
            :class="{ 'chip-active': activeClient === tab.id }"
          >
            <component :is="tab.icon" class="h-3.5 w-3.5" />
            <span>{{ tab.label }}</span>
          </button>
        </div>
      </div>

      <div class="relative rounded-2xl bg-slate-950 border border-slate-800 overflow-hidden">
        <div class="flex items-center justify-between px-4 py-2.5 border-b border-slate-800/80 bg-slate-900/60">
          <span class="text-xs font-mono text-slate-400">{{ activeSnippetName }}</span>
          <button
            @click="copy(activeSnippet, '已复制客户端配置')"
            class="inline-flex items-center gap-1.5 text-xs text-slate-300 hover:text-white px-2 py-1 rounded-lg hover:bg-slate-800 transition-colors"
          >
            <Copy class="h-3.5 w-3.5" />
            <span>复制</span>
          </button>
        </div>
        <pre class="p-4 overflow-x-auto text-xs sm:text-[13px] leading-relaxed text-slate-100 font-mono"><code>{{ activeSnippet }}</code></pre>
      </div>
      <div class="grid grid-cols-1 md:grid-cols-2 gap-3 text-xs">
        <div class="rounded-2xl bg-slate-500/5 dark:bg-slate-800/40 border border-slate-200/60 dark:border-slate-800/60 p-3.5 space-y-1">
          <div class="font-semibold text-slate-800 dark:text-slate-100">Windows / macOS 桌面版</div>
          <p class="text-slate-500 dark:text-slate-400 leading-relaxed">
            桌面版启动后默认监听 <code class="font-mono">127.0.0.1:8520</code>（被占用时自动回退随机端口，以本页地址为准），无需开启局域网或公网访问，AI 客户端在本机即可连接。
          </p>
        </div>
        <div class="rounded-2xl bg-slate-500/5 dark:bg-slate-800/40 border border-slate-200/60 dark:border-slate-800/60 p-3.5 space-y-1">
          <div class="font-semibold text-slate-800 dark:text-slate-100">NAS / 服务器版</div>
          <p class="text-slate-500 dark:text-slate-400 leading-relaxed">
            使用浏览器访问 NAS 时的实际地址（上方已自动填入）。AI 客户端需能访问该地址；请妥善保管 API 密钥，勿暴露到公网。</p>
        </div>
      </div>
    </section>

    <!-- Tools list -->
    <section class="glass-card rounded-2xl p-3.5 sm:p-4 space-y-3">
      <div class="flex items-center justify-between gap-3">
        <div>
          <h3 class="font-bold text-base flex items-center gap-2">
            <Braces class="h-4 w-4 text-indigo-500" />
            <span>MCP 工具清单（{{ tools.length }}）</span>
          </h3>
          <p class="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
            AI 助手可按需组合调用；搜索后先检验有效性，再做优选推荐。
          </p>
        </div>
      </div>
      <div class="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-3">
        <div
          v-for="t in tools"
          :key="t.name"
          class="rounded-2xl bg-slate-500/5 dark:bg-slate-800/40 border border-slate-200/60 dark:border-slate-800/60 p-3.5 space-y-1.5"
        >
          <div class="flex items-center gap-2">
            <component :is="t.icon" class="h-4 w-4 text-indigo-500 shrink-0" />
            <code class="font-mono text-xs font-semibold text-slate-800 dark:text-slate-100">{{ t.name }}</code>
            <span class="text-[11px] text-slate-400 ml-auto">{{ t.title }}</span>
          </div>
          <p class="text-xs text-slate-500 dark:text-slate-400 leading-relaxed">{{ t.desc }}</p>
          <div class="text-[11px] font-mono text-slate-400 dark:text-slate-500 break-all">{{ t.args }}</div>
        </div>
      </div>
    </section>

    <div
      v-if="toast"
      class="fixed bottom-20 lg:bottom-6 right-5 z-50 px-4 py-2.5 rounded-2xl shadow-xl text-sm font-medium flex items-center gap-2 card-enter"
      :class="toastError ? 'bg-rose-500 text-white' : 'bg-slate-900 dark:bg-white text-white dark:text-slate-900'"
    >
      <AlertTriangle v-if="toastError" class="h-4 w-4" />
      <CheckCircle2 v-else class="h-4 w-4 text-emerald-400 dark:text-emerald-600" />
      <span>{{ toast }}</span>
    </div>
  </div>
</template>