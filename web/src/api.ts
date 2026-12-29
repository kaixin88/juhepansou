export class AuthRequiredError extends Error {
  constructor(msg = '需要管理密码登录') {
    super(msg)
    this.name = 'AuthRequiredError'
  }
}

const DESKTOP_TOKEN_KEY = 'qidian_desktop_session'
const DESKTOP_HEADER = 'X-Qidian-Desktop-Session'

export interface DesktopInfo {
  apiBase?: string
  version?: string
  dataDir?: string
  edition?: 'standard' | 'fixed'
}

export function desktopInfo(): DesktopInfo | null {
  const info = (window as any).__QIDIAN_DESKTOP__
  return info && typeof info === 'object' ? (info as DesktopInfo) : null
}

export function isDesktop(): boolean {
  return !!(desktopInfo() && desktopInfo()?.apiBase)
}

export function desktopDataDir(): string {
  return desktopInfo()?.dataDir || ''
}

export function isFixedEdition(): boolean {
  return desktopInfo()?.edition === 'fixed'
}

function desktopURL(path: string): string {
  const info = desktopInfo()
  if (!info?.apiBase) return path
  if (/^https?:\/\//i.test(path)) return path
  return `${String(info.apiBase).replace(/\/$/, '')}${path}`
}

function readDesktopToken(): string {
  try {
    return localStorage.getItem(DESKTOP_TOKEN_KEY) || ''
  } catch {
    return ''
  }
}

let desktopToken = readDesktopToken()

export function setDesktopToken(token: string): void {
  desktopToken = token || ''
  try {
    if (desktopToken) localStorage.setItem(DESKTOP_TOKEN_KEY, desktopToken)
    else localStorage.removeItem(DESKTOP_TOKEN_KEY)
  } catch {
    // localStorage may be unavailable in hardened WebViews; keep in memory.
  }
}

export function clearDesktopToken(): void {
  setDesktopToken('')
}

export function openExternalURL(raw: string): void {
  const target = (raw || '').trim()
  if (!target) return
  if (isDesktop()) {
    const bridge = (window as any)?.go?.main?.DesktopApp?.OpenExternalURL
    if (typeof bridge === 'function') {
      Promise.resolve(bridge(target)).catch(() => window.open(target, '_blank', 'noopener,noreferrer'))
      return
    }
  }
  window.open(target, '_blank', 'noopener,noreferrer')
}

export function openDesktopDataDir(): void {
  const bridge = (window as any)?.go?.main?.DesktopApp?.OpenDataDir
  if (typeof bridge === 'function') {
    Promise.resolve(bridge()).catch(() => {})
  }
}

export async function apiFetch<T = any>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers || {})
  if (init?.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  if (desktopToken) headers.set(DESKTOP_HEADER, desktopToken)
  const desktop = isDesktop()
  const res = await fetch(desktopURL(path), {
    credentials: desktop ? 'omit' : 'same-origin',
    ...init,
    headers,
  })
  if (res.status === 401) {
    let data: any = null
    try {
      data = await res.json()
    } catch {
      // ignore
    }
    if (data?.auth_required) {
      if (desktop) clearDesktopToken()
      throw new AuthRequiredError(data.error || '需要管理密码登录')
    }
  }
  const text = await res.text()
  let data: any = null
  try {
    data = text ? JSON.parse(text) : null
  } catch {
    if (!res.ok) throw new Error(text || `HTTP ${res.status}`)
    return text as unknown as T
  }
  if (!res.ok) {
    throw new Error(data?.error || `请求失败 (${res.status})`)
  }
  return data as T
}

export interface SSEHandlers {
  onPartial?: (payload: any) => void
  onComplete?: (payload: any) => void
  onVerified?: (payload: any) => void
  onLink?: (payload: any) => void
  onProgress?: (payload: any) => void
  onError?: (err: Error) => void
  signal?: AbortSignal
}

export async function streamSearch(path: string, handlers: SSEHandlers): Promise<void> {
  const headers: Record<string, string> = { Accept: 'text/event-stream' }
  if (desktopToken) headers[DESKTOP_HEADER] = desktopToken
  const desktop = isDesktop()
  const res = await fetch(desktopURL(path), {
    credentials: desktop ? 'omit' : 'same-origin',
    headers,
    signal: handlers.signal,
  })
  if (res.status === 401) {
    let data: any = null
    try {
      data = await res.json()
    } catch {
      // ignore
    }
    if (data?.auth_required) {
      if (desktop) clearDesktopToken()
      throw new AuthRequiredError(data.error || '需要管理密码登录')
    }
  }
  if (!res.ok || !res.body) {
    // Fallback to regular JSON search
    const json = await apiFetch<any>(path.replace('/stream', ''))
    handlers.onComplete?.(json)
    return
  }
  const reader = res.body.getReader()
  const decoder = new TextDecoder('utf-8')
  let buffer = ''
  while (true) {
    const { value, done } = await reader.read()
    if (done) break
    buffer += decoder.decode(value, { stream: true })
    const chunks = buffer.split('\n\n')
    buffer = chunks.pop() || ''
    for (const chunk of chunks) {
      let eventName = 'message'
      let dataStr = ''
      for (const line of chunk.split('\n')) {
        if (line.startsWith('event:')) eventName = line.slice(6).trim()
        else if (line.startsWith('data:')) dataStr += line.slice(5).trim()
      }
      if (!dataStr) continue
      try {
        const parsed = JSON.parse(dataStr)
        if (eventName === 'link') {
          handlers.onLink?.(parsed.link || parsed.payload || parsed)
        } else if (eventName === 'progress') {
          handlers.onProgress?.(parsed.progress || parsed.payload || parsed)
        } else {
          const payload = parsed.payload || parsed
          if (eventName === 'partial') handlers.onPartial?.(payload)
          else if (eventName === 'verified') handlers.onVerified?.(payload)
          else if (eventName === 'complete') handlers.onComplete?.(payload)
        }
      } catch {
        // ignore malformed chunk
      }
    }
  }
}

export async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // fallback below
  }
  try {
    const ta = document.createElement('textarea')
    ta.value = text
    ta.style.position = 'fixed'
    ta.style.opacity = '0'
    document.body.appendChild(ta)
    ta.select()
    const ok = document.execCommand('copy')
    document.body.removeChild(ta)
    return ok
  } catch {
    return false
  }
}

export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let v = bytes
  let i = 0
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`
}

export function parseTimeMs(iso?: string): number {
  if (!iso) return 0
  const raw = String(iso).trim()
  const m = raw.match(/^(\d{4})[-/](\d{1,2})[-/](\d{1,2})(?:[ T](\d{1,2}):(\d{2})(?::(\d{1,2}))?)?/)
  if (m) {
    const d = new Date(+m[1], +m[2] - 1, +m[3], +(m[4] || 0), +(m[5] || 0), +(m[6] || 0))
    if (!isNaN(d.getTime())) return d.getTime()
  }
  const d = new Date(raw)
  return isNaN(d.getTime()) ? 0 : d.getTime()
}

export function formatTime(iso?: string): string {
  if (!iso) return '—'
  const ms = parseTimeMs(iso)
  if (ms === 0) return iso
  const d = new Date(ms)
  const now = Date.now()
  const diff = now - ms
  if (diff >= 0 && diff < 60_000) return '刚刚'
  if (diff >= 0 && diff < 3_600_000) return `${Math.floor(diff / 60_000)} 分钟前`
  if (diff >= 0 && diff < 86_400_000) return `${Math.floor(diff / 3_600_000)} 小时前`
  const pad = (n: number) => String(n).padStart(2, '0')
  const date = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
  // 部分索引源只提供日期（序列化成 00:00:00），不要把虚假的 00:00 当成更新时间展示。
  if (d.getHours() === 0 && d.getMinutes() === 0 && d.getSeconds() === 0) return date
  return `${date} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function extractPasscode(url: string): string {
  const raw = (url || '').trim()
  if (!raw) return ''
  try {
    const parsed = new URL(raw)
    const pwd = parsed.searchParams.get('pwd') || parsed.searchParams.get('password')
    if (pwd) return pwd
    const code = parsed.searchParams.get('code') || ''
    // 天翼云盘 web/share?code=<分享码> 里的 code 是分享码本身，不是提取码。
    if (code && parsed.hostname.endsWith('189.cn') && parsed.pathname.includes('/web/share')) {
      return ''
    }
    return code
  } catch {
    const match = raw.match(/(?:[?&](?:pwd|password|code)=)([a-zA-Z0-9]{3,8})/)
    return match?.[1] || ''
  }
}

export function withPasscode(url: string, pwd?: string, platform?: string): string {
  const raw = (url || '').trim()
  const code = (pwd || '').trim()
  if (!raw || !code) return raw
  try {
    const parsed = new URL(raw)
    if (
      parsed.searchParams.has('pwd') ||
      parsed.searchParams.has('password') ||
      parsed.searchParams.has('code')
    ) {
      return parsed.toString()
    }
    if (['quark', 'baidu', 'uc', '139', 'aliyun', '115', '123', 'tianyi', 'xunlei', 'pikpak'].includes(platform || '')) {
      parsed.searchParams.set(platform === '115' ? 'password' : 'pwd', code)
    }
    return parsed.toString()
  } catch {
    return raw
  }
}

export function openWithPasscode(url: string, pwd?: string, platform?: string): void {
  const target = withPasscode(url, pwd, platform)
  if (!target) return
  openExternalURL(target)
  // Also put the code on the clipboard so sites that cannot prefill from the
  // URL never make the user type it manually.
  if (pwd) void copyText(pwd)
}

export function detectPlatformFromURL(url: string): string {
  const u = (url || '').toLowerCase()
  if (u.includes('pan.quark.cn')) return 'quark'
  if (u.includes('pan.baidu.com')) return 'baidu'
  if (u.includes('drive.uc.cn')) return 'uc'
  if (u.includes('caiyun.139.com') || u.includes('yun.139.com')) return '139'
  if (u.includes('aliyundrive.com') || u.includes('alipan.com')) return 'aliyun'
  if (u.includes('115.com') || u.includes('115cdn.com') || u.includes('anxia.com')) return '115'
  if (
    u.includes('123pan.com') ||
    u.includes('123pan.cn') ||
    u.includes('123684.com') ||
    u.includes('123865.com') ||
    u.includes('123912.com') ||
    u.includes('123592.com')
  ) {
    return '123'
  }
  if (u.includes('cloud.189.cn')) return 'tianyi'
  if (u.includes('pan.xunlei.com')) return 'xunlei'
  if (u.includes('mypikpak.com')) return 'pikpak'
  if (u.startsWith('http://') || u.startsWith('https://')) return 'direct'
  return 'other'
}
