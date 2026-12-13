<template>
  <span v-if="stats && rates" class="inline-flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5 text-xs tabular-nums text-gray-500 dark:text-gray-400" :title="t('modelQuality.successRateHint', { ...stats, ...rates })" data-quality-success-rate>
    <span>{{ t(candy ? 'modelQuality.accuracy24h' : 'modelQuality.last24hRate') }}
      <strong class="font-semibold text-primary-600 dark:text-primary-400">{{ rates.accuracy }}</strong>
    </span>
    <span>{{ t('modelQuality.samples', { count: rates.valid }) }}</span>
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { QualityStats } from '@/api/modelQuality'
import { qualityRates } from './qualityPresentation'

const props = defineProps<{ stats?: QualityStats; candy: boolean }>()
const rates = computed(() => props.stats && qualityRates(props.stats))
const { t } = useI18n()
</script>
