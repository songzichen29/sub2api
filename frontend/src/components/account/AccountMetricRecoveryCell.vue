<template>
  <div class="w-fit min-w-[14rem] text-xs tabular-nums">
    <button
      type="button"
      class="block w-full rounded text-left text-gray-600 hover:text-primary-600 focus-visible:ring-2 dark:text-dark-300 dark:hover:text-primary-400"
      :title="t('admin.accounts.metricRecovery.configure')"
      @click.stop="$emit('configure')"
    >
      <span v-if="loading && !status">{{ t('common.loading') }}</span>
      <span v-else-if="error && !status" class="text-rose-600 dark:text-rose-300">{{ t('admin.accounts.metricRecovery.loadFailed') }}</span>
      <template v-else-if="status">
        <span class="flex items-center justify-between gap-3 whitespace-nowrap">
          <span v-if="status.metrics_available && !error" class="text-primary-600 dark:text-primary-400">{{ t('admin.accounts.metricRecovery.lastHour') }}</span>
          <span :class="status.monitor.paused ? 'text-amber-700 dark:text-amber-300' : 'text-gray-500 dark:text-dark-400'" :title="status.monitor.reason">{{ stateLabel }}</span>
        </span>
        <template v-if="status.metrics_available">
          <span class="mt-1 flex justify-between gap-3 whitespace-nowrap">
            <span v-for="item in metrics" :key="item.label" :title="t('admin.accounts.metricRecovery.samples', { count: item.count })">
              <span class="block text-gray-500 dark:text-dark-400">{{ t('admin.accounts.metricRecovery.' + item.label) }}</span>
              <span class="font-medium">{{ item.value }}</span>
            </span>
          </span>
          <span v-if="error" class="block text-rose-600 dark:text-rose-300">{{ t('admin.accounts.metricRecovery.loadFailed') }}</span>
        </template>
        <span v-else-if="error" class="block text-rose-600 dark:text-rose-300">{{ t('admin.accounts.metricRecovery.loadFailed') }}</span>
        <span v-else class="block text-gray-400">{{ t('admin.accounts.metricRecovery.unavailable') }}</span>
      </template>
      <span v-else>{{ t('admin.accounts.metricRecovery.configure') }}</span>
    </button>
    <template v-if="status?.metrics_available">
      <span v-if="status.recent_requests_unavailable" class="block pt-1 text-rose-600 dark:text-rose-300">{{ t('admin.accounts.metricRecovery.recentFailed') }}</span>
      <div v-else-if="timeline.length" class="mt-1 flex items-center gap-2" :title="t('admin.accounts.metricRecovery.recentHint')">
        <div class="flex" role="group" :aria-label="t('admin.accounts.metricRecovery.recentHint')">
          <button
            v-for="(item, index) in timeline"
            :key="index"
            type="button"
            class="group flex h-7 w-[15px] items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:ring-primary-500"
            :title="summary(item)"
            :aria-label="summary(item)"
            aria-haspopup="dialog"
            @click.stop="selected = item"
          >
            <span
              class="h-5 w-2 rounded-sm transition-transform group-hover:scale-y-125"
              :class="item.status_code >= 400 ? 'bg-rose-500 dark:bg-rose-400' : 'bg-emerald-500 dark:bg-emerald-400'"
            />
          </button>
        </div>
        <time class="ml-auto text-gray-500 dark:text-dark-400">{{ time(timeline[timeline.length - 1].created_at) }}</time>
      </div>
      <span v-else class="block pt-1 text-gray-500 dark:text-dark-400">{{ t('admin.accounts.metricRecovery.noRecent') }}</span>
    </template>
    <BaseDialog v-if="selected" :show="true" :title="t('admin.accounts.metricRecovery.detail')" width="narrow" @close="selected = null">
      <div class="flex items-center justify-between text-sm">
        <strong :class="selected.status_code >= 400 ? 'text-rose-600 dark:text-rose-400' : 'text-emerald-600 dark:text-emerald-400'">HTTP {{ selected.status_code }}</strong>
        <time>{{ new Date(selected.created_at).toLocaleString() }}</time>
      </div>
      <dl class="mt-4 space-y-3 text-sm">
        <div v-for="field in details" :key="field.label" class="flex justify-between gap-4">
          <dt class="shrink-0 text-gray-500 dark:text-dark-400">{{ t('admin.accounts.metricRecovery.' + field.label) }}</dt>
          <dd class="break-all text-right font-mono">{{ field.value }}</dd>
        </div>
      </dl>
    </BaseDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import type { AccountPerformanceStatus, AccountRecentRequest } from '@/types'
const props = defineProps<{ status?: AccountPerformanceStatus; loading?: boolean; error?: boolean }>()
defineEmits<{ configure: [] }>()
const { t } = useI18n()
const stateLabel = computed(() => {
  const monitor = props.status?.monitor
  const key = monitor?.paused ? (monitor.trial_started_at ? 'trial' : 'paused') : monitor?.config.enabled ? 'active' : 'notEnabled'
  return t(`admin.accounts.metricRecovery.${key}`)
})
const rate = (value?: number | null) => value == null ? '—' : `${(value * 100).toFixed(1)}%`
const ms = (value?: number | null) => value == null ? '—' : `${Math.round(value)} ms`
const selected = ref<AccountRecentRequest | null>(null)
const timeline = computed(() => [...(props.status?.recent_requests ?? [])].reverse())
const time = (at: string) => new Date(at).toLocaleTimeString([], { hour12: false })
const summary = (item: AccountRecentRequest) => `${time(item.created_at)} · ${item.model} · HTTP ${item.status_code} · ${ms(item.duration_ms)}`
const metrics = computed(() => {
  const m = props.status?.metrics
  return [
    { label: 'successShort', count: (m?.success_samples ?? 0) + (m?.error_samples ?? 0), value: rate(m?.success_rate) },
    { label: 'cacheShort', count: m?.cache_samples ?? 0, value: rate(m?.cache_rate) },
    { label: 'ttftShort', count: m?.ttft_samples ?? 0, value: ms(m?.average_ttft_ms) },
    { label: 'durationShort', count: m?.duration_samples ?? 0, value: ms(m?.average_duration_ms) }
  ]
})
const details = computed(() => {
  const item = selected.value!
  return [
    { label: 'model', value: item.model || '—' },
    { label: 'requestId', value: item.request_id || '—' },
    { label: 'ttftShort', value: ms(item.first_token_ms) },
    { label: 'durationShort', value: ms(item.duration_ms) },
    { label: 'input', value: item.input_tokens },
    { label: 'output', value: item.output_tokens },
    { label: 'phase', value: item.phase },
    { label: 'errorType', value: item.error_type }
  ].filter(field => field.value != null)
})
</script>
