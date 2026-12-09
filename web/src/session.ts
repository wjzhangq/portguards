import { reactive } from 'vue'
import { api, ApiError, setCsrfToken } from './api'

export interface Me {
  itcode: string
  is_admin: boolean
  csrf_token: string
  ip: string
}

export const session = reactive<{ me: Me | null; loaded: boolean }>({ me: null, loaded: false })

export function setMe(me: Me | null) {
  session.me = me
  session.loaded = true
  setCsrfToken(me?.csrf_token ?? '')
}

export async function loadMe(): Promise<Me | null> {
  if (session.loaded) return session.me
  try {
    setMe(await api.probe<Me>('/me'))
  } catch (e) {
    if (!(e instanceof ApiError) || e.status !== 401) throw e
    setMe(null)
  }
  return session.me
}

export async function logout() {
  try {
    await api.post('/logout')
  } finally {
    setMe(null)
  }
}
