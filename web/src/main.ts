import { createApp } from 'vue'
import ElementPlus from 'element-plus'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import 'element-plus/dist/index.css'
import App from './App.vue'
import { router } from './router'
import { setUnauthenticatedHandler } from './api'
import { setMe } from './session'
import './style.css'

setUnauthenticatedHandler(() => {
  setMe(null)
  const cur = router.currentRoute.value
  if (!cur.meta.public) router.push({ path: '/login', query: { redirect: cur.fullPath } })
})

createApp(App).use(ElementPlus, { locale: zhCn }).use(router).mount('#app')
