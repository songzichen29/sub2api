<template>
  <AppLayout>
    <div class="workspace-page qq-workspace space-y-5">
      <p v-if="error" role="alert" class="text-red-600 dark:text-red-300">{{ error }}</p>
      <form v-if="overview" class="card space-y-4 p-5" @submit.prevent="save">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <h1>{{ t('activities.paidToday') }} · {{ overview.day }}</h1>
          <span class="text-xl font-semibold tabular-nums">{{ rewardUSD(overview.reward_amount) }}</span>
        </div>
        <p v-if="overview.reward_alert" class="text-amber-700 dark:text-amber-300">{{ t('qqbot.workspace.budgetExceeded') }}</p>
        <div class="grid gap-4 sm:grid-cols-2">
          <label>{{ t('qqbot.workspace.rewardBudget') }}<input v-model.number="budget" type="number" min="0" max="1000000" step="0.00000001" class="input mt-1" /></label>
          <label>{{ t('qqbot.workspace.rewardAlert') }}<input v-model.number="alert" required type="number" min="0" max="1000000" step="0.00000001" class="input mt-1" /></label>
        </div>
        <p class="text-sm text-gray-500 dark:text-dark-300">{{ t('activities.budgetHelp') }}</p>
        <div class="flex flex-wrap items-center justify-between gap-3">
          <RouterLink class="text-primary-600 dark:text-primary-300" to="/admin/activities?tab=rewards">{{ t('qqbot.workspace.pendingRewards') }} · {{ overview.pending_rewards }}</RouterLink>
          <button class="btn btn-primary" :disabled="saving">{{ t('common.save') }}</button>
        </div>
      </form>
      <QQActivityStats />
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import AppLayout from '@/components/layout/AppLayout.vue'
import QQActivityStats from '@/components/admin/qqbot/QQActivityStats.vue'
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminActivitiesAPI, type ActivityOverview } from '@/api/activities'
import { rewardUSD } from '@/components/user/activities/format'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
const { t } = useI18n()
const app = useAppStore()
const overview = ref<ActivityOverview>()
const budget = ref<number | ''>('')
const alert = ref(0)
const saving = ref(false)
const error = ref('')
async function load() {
  try {
    overview.value = await adminActivitiesAPI.overview()
    budget.value = overview.value.reward_budget_daily ?? ''
    alert.value = overview.value.reward_alert_daily
    error.value = ''
  } catch (e) {
    error.value = extractApiErrorMessage(e, t('common.error'))
  }
}
async function save() {
  if (!overview.value || saving.value) return
  saving.value = true
  try {
    await adminActivitiesAPI.saveBudget({ version: overview.value.version, reward_budget_daily: budget.value === '' ? null : budget.value, reward_alert_daily: alert.value })
    app.showSuccess(t('common.saved'))
    await load()
  } catch (e) {
    error.value = extractApiErrorMessage(e, t('common.error'))
  } finally {
    saving.value = false
  }
}
onMounted(load)
</script>
