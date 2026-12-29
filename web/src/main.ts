import { createApp } from 'vue'
import App from './App.vue'
import './style.css'
import { isDesktop, openExternalURL } from './api'

if (isDesktop()) {
  // In the desktop WebView all http(s) links are external. Open them in the
  // system browser instead of navigating the app window away.
  document.addEventListener('click', (event) => {
    const target = event.target as Element | null
    const anchor = target?.closest?.('a[href]') as HTMLAnchorElement | null
    if (!anchor) return
    const href = anchor.href || ''
    if (!/^https?:\/\//i.test(href)) return
    event.preventDefault()
    openExternalURL(href)
  })
}

createApp(App).mount('#app')