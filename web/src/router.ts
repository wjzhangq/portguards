import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { loadMe, session } from './session'

declare module 'vue-router' {
  interface RouteMeta {
    public?: boolean
    admin?: boolean
    title?: string
  }
}

const routes: RouteRecordRaw[] = [
  { path: '/login', component: () => import('./views/Login.vue'), meta: { public: true, title: '登录' } },
  { path: '/', component: () => import('./views/Home.vue'), meta: { title: '我的访问' } },
  { path: '/:pathMatch(.*)*', component: () => import('./views/NotFound.vue'), meta: { title: '页面不存在' } },
]

export const router = createRouter({ history: createWebHistory(), routes })

router.beforeEach(async (to) => {
  const me = await loadMe()
  if (to.meta.public) {
    return me && to.path === '/login' ? '/' : true
  }
  if (!me) {
    return { path: '/login', query: to.fullPath === '/' ? {} : { redirect: to.fullPath } }
  }
  if (to.meta.admin && !session.me?.is_admin) return '/'
  return true
})

router.afterEach((to) => {
  document.title = to.meta.title ? `${to.meta.title} - portguard` : 'portguard'
})
