<template>
  <div class="space-y-6">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <p class="text-sm text-gray-500 dark:text-gray-400">{{ t('checkin.configHelp') }}</p>
      <a href="/checkin" target="_blank" rel="noopener" class="btn btn-secondary">{{ t('checkin.openPage') }}</a>
    </div>
    <p v-if="error" role="alert" class="rounded-lg bg-red-50 p-4 text-red-700 dark:bg-red-950">{{ error }}</p>
    <p v-if="notice" role="status" class="rounded-lg bg-green-50 p-4 text-green-700 dark:bg-green-950">{{ notice }}</p>
    <p v-if="dirty" class="text-sm text-amber-700">{{ t('qqbot.workspace.unsaved') }}</p>
    <form v-if="form" class="card space-y-5 p-6" @submit.prevent="save">
      <label class="flex items-center gap-2"><input v-model="form.enabled" type="checkbox" />{{ t('qqbot.enableCheckin') }}</label>
      <div class="grid gap-4 sm:grid-cols-2">
        <label class="space-y-1">{{ t('qqbot.minAmount') }}<input v-model.number="form.min_amount" data-testid="min-amount" type="number" min="0" max="1000" step="0.00000001" required class="input" /></label>
        <label class="space-y-1">{{ t('qqbot.maxAmount') }}<input v-model.number="form.max_amount" data-testid="max-amount" type="number" min="0" max="1000" step="0.00000001" required class="input" /></label>
      </div>
      <QQBotCheckinEligibility v-if="form.eligibility" v-model="form.eligibility" :disabled="busy" />
      <QQBotCheckinEligibility v-if="form.counting_eligibility" v-model="form.counting_eligibility" :disabled="busy" counting />
      <fieldset class="space-y-3 rounded-lg border p-4 dark:border-dark-700" :disabled="busy">
        <legend class="font-medium">{{ t('qqbot.growth.streakTitle') }}</legend>
        <p class="text-sm text-gray-500">{{ t('qqbot.growth.streakHelp') }}</p>
        <div class="grid gap-4 sm:grid-cols-2">
          <label class="block space-y-1">{{ t('qqbot.growth.streakDays') }}<input v-model.number="form.streak_days" data-testid="streak-days" type="number" min="1" max="3650" step="1" required class="input" /></label>
        </div>
        <QQBotGrowthRewardFields v-model="form.streak_reward" prefix="streak" />
      </fieldset>
      <p class="rounded-lg bg-gray-50 p-4 text-sm dark:bg-dark-800">{{ t('qqbot.checkinRangeHelp') }}</p>
      <p class="text-sm text-gray-500">{{ t('qqbot.checkinCommand') }}</p>
      <button type="submit" class="btn btn-primary" :disabled="busy">{{ t('common.save') }}</button>
    </form>
    <p v-else-if="!error">{{ t('common.loading') }}</p>
  </div>
</template>
<script setup lang="ts">
import QQBotCheckinEligibility from './QQBotCheckinEligibility.vue'
import { validCheckinEligibility } from './checkinEligibility'
import { useQQDraft } from './useQQDraft'
import { inject, onMounted, ref, watch, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { QQCheckinConfig } from '@/api/qqcommunity'
import { loadCheckinConfig, saveCheckinSettings } from './checkinSettings'
import QQBotGrowthRewardFields from './QQBotGrowthRewardFields.vue'
import { validGrowthReward } from './growthReward'
const { t } = useI18n()
const form = ref<QQCheckinConfig | null>(null)
const { dirty, markSaved } = useQQDraft(form)
const busy = ref(false)
const error = ref('')
const notice = ref('')
async function save() {
  if (!form.value || busy.value) return
  error.value = ''; notice.value = ''
  if (!Number.isFinite(form.value.min_amount) || !Number.isFinite(form.value.max_amount) || form.value.min_amount > form.value.max_amount) { error.value = t('qqbot.invalidRange'); return }
  if (!validCheckinEligibility(form.value.eligibility) || !validCheckinEligibility(form.value.counting_eligibility)) {
    error.value = t('qqbot.eligibility.invalid')
    return
  }
  if (!Number.isInteger(form.value.streak_days) || form.value.streak_days < 1 || form.value.streak_days > 3650) {
    error.value = t('qqbot.growth.invalidStreakDays')
    return
  }
  if (!validGrowthReward(form.value.streak_reward)) {
    error.value = t('qqbot.growth.invalidReward')
    return
  }
  busy.value = true
  try { form.value = await saveCheckinSettings(form.value); markSaved(); notice.value = t('common.saved') }
  catch (e) { error.value = (e as Error).message || t('common.error') }
  finally { busy.value = false }
}
async function load() {
  if (dirty.value) return
  try {
    const saved = await loadCheckinConfig()
    if (dirty.value) return
    form.value = saved
    markSaved()
    error.value = ''
    notice.value = ''
  } catch (e) { error.value = (e as Error).message || t('common.error') }
}
const templateRevision = inject<Ref<number>>('qqActivityTemplateRevision')
if (templateRevision) watch(templateRevision, load)
onMounted(load)
</script>
