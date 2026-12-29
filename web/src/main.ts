import { createApp } from 'vue'
import App from './App.vue'
import './style.css'
import { isDesktop, openExternalURL } from './api'

if (isDesktop()) {
  // In the desktop WebView all links are external. Open them in the system
  // browser (or magnet handler) instead of navigating the app window away.
  document.addEventListener('click', (event) => {
    const target = event.target as Element | null
    const anchor = target?.closest?.('a[href]') as HTMLAnchorElement | null
    if (!anchor) return
    const raw = anchor.getAttribute('href') || ''
    if (!/^(https?:|magnet:)/i.test(raw) && !/^(https?:|magnet:)/i.test(anchor.href)) return
    event.preventDefault()
    openExternalURL(/^magnet:/i.test(raw) ? raw : anchor.href)
  })
}

createApp(App).mount('#app')