<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { api, errMsg } from '@/api'
import { setMe, type Me } from '@/session'
import { itcodeRe } from '@/format'

const route = useRoute()
const router = useRouter()
const formRef = ref<FormInstance>()
const form = reactive({ itcode: '', code: '' })
const sending = ref(false)
const verifying = ref(false)
const codeSent = ref(false)
const countdown = ref(0)
let timer: number | undefined

const rules: FormRules = {
  itcode: [
    { required: true, message: '请输入 itcode', trigger: 'blur' },
    { pattern: itcodeRe, message: 'itcode 只能包含字母、数字、. _ -，最长 64 位', trigger: 'blur' },
  ],
  code: [{ required: true, pattern: /^\d{4,8}$/, message: '请输入邮件中的数字验证码', trigger: 'blur' }],
}

const sendLabel = computed(() => (countdown.value > 0 ? `${countdown.value} 秒后重发` : codeSent.value ? '重新发送' : '获取验证码'))

function startCountdown() {
  countdown.value = 60
  window.clearInterval(timer)
  timer = window.setInterval(() => {
    countdown.value--
    if (countdown.value <= 0) window.clearInterval(timer)
  }, 1000)
}

onBeforeUnmount(() => window.clearInterval(timer))

async function sendCode() {
  if (!formRef.value) return
  const ok = await formRef.value.validateField('itcode').catch(() => false)
  if (!ok) return
  sending.value = true
  try {
    await api.post('/login/code', { itcode: form.itcode.trim() })
    codeSent.value = true
    startCountdown()
    ElMessage.success('验证码已发送到你的邮箱')
  } catch (e) {
    ElMessage.error(errMsg(e))
  } finally {
    sending.value = false
  }
}

async function verify() {
  if (!formRef.value) return
  const ok = await formRef.value.validate().catch(() => false)
  if (!ok) return
  verifying.value = true
  try {
    const me = await api.post<Me>('/login/verify', { itcode: form.itcode.trim(), code: form.code.trim() })
    setMe(me)
    const redirect = typeof route.query.redirect === 'string' && route.query.redirect.startsWith('/') ? route.query.redirect : '/'
    router.replace(redirect)
  } catch (e) {
    ElMessage.error(errMsg(e))
  } finally {
    verifying.value = false
  }
}
</script>

<template>
  <div class="login-wrap">
    <el-card class="login-card" shadow="always">
      <template #header>
        <div class="login-title">portguard 端口访问管理</div>
      </template>
      <el-form ref="formRef" :model="form" :rules="rules" label-position="top" @submit.prevent="codeSent ? verify() : sendCode()">
        <el-form-item label="itcode" prop="itcode">
          <el-input v-model="form.itcode" autocomplete="username" placeholder="例如 zhangsan" :disabled="verifying" autofocus />
        </el-form-item>
        <el-form-item label="验证码" prop="code">
          <div class="code-row">
            <el-input v-model="form.code" inputmode="numeric" autocomplete="one-time-code" maxlength="8" placeholder="邮件中的验证码" />
            <el-button :loading="sending" :disabled="countdown > 0" @click="sendCode">{{ sendLabel }}</el-button>
          </div>
        </el-form-item>
        <el-button type="primary" native-type="submit" :loading="verifying" :disabled="!codeSent" style="width: 100%">登录</el-button>
        <p class="pg-muted">验证码将发送到 itcode 对应的公司邮箱，5 分钟内有效。</p>
      </el-form>
    </el-card>
  </div>
</template>

<style scoped>
.login-wrap {
  min-height: 100vh;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
  box-sizing: border-box;
}
.login-card {
  width: 100%;
  max-width: 400px;
}
.login-title {
  font-size: 18px;
  font-weight: 600;
  text-align: center;
}
.code-row {
  display: flex;
  gap: 8px;
  width: 100%;
}
</style>
