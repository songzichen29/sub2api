<template>
  <div class="space-y-5">
    <section class="card space-y-4 p-5">
      <h2 class="text-lg font-semibold">{{ t('qqbot.activityOps.template') }}</h2>
      <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
      <p v-if="notice" role="status" class="text-sm text-green-600">{{ notice }}</p>
      <form v-if="current" class="space-y-4" @submit.prevent="apply">
        <fieldset class="grid gap-4 sm:grid-cols-2" :disabled="applying">
          <label>{{ t('qqbot.activityOps.mode') }}
            <select v-model="template" class="input mt-1 w-full">
              <option value="light">{{ t('qqbot.activityOps.light') }}</option>
              <option value="active">{{ t('qqbot.activityOps.active') }}</option>
            </select>
          </label>
          <label>{{ t('qqbot.activityOps.budget') }}
            <input v-model.number="budget" class="input mt-1 w-full" type="number" min="0.00000001" max="1000000" step="0.00000001" required />
          </label>
        </fieldset>
        <table class="hidden w-full table-fixed text-left text-sm sm:table">
          <thead><tr><th class="w-1/4"></th><th>{{ t('qqbot.activityOps.current') }}</th><th>{{ t('qqbot.activityOps.after') }}</th></tr></thead>
          <tbody>
            <tr v-for="row in preview" :key="row[0]" class="border-t dark:border-dark-700">
              <td v-for="(value,index) in row" :key="index" class="break-words py-2 pr-2">{{ value }}</td>
            </tr>
          </tbody>
        </table>
        <dl class="divide-y text-sm dark:divide-dark-700 sm:hidden">
          <div v-for="row in preview" :key="row[0]" class="space-y-1 py-2">
            <dt class="font-medium">{{ row[0] }}</dt>
            <dd class="flex items-baseline gap-2">
              <span class="shrink-0 text-gray-500">{{ row[1] }}</span>
              <span aria-hidden="true">→</span>
              <span><span class="sr-only">{{ t('qqbot.activityOps.after') }}</span>{{ row[2] }}</span>
            </dd>
          </div>
        </dl>
        <p class="text-sm text-gray-500">{{ t('qqbot.activityOps.preserved') }}</p>
        <label class="flex items-center gap-2"><input v-model="confirmed" type="checkbox" required />{{ t('qqbot.activityOps.confirm') }}</label>
        <div class="flex gap-3">
          <button type="submit" class="btn btn-primary" :disabled="!confirmed || applying">{{ t('qqbot.activityOps.apply') }}</button>
          <button type="button" class="btn btn-secondary" :disabled="applying" @click="refresh">{{ t('common.refresh') }}</button>
        </div>
      </form>
      <button v-else-if="error" class="btn btn-secondary" @click="refresh">{{ t('common.refresh') }}</button>
    </section>

    <section class="card space-y-4 p-5">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <h2 class="text-lg font-semibold">{{ t('qqbot.activityOps.report') }}</h2>
        <RouterLink :to="{ query: { tab: 'rewards' } }" class="text-primary-600">{{ t('qqbot.redemption.records') }}</RouterLink>
      </div>
      <form class="flex flex-wrap items-end gap-3" @submit.prevent="query">
        <label>{{ t('qqbot.activityOps.start') }}<input v-model="start" type="date" class="input mt-1 block" :max="end" required /></label>
        <label>{{ t('qqbot.activityOps.end') }}<input v-model="end" type="date" class="input mt-1 block" :min="start" required /></label>
        <button type="submit" class="btn btn-secondary" :disabled="loading">{{ t('qqbot.redemption.searchButton') }}</button>
      </form>
      <p v-if="reportError" role="alert" class="text-red-600">{{ reportError }}</p>
      <div v-if="report" class="overflow-x-auto">
        <table class="w-full whitespace-nowrap text-left text-sm">
          <thead><tr><th v-for="key in ['source', 'type', 'status', 'users', 'records', 'issued']" :key="key" class="p-2">{{ t('qqbot.activityOps.' + key) }}</th></tr></thead>
          <tbody>
            <tr v-for="row in report" :key="[row.source,row.type,row.status].join('-')" class="border-t dark:border-dark-700">
              <td class="p-2">{{ label('qqbot.activityOps.sources.', row.source) }}</td>
              <td class="p-2">{{ label('qqbot.redemption.types.', row.type) }}</td>
              <td class="p-2">{{ label('qqbot.redemption.statuses.', row.status) }}</td>
              <td class="p-2">{{ row.users }}</td><td class="p-2">{{ row.records }}</td>
              <td class="p-2">{{ row.type === 'balance' ? 'USD ' + row.amount : row.quantity }}</td>
            </tr>
            <tr v-if="!report.length"><td colspan="6" class="p-4 text-center text-gray-500">{{ t('qqbot.redemption.empty') }}</td></tr>
          </tbody>
        </table>
      </div>
    </section>

    <form v-if="current" class="card space-y-4 p-5" @submit.prevent="announce">
      <h2 class="text-lg font-semibold">{{ t('qqbot.activityOps.announcement') }}</h2>
      <p v-if="!current.groups.length" class="text-sm text-gray-500">{{ t('qqbot.activityOps.noGroups') }}</p>
      <fieldset v-else :disabled="sending" class="space-y-3">
        <select v-model="group" class="input" required :aria-label="t('qqbot.activityOps.group')">
          <option value="" disabled>{{ t('qqbot.activityOps.group') }}</option>
          <option v-for="id in current.groups" :key="id" :value="id">{{ id }}</option>
        </select>
        <textarea v-model="body" rows="4" required maxlength="2000" class="input w-full" :aria-label="t('qqbot.activityOps.announcement')" />
        <label class="flex items-center gap-2"><input v-model="sendConfirmed" type="checkbox" required />{{ t('qqbot.activityOps.confirmSend', { group: group || '—' }) }}</label>
        <button type="submit" class="btn btn-primary" :disabled="!sendConfirmed || !group || !body.trim()">{{ t('qqbot.activityOps.send') }}</button>
      </fieldset>
      <p v-if="sendError" role="alert" class="text-red-600">{{ sendError }}</p>
      <p v-if="sent" role="status" class="text-green-600">{{ t('qqbot.activityOps.sent', { group: sent }) }}</p>
    </form>
  </div>
</template>

<script setup lang="ts">
import { computed, onActivated, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { qqbotAPI, type QQActivityOverview, type QQRewardReportRow } from '@/api/qqcommunity'

const { t, te } = useI18n()
const emit = defineEmits<{ 'template-applied': [] }>()
const current = ref<QQActivityOverview>()
const template = ref<'light' | 'active'>('light')
const budget = ref<number | ''>('')
const confirmed = ref(false)
const applying = ref(false)
const error = ref(''), notice = ref('')
const group = ref(''), body = ref(''), sent = ref(''), sendError = ref('')
const sending = ref(false), sendConfirmed = ref(false)
const today = new Intl.DateTimeFormat('sv-SE', { timeZone: 'Asia/Shanghai' }).format(new Date())
const start = ref(today), end = ref(today)
const report = ref<QQRewardReportRow[]>()
const reportError = ref(''), loading = ref(false)
const label = (prefix: string, key: string) => te(prefix + key) ? t(prefix + key) : key
const state = (value: boolean) => t(value ? 'qqbot.activityOps.on' : 'qqbot.activityOps.off')
const preview = computed(() => {
  const c = current.value
  if (!c) return []
  const active = template.value === 'active'
  return [
    [t('qqbot.checkinTitle'), c.checkin ? 'USD ' + c.min + ' – ' + c.max : state(false), 'USD 0.01 – 0.05'],
    [t('qqbot.lotteryTitle'), state(c.lottery), state(active)],
    [t('qqbot.activityOps.ranking'), state(c.ranking), active ? t('qqbot.activityOps.prizes') : state(false)],
    [t('qqbot.activityOps.budget'), c.budget ?? t('qqbot.activityOps.unlimited'), budget.value || '—']
  ]
})
watch([template, budget], () => { confirmed.value = false })
watch([group, body], () => { sendConfirmed.value = false })
watch([start, end], () => { report.value = undefined })

async function refresh() {
  confirmed.value = false
  sendConfirmed.value = false
  current.value = undefined
  error.value = ''
  try {
    current.value = await qqbotAPI.activityOverview()
    budget.value = current.value.budget ?? ''
    if (!current.value.groups.includes(group.value)) group.value = ''
  } catch (e) { error.value = (e as Error).message }
}
async function apply() {
  if (!current.value || !confirmed.value || !budget.value || applying.value) return
  applying.value = true
  error.value = notice.value = ''
  try {
    await qqbotAPI.applyTemplate({ version: current.value.version, template: template.value, budget: budget.value, confirmed: true })
    emit('template-applied')
    notice.value = t('common.saved')
    await refresh()
  } catch (e) { error.value = (e as Error).message }
  finally { applying.value = false; confirmed.value = false }
}
async function query() {
  const from = start.value, to = end.value
  loading.value = true
  reportError.value = ''
  report.value = undefined
  try {
    const rows = await qqbotAPI.rewardReport(from, to)
    if (start.value === from && end.value === to) report.value = rows
  } catch (e) { reportError.value = (e as Error).message }
  finally { loading.value = false }
}
async function announce() {
  if (!sendConfirmed.value || sending.value) return
  sending.value = true
  sendError.value = sent.value = ''
  try {
    await qqbotAPI.announce(group.value, body.value.trim(), true)
    sent.value = group.value
    body.value = ''
  } catch (e) { sendError.value = (e as Error).message }
  finally { sending.value = false; sendConfirmed.value = false }
}
onActivated(() => {
  if (!applying.value && !sending.value) void refresh()
  if (!loading.value) void query()
})
</script>
