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
  {
    path: '/admin',
    component: () => import('./views/admin/AdminHome.vue'),
    meta: { admin: true, title: '客户端' },
  },
  {
    path: '/admin/metrics',
    component: () => import('./views/admin/Metrics.vue'),
    meta: { admin: true, title: '监控' },
  },
  {
    path: '/admin/alerts',
    component: () => import('./views/admin/Alerts.vue'),
    meta: { admin: true, title: '异常' },
  },
  {
    path: '/admin/software',
    component: () => import('./views/admin/SoftwareCheck.vue'),
    meta: { admin: true, title: '安全软件' },
  },
  {
    path: '/admin/clients/:id',
    component: () => import('./views/admin/ClientDetail.vue'),
    meta: { admin: true, title: '客户端详情' },
  },
  {
    path: '/admin/upgrades',
    component: () => import('./views/admin/Upgrades.vue'),
    meta: { admin: true, title: '升级' },
  },
  {
    path: '/admin/api-tokens',
    component: () => import('./views/admin/ApiTokens.vue'),
    meta: { admin: true, title: 'API Token' },
  },
  { path: '/admin/users', component: () => import('./views/admin/Users.vue'), meta: { admin: true, title: '用户' } },
  { path: '/admin/audit', component: () => import('./views/admin/Audit.vue'), meta: { admin: true, title: '审计日志' } },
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
