export interface ResourceLink {
  id: string
  platform: string
  url: string
  share_id: string
  pwd?: string
  status: string
  status_msg?: string
  checked_at?: string
  sources?: string[]
  extra?: Record<string, string>
}

export interface UnifiedResource {
  id: string
  title: string
  category?: string
  tags?: string[]
  year?: number
  size?: string
  cover?: string
  updated_at?: string
  score: number
  best_status: string
  from_99pan: boolean
  tier?: number
  platforms: string[]
  sources: string[]
  links: ResourceLink[]
  note?: string
}

export interface SourceStatusSummary {
  id: string
  name: string
  type: string
  tier?: number
  count: number
  latency_ms: number
  status: string
  error?: string
  version?: string
  cache_hit?: boolean
}

export interface SearchResponse {
  ok: boolean
  query: string
  total: number
  page: number
  page_size: number
  took_ms: number
  mode: string
  items: UnifiedResource[]
  sources: SourceStatusSummary[]
  degraded?: boolean
  verified_count?: number
  filtered_count?: number
  omitted_count?: number
}

export interface StreamLinkPayload {
  item: UnifiedResource
  link: ResourceLink
  rank: number
  index: number
  pending: number
  checked: number
  usable: number
  hidden: number
  target: number
  took_ms: number
}

export interface StreamProgress {
  checked: number
  usable: number
  hidden: number
  pending: number
  held?: number
  target: number
  searching?: boolean
  done?: boolean
  took_ms: number
}

export interface PluginConfig {
  id: string
  name: string
  kind: string
  enabled: boolean
  priority: number
  level?: number
  base_url?: string
  need_proxy: boolean
  note?: string
  last_err?: string
  latency_ms?: number
  state?: string
}

export interface APIKeyRecord {
  id: string
  name: string
  key_masked: string
  key?: string
  enabled: boolean
  created_at: string
  last_used_at?: string
}

export interface LinkSubscription {
  id: string
  title: string
  url: string
  platform: string
  share_id: string
  pwd?: string
  group_name?: string
  note?: string
  auto_check: boolean
  status: string
  status_msg?: string
  last_checked_at?: string
  has_update: boolean
  update_note?: string
  update_at?: string
  content_sig?: string
  content_summary?: string
  created_at: string
  updated_at: string
}

export interface KeywordSubscription {
  id: string
  keyword: string
  aliases?: string[]
  category?: string
  preferred_platforms?: string[]
  include_terms?: string[]
  exclude_terms?: string[]
  auto_search: boolean
  interval_hours: number
  unread_count: number
  last_run_at?: string
  last_summary?: string
  created_at: string
  updated_at: string
}

export interface SubscriptionUpdate {
  id: string
  subscription_id: string
  keyword?: string
  title: string
  platform: string
  url: string
  share_id: string
  pwd?: string
  source: string
  from_99pan: boolean
  status: string
  score: number
  state: string
  resource_size?: string
  discovered_at: string
}

export interface AppSettings {
  verify_enabled: boolean
  verify_top_n: number
  hide_invalid_by_default: boolean
  proxy_url: string
  auto_sub_check_enabled: boolean
  listen_ipv6: boolean
  admin_password_enabled: boolean
  max_pansou_concurrency: number
  pan99_enabled: boolean
  pan99_base_url: string
  pan99_level?: number
  pan99_timeout_ms: number
  ai_enabled: boolean
}

export interface Pan99Status {
  id: string
  name: string
  type: string
  tier?: number
  enabled: boolean
  base_url: string
  state: string
  last_error?: string
  latency_ms?: number
  last_ok_at?: string
  minute_remaining: number
  hour_remaining: number
  cached_queries: number
  cooldown_until?: string
  breaker_open_until?: string
  timeout_seconds: number
}

export interface CatalogStatus {
  source: 'cloud' | 'default'
  version: number
  updated_at?: string
  checked_at?: string
  last_check_date?: string
  catalog_url?: string
  error?: string
  mirrors_updated_at?: string
  mirrors_source?: string
  mirrors_error?: string
  mirror_nodes?: string[]
  source_count: number
  enabled_count: number
}

export interface SourceConfigItem {
  id: string
  name: string
  kind: string
  level: number
  enabled: boolean
  base_url: string
  priority: number
  note?: string
  overridden?: boolean
}

export interface SourcesConfigResponse {
  ok: boolean
  status: CatalogStatus
  sources: SourceConfigItem[]
  level_options: number[]
  error?: string
}

export interface UpdateApplyResult {
  applied: boolean
  restarting: boolean
  version: string
  asset: string
  mirror?: string
  message?: string
}

export interface UpdateStatus {
  supported: boolean
  edition: string
  current_version: string
  latest_version?: string
  has_update: boolean
  release_url?: string
  release_name?: string
  published_at?: string
  notes?: string
  asset_name?: string
  asset_size?: number
  auto_update: boolean
  upgrade_hint?: string
  checked_at?: string
  checked_date?: string
  error?: string
  last_apply?: UpdateApplyResult
}

export interface PlatformMeta {
  id: string
  label: string
  short: string
  bg: string
  text: string
  dot: string
}

export const PLATFORMS: PlatformMeta[] = [
  { id: 'quark', label: '夸克网盘', short: '夸克', bg: 'bg-sky-500/15', text: 'text-sky-600 dark:text-sky-300', dot: '#0ea5e9' },
  { id: 'baidu', label: '百度网盘', short: '百度', bg: 'bg-blue-500/15', text: 'text-blue-600 dark:text-blue-300', dot: '#2563eb' },
  { id: 'uc', label: 'UC网盘', short: 'UC', bg: 'bg-orange-500/15', text: 'text-orange-600 dark:text-orange-300', dot: '#f97316' },
  { id: '139', label: '移动云盘', short: '139', bg: 'bg-emerald-500/15', text: 'text-emerald-600 dark:text-emerald-300', dot: '#10b981' },
  { id: 'aliyun', label: '阿里云盘', short: '阿里', bg: 'bg-violet-500/15', text: 'text-violet-600 dark:text-violet-300', dot: '#8b5cf6' },
  { id: '115', label: '115网盘', short: '115', bg: 'bg-cyan-500/15', text: 'text-cyan-600 dark:text-cyan-300', dot: '#06b6d4' },
  { id: '123', label: '123云盘', short: '123', bg: 'bg-rose-500/15', text: 'text-rose-600 dark:text-rose-300', dot: '#f43f5e' },
  { id: 'tianyi', label: '天翼云盘', short: '天翼', bg: 'bg-red-500/15', text: 'text-red-600 dark:text-red-300', dot: '#ef4444' },
  { id: 'xunlei', label: '迅雷云盘', short: '迅雷', bg: 'bg-indigo-500/15', text: 'text-indigo-600 dark:text-indigo-300', dot: '#6366f1' },
  { id: 'pikpak', label: 'PikPak', short: 'PikPak', bg: 'bg-teal-500/15', text: 'text-teal-600 dark:text-teal-300', dot: '#14b8a6' },
  { id: 'direct', label: '直链', short: '直链', bg: 'bg-slate-500/15', text: 'text-slate-600 dark:text-slate-300', dot: '#64748b' },
  { id: 'other', label: '其他', short: '其他', bg: 'bg-zinc-500/15', text: 'text-zinc-600 dark:text-zinc-300', dot: '#71717a' },
]

const platformMap = new Map(PLATFORMS.map((p) => [p.id, p]))

export function getPlatformMeta(id?: string): PlatformMeta {
  if (!id) return platformMap.get('other')!
  return platformMap.get(id) || { id, label: id, short: id.toUpperCase(), bg: 'bg-slate-500/15', text: 'text-slate-600 dark:text-slate-300', dot: '#64748b' }
}

export const STATUS_META: Record<string, { label: string; short: string; cls: string; dot: string }> = {
  valid: {
    label: '链接有效',
    short: '有效',
    cls: 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 border-emerald-500/25',
    dot: '#10b981',
  },
  pwd_required: {
    label: '需要提取码',
    short: '需提取码',
    cls: 'bg-amber-500/15 text-amber-700 dark:text-amber-300 border-amber-500/25',
    dot: '#f59e0b',
  },
  invalid: {
    label: '已失效',
    short: '失效',
    cls: 'bg-rose-500/15 text-rose-700 dark:text-rose-300 border-rose-500/25',
    dot: '#f43f5e',
  },
  unknown: {
    label: '暂无法确认',
    short: '待确认',
    cls: 'bg-slate-500/15 text-slate-600 dark:text-slate-300 border-slate-500/25',
    dot: '#94a3b8',
  },
  unchecked: {
    label: '尚未检测',
    short: '未检测',
    cls: 'bg-slate-500/10 text-slate-500 dark:text-slate-400 border-slate-500/20',
    dot: '#cbd5e1',
  },
}

export function getStatusMeta(status?: string) {
  return STATUS_META[status || 'unchecked'] || STATUS_META.unchecked
}

// 链接已经带提取码时直接按“有效”展示，不再提示“需要提取码”。
export function effectiveStatus(status?: string, pwd?: string): string {
  const s = status || 'unchecked'
  if (s === 'pwd_required' && (pwd || '').trim()) return 'valid'
  return s
}