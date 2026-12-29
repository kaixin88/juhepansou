<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import {
  KeyRound,
  Copy,
  Eye,
  EyeOff,
  Plus,
  RefreshCw,
  Trash2,
  Check,
  Terminal,
  Braces,
  BookOpen,
  ExternalLink,
  ShieldCheck,
  ShieldAlert,
  Sparkles,
  Radio,
  Code2,
} from 'lucide-vue-next'
import { apiFetch, copyText, formatTime, AuthRequiredError } from '../api'
import type { APIKeyRecord } from '../types'

const emit = defineEmits<{
  (e: 'auth-required'): void
}>()

const loading = ref(false)
const baseUrl = ref('')
const keys = ref<APIKeyRecord[]>([])
const revealed = ref<Record<string, boolean>>({})
const toast = ref('')
const newKeyName = ref('')
const creating = ref(false)
const rotatingId = ref('')
const activeSnippet = ref<'curl' | 'stream' | 'openapi' | 'mcp'>('curl')
const activeKeyId = ref('')

function showToast(msg: string) {
  toast.value = msg
  window.setTimeout(() => {
    if (toast.value === msg) toast.value = ''
  }, 2200)
}

const effectiveBaseUrl = computed(() => baseUrl.value || window.location.origin)

const activeKey = computed(() => {
  if (!keys.value.length) return null
  const found = keys.value.find((k) => k.id === activeKeyId.value)
  return found || keys.value[0]
})

const fullKey = computed(() => activeKey.value?.key || '<YOUR_API_KEY>')

function selectKey(k: APIKeyRecord) {
  activeKeyId.value = k.id
}

async function loadKeys() {
  loading.value = true
  try {
    const res = await apiFetch<{ ok: boolean; base_url: string; keys: APIKeyRecord[] }>('/api/console/api-keys')
    baseUrl.value = res.base_url || window.location.origin
    keys.value = res.keys || []
    if (!activeKeyId.value && keys.value.length) {
      activeKeyId.value = keys.value[0].id
    } else if (activeKeyId.value && !keys.value.some((k) => k.id === activeKeyId.value)) {
      activeKeyId.value = keys.value[0]?.id || ''
    }
  } catch (e: any) {
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '加载密钥失败')
  } finally {
    loading.value = false
  }
}

async function createKey() {
  creating.value = true
  try {
    const res = await apiFetch<{ ok: boolean; key: APIKeyRecord }>('/api/console/api-keys', {
      method: 'POST',
      body: JSON.stringify({ name: newKeyName.value.trim() || `自定义密钥 ${keys.value.length + 1}` }),
    })
    newKeyName.value = ''
    await loadKeys()
    if (res.key?.id) {
      activeKeyId.value = res.key.id
      revealed.value[res.key.id] = true
    }
    showToast('新 API 密钥已创建')
  } catch (e: any) {
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '创建失败')
  } finally {
    creating.value = false
  }
}

async function rotateKey(k: APIKeyRecord) {
  rotatingId.value = k.id
  try {
    await apiFetch(`/api/console/api-keys/${k.id}/rotate`, { method: 'POST' })
    await loadKeys()
    revealed.value[k.id] = true
    showToast(`已轮换密钥：${k.name}`)
  } catch (e: any) {
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '轮换失败')
  } finally {
    rotatingId.value = ''
  }
}

async function deleteKey(k: APIKeyRecord) {
  if (keys.value.length <= 1) {
    showToast('至少保留一个 API 密钥，避免外部接口无法调用')
    return
  }
  if (!window.confirm(`确定删除密钥「${k.name}」？使用该密钥的客户端将立即失效。`)) return
  try {
    await apiFetch(`/api/console/api-keys/${k.id}`, { method: 'DELETE' })
    showToast('密钥已删除')
    await loadKeys()
  } catch (e: any) {
    if (e instanceof AuthRequiredError) emit('auth-required')
    else showToast(e?.message || '删除失败')
  }
}

function toggleReveal(id: string) {
  revealed.value[id] = !revealed.value[id]
}

async function copy(value: string, label = '已复制') {
  const ok = await copyText(value)
  showToast(ok ? label : '复制失败，请手动选择复制')
}

const snippets = computed(() => {
  const base = effectiveBaseUrl.value
  const key = fullKey.value
  return {
    curl: `# 聚合搜索（默认返回 JSON）
curl -H "X-API-Key: ${key}" \\
  "${base}/api/v1/search?q=%E5%BA%86%E4%BD%99%E5%B9%B4&platform=quark&only_valid=1"

# 纯文本格式（适合终端 / 机器人）
curl -H "X-API-Key: ${key}" \\
  "${base}/api/v1/search?q=%E5%BA%86%E4%BD%99%E5%B9%B4&format=text"

# 也支持 Authorization: Bearer ${key}`,
    stream: `# 服务端推送 SSE：先返回快速结果，后续结果与链接检测结果逐步刷新
curl -N -H "X-API-Key: ${key}" \\
  -H "Accept: text/event-stream" \\
  "${base}/api/v1/search/stream?q=%E5%BA%86%E4%BD%99%E5%B9%B4&verify=cache"

# 事件类型：partial（部分结果） / verified（检测完成） / complete（最终结果）`,
    openapi: `${base}/openapi.json

# 支持以下鉴权方式（二选一）：
#   X-API-Key: ${key}
#   Authorization: Bearer ${key}
#   ?api_key=${key}

# 接口范围：
#   GET  /api/v1/health
#   GET  /api/v1/search
#   GET  /api/v1/search/stream
#   GET  /api/v1/items/{id}
#   POST /api/v1/verify
#   GET/POST /api/v1/subscriptions/links
#   GET /api/v1/subscriptions/updates`,
    mcp: JSON.stringify(
      {
        mcpServers: {
          'juhe-pan-search': {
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
  }
})

const activeSnippetCode = computed(() => snippets.value[activeSnippet.value])

const snippetTabs = [
  { id: 'curl' as const, label: 'REST 调用示例', icon: Terminal },
  { id: 'stream' as const, label: 'SSE 流式搜索', icon: Radio },
  { id: 'openapi' as const, label: 'OpenAPI 文档', icon: BookOpen },
  { id: 'mcp' as const, label: 'MCP 客户端配置', icon: Braces },
]

const mcpTools = [
  { name: 'search_resources', desc: '多平台聚合搜索网盘资源（自动去重与链接有效性检测）' },
  { name: 'get_item', desc: '按资源 ID 获取完整详情与全部平台链接' },
  { name: 'verify_links', desc: '批量检测网盘分享链接是否有效（零 Cookie）' },
  { name: 'list_sources', desc: '查看当前已配置的资源来源及运行状态' },
  { name: 'list_subscriptions', desc: '查看常用分享地址收藏、链接状态与更新提示' },
  { name: 'add_link_subscription', desc: '添加一条分享地址收藏并检测链接是否有效' },
]

onMounted(loadKeys)
</script>

<template>
  <div class="space-y-5">
    <!-- Header Banner -->
    <section class="glass-card rounded-2xl p-3.5 sm:p-4 relative overflow-hidden">
      <div
        class="pointer-events-none absolute -right-16 -top-16 h-56 w-56 rounded-full bg-gradient-to-br from-indigo-500/20 to-cyan-400/10 blur-2xl"
      ></div>
      <div class="relative flex flex-col md:flex-row md:items-center justify-between gap-4">
        <div class="space-y-1.5">
          <div class="inline-flex items-center gap-1.5 text-xs font-semibold text-indigo-600 dark:text-indigo-300">
            <Sparkles class="h-3.5 w-3.5" />
            <span>外部开放接口与 AI 工具接入</span>
          </div>
          <h2 class="text-xl sm:text-2xl font-bold tracking-tight">API 密钥 · OpenAPI · MCP</h2>
          <p class="text-sm text-slate-500 dark:text-slate-400 max-w-2xl leading-relaxed">
            为 NAS、Linux 服务端与 Windows / macOS 桌面版提供统一的检索能力。除健康检查 <code class="px-1.5 py-0.5 rounded bg-slate-500/10 text-xs">/api/v1/health</code> 外，所有 <code class="px-1.5 py-0.5 rounded bg-slate-500/10 text-xs">/api/v1/*</code> 与
            <code class="px-1.5 py-0.5 rounded bg-slate-500/10 text-xs">/mcp</code> 请求均强制校验 API Key；其中 <code class="px-1.5 py-0.5 rounded bg-slate-500/10 text-xs">/mcp</code> 还需先在左侧「AI 调用」中开启（默认关闭），REST 接口不受该开关影响。
          </p>
        </div>
        <div class="flex items-center gap-2 shrink-0">
          <button @click="loadKeys" class="btn-secondary" :disabled="loading">
            <RefreshCw class="h-4 w-4" :class="{ 'animate-spin': loading }" />
            <span>刷新</span>
          </button>
          <a
            :href="`${effectiveBaseUrl}/openapi.json`"
            target="_blank"
            rel="noopener noreferrer"
            class="btn-primary"
          >
            <BookOpen class="h-4 w-4" />
            <span>打开 OpenAPI JSON</span>
            <ExternalLink class="h-3.5 w-3.5 opacity-80" />
          </a>
        </div>
      </div>
    </section>

    <!-- Primary Key Quick Card -->
    <section
      v-if="activeKey"
      class="glass-card rounded-2xl p-3.5 sm:p-4 border-indigo-500/25 dark:border-indigo-400/20"
    >
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 mb-4">
        <div class="flex items-center gap-3">
          <div class="h-10 w-10 rounded-2xl bg-indigo-500/15 text-indigo-600 dark:text-indigo-300 flex items-center justify-center">
            <KeyRound class="h-5 w-5" />
          </div>
          <div>
            <div class="flex items-center gap-2 flex-wrap">
              <h3 class="font-bold text-base">当前默认密钥</h3>
              <span class="text-xs px-2 py-0.5 rounded-full bg-indigo-500/15 text-indigo-600 dark:text-indigo-300 font-medium">
                {{ activeKey.name }}
              </span>
            </div>
            <p class="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              服务地址：<span class="font-mono text-slate-700 dark:text-slate-200">{{ effectiveBaseUrl }}</span>
            </p>
          </div>
        </div>
        <div class="flex items-center gap-2">
          <button
            @click="toggleReveal(activeKey.id)"
            class="btn-secondary"
          >
            <EyeOff v-if="revealed[activeKey.id]" class="h-4 w-4" />
            <Eye v-else class="h-4 w-4" />
            <span>{{ revealed[activeKey.id] ? '隐藏密钥' : '显示完整密钥' }}</span>
          </button>
          <button
            @click="copy(fullKey, '已复制完整 API Key')"
            class="btn-primary"
          >
            <Copy class="h-4 w-4" />
            <span>复制完整密钥</span>
          </button>
        </div>
      </div>

      <div
        class="rounded-2xl bg-slate-950/90 dark:bg-black/60 border border-slate-800 px-4 py-3.5 flex items-center justify-between gap-3 overflow-x-auto"
      >
        <code class="font-mono text-sm sm:text-base text-emerald-300 tracking-wide break-all select-all">
          {{ revealed[activeKey.id] ? activeKey.key : activeKey.key_masked }}
        </code>
        <span
          class="shrink-0 text-[11px] px-2 py-0.5 rounded-full"
          :class="revealed[activeKey.id] ? 'bg-amber-500/20 text-amber-300' : 'bg-slate-700/60 text-slate-300'"
        >
          {{ revealed[activeKey.id] ? '明文可见' : '已掩码' }}
        </span>
      </div>

      <div class="mt-3 flex items-start gap-2 text-xs text-slate-500 dark:text-slate-400">
        <ShieldCheck class="h-4 w-4 text-emerald-500 shrink-0 mt-0.5" />
        <span>
          此页面仅在管理控制台内展示完整密钥（飞牛端或手动启用管理密码后需先登录）；请勿在公用设备上暴露，对外分发时建议为不同客户端分别创建独立密钥，便于单独轮换或撤销。MCP 的客户端配置与 AI 提示词可在左侧「AI 调用」一键复制。
        </span>
      </div>
    </section>

    <!-- API Keys List -->
    <section class="glass-card rounded-2xl p-3.5 sm:p-4 space-y-3">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div>
          <h3 class="font-bold text-base flex items-center gap-2">
            <ShieldAlert class="h-4 w-4 text-indigo-500" />
            <span>密钥管理（{{ keys.length }}）</span>
          </h3>
          <p class="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
            点击任意一行可将其设为上方调用示例的当前密钥。
          </p>
        </div>
        <div class="flex items-center gap-2">
          <input
            v-model="newKeyName"
            @keyup.enter="createKey"
            type="text"
            placeholder="新密钥备注名（如 iOS 快捷指令 / Alfred / Cursor）"
            class="input-base sm:w-72 py-2 text-sm"
          />
          <button @click="createKey" :disabled="creating" class="btn-primary shrink-0">
            <RefreshCw v-if="creating" class="h-4 w-4 animate-spin" />
            <Plus v-else class="h-4 w-4" />
            <span>新建密钥</span>
          </button>
        </div>
      </div>

      <div v-if="loading && !keys.length" class="py-8 text-center text-sm text-slate-400">
        正在加载密钥列表...
      </div>

      <div v-else class="space-y-2.5">
        <div
          v-for="k in keys"
          :key="k.id"
          @click="selectKey(k)"
          class="rounded-2xl border p-3.5 transition-all cursor-pointer"
          :class="
            activeKey?.id === k.id
              ? 'border-indigo-500/50 bg-indigo-500/6 dark:bg-indigo-500/10 shadow-sm'
              : 'border-slate-200/70 dark:border-slate-800/80 hover:border-slate-300 dark:hover:border-slate-700 bg-white/50 dark:bg-slate-900/40'
          "
        >
          <div class="flex flex-col lg:flex-row lg:items-center justify-between gap-3">
            <div class="min-w-0 flex-1 space-y-1">
              <div class="flex items-center gap-2 flex-wrap">
                <span class="font-semibold text-sm">{{ k.name }}</span>
                <span
                  v-if="activeKey?.id === k.id"
                  class="text-[11px] px-2 py-0.5 rounded-full bg-indigo-500/15 text-indigo-600 dark:text-indigo-300 font-medium"
                >
                  当前选中
                </span>
                <span
                  v-if="k.id === 'env-default'"
                  class="text-[11px] px-2 py-0.5 rounded-full bg-cyan-500/15 text-cyan-700 dark:text-cyan-300 font-medium"
                >
                  ENV 覆盖
                </span>
              </div>
              <div class="flex items-center gap-2 flex-wrap">
                <code class="text-xs font-mono px-2 py-0.5 rounded-lg bg-slate-500/10 text-slate-700 dark:text-slate-200 break-all">
                  {{ revealed[k.id] ? k.key : k.key_masked }}
                </code>
                <button
                  @click.stop="toggleReveal(k.id)"
                  class="btn-ghost p-1 text-xs"
                  :title="revealed[k.id] ? '隐藏' : '显示'"
                >
                  <EyeOff v-if="revealed[k.id]" class="h-3.5 w-3.5" />
                  <Eye v-else class="h-3.5 w-3.5" />
                </button>
                <button
                  @click.stop="copy(k.key || k.key_masked, '已复制密钥')"
                  class="btn-ghost p-1 text-xs"
                  title="复制完整密钥"
                >
                  <Copy class="h-3.5 w-3.5" />
                </button>
              </div>
              <div class="flex items-center gap-4 text-[11px] text-slate-500 dark:text-slate-400 flex-wrap">
                <span>创建于 {{ formatTime(k.created_at) }}</span>
                <span>最近调用：{{ k.last_used_at ? formatTime(k.last_used_at) : '尚未使用' }}</span>
              </div>
            </div>

            <div class="flex items-center gap-2 shrink-0" @click.stop>
              <button
                @click="rotateKey(k)"
                :disabled="rotatingId === k.id"
                class="btn-secondary text-xs"
                title="重新生成该密钥（旧密钥立即失效）"
              >
                <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': rotatingId === k.id }" />
                <span>轮换</span>
              </button>
              <button
                @click="deleteKey(k)"
                class="btn-secondary text-xs text-rose-600 dark:text-rose-400"
                title="删除该密钥"
              >
                <Trash2 class="h-3.5 w-3.5" />
                <span>删除</span>
              </button>
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- Code Snippets -->
    <section class="glass-card rounded-2xl p-3.5 sm:p-4 space-y-3">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <h3 class="font-bold text-base flex items-center gap-2">
          <Code2 class="h-4 w-4 text-indigo-500" />
          <span>快速接入示例</span>
        </h3>
        <div class="flex items-center gap-1.5 flex-wrap">
          <button
            v-for="tab in snippetTabs"
            :key="tab.id"
            @click="activeSnippet = tab.id"
            class="chip"
            :class="{ 'chip-active': activeSnippet === tab.id }"
          >
            <component :is="tab.icon" class="h-3.5 w-3.5" />
            <span>{{ tab.label }}</span>
          </button>
        </div>
      </div>

      <div class="relative rounded-2xl bg-slate-950 border border-slate-800 overflow-hidden">
        <div class="flex items-center justify-between px-4 py-2.5 border-b border-slate-800/80 bg-slate-900/60">
          <span class="text-xs font-mono text-slate-400">
            {{ activeSnippet === 'mcp' ? 'mcp.json' : activeSnippet === 'openapi' ? 'openapi.json' : 'bash' }}
          </span>
          <button
            @click="copy(activeSnippetCode, '已复制示例代码')"
            class="inline-flex items-center gap-1.5 text-xs text-slate-300 hover:text-white px-2 py-1 rounded-lg hover:bg-slate-800 transition-colors"
          >
            <Copy class="h-3.5 w-3.5" />
            <span>复制</span>
          </button>
        </div>
        <pre class="p-4 overflow-x-auto text-xs sm:text-[13px] leading-relaxed text-slate-100 font-mono"><code>{{ activeSnippetCode }}</code></pre>
      </div>

      <div class="grid grid-cols-1 md:grid-cols-3 gap-3 text-xs">
        <div class="rounded-2xl bg-slate-500/5 dark:bg-slate-800/40 border border-slate-200/60 dark:border-slate-800/60 p-3.5 space-y-1">
          <div class="font-semibold text-slate-800 dark:text-slate-100">Header 鉴权</div>
          <p class="text-slate-500 dark:text-slate-400 leading-relaxed">
            推荐使用 <code class="font-mono">X-API-Key: &lt;KEY&gt;</code> 或
            <code class="font-mono">Authorization: Bearer &lt;KEY&gt;</code>。
          </p>
        </div>
        <div class="rounded-2xl bg-slate-500/5 dark:bg-slate-800/40 border border-slate-200/60 dark:border-slate-800/60 p-3.5 space-y-1">
          <div class="font-semibold text-slate-800 dark:text-slate-100">查询参数支持</div>
          <p class="text-slate-500 dark:text-slate-400 leading-relaxed">
            支持 <code class="font-mono">q</code>、<code class="font-mono">platform</code>（13 网盘）、
            <code class="font-mono">only_valid</code>、<code class="font-mono">verify</code>、<code class="font-mono">format=text</code>。
          </p>
        </div>
        <div class="rounded-2xl bg-slate-500/5 dark:bg-slate-800/40 border border-slate-200/60 dark:border-slate-800/60 p-3.5 space-y-1">
          <div class="font-semibold text-slate-800 dark:text-slate-100">零登录边界</div>
          <p class="text-slate-500 dark:text-slate-400 leading-relaxed">
            所有返回仅提供网盘链接与提取码，转存/下载需由客户端引导用户打开浏览器完成。
          </p>
        </div>
      </div>
    </section>

    <!-- MCP Tools Summary -->
    <section class="glass-card rounded-2xl p-3.5 sm:p-4 space-y-3">
      <div class="flex items-center justify-between gap-3">
        <div>
          <h3 class="font-bold text-base flex items-center gap-2">
            <Braces class="h-4 w-4 text-cyan-500" />
            <span>内置 MCP 工具（{{ mcpTools.length }}）</span>
          </h3>
          <p class="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
            JSON-RPC 2.0 端点：<code class="font-mono">{{ effectiveBaseUrl }}/mcp</code>（需携带 API Key）。可直接接入支持 Streamable HTTP / JSON-RPC 的 AI 客户端。
          </p>
        </div>
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-2.5">
        <div
          v-for="t in mcpTools"
          :key="t.name"
          class="rounded-2xl bg-slate-500/5 dark:bg-slate-800/40 border border-slate-200/60 dark:border-slate-800/60 p-3.5"
        >
          <div class="font-mono text-xs font-semibold text-indigo-600 dark:text-indigo-300">{{ t.name }}</div>
          <div class="text-xs text-slate-600 dark:text-slate-400 mt-1 leading-relaxed">{{ t.desc }}</div>
        </div>
      </div>
    </section>

    <!-- Toast -->
    <div
      v-if="toast"
      class="fixed bottom-20 lg:bottom-6 right-5 z-50 px-4 py-2.5 rounded-2xl bg-slate-900 dark:bg-white text-white dark:text-slate-900 shadow-xl text-sm font-medium flex items-center gap-2 card-enter"
    >
      <Check class="h-4 w-4 text-emerald-400 dark:text-emerald-600" />
      <span>{{ toast }}</span>
    </div>
  </div>
</template>
