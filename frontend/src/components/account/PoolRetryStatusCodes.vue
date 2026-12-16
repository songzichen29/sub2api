<template>
  <div class="mt-3">
    <div class="mb-1 flex flex-wrap items-center justify-between gap-2">
      <span class="input-label mb-0">{{ t('admin.accounts.poolModeRetryStatusCodes') }}</span>
      <label class="flex items-center gap-2 text-xs text-gray-600 dark:text-gray-300">
        <input type="checkbox" :checked="input === null" @change="input = input === null ? '' : null" />
        {{ t('admin.accounts.poolModeRetryStatusCodesOff') }}
      </label>
    </div>
    <template v-if="input !== null">
      <input
        v-model="input"
        type="text"
        class="input"
        :aria-label="t('admin.accounts.poolModeRetryStatusCodes')"
        :aria-invalid="invalid"
        placeholder="401, 403, 429"
      />
      <p v-if="invalid" role="alert" class="mt-1 text-xs text-red-600 dark:text-red-400">
        {{ t('admin.accounts.poolModeRetryStatusCodesInvalid') }}
      </p>
      <p v-else class="mt-1 text-xs text-gray-500 dark:text-gray-400">
        {{ t('admin.accounts.poolModeRetryStatusCodesHint', { default: '401, 403, 429' }) }}
      </p>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { parsePoolRetryCodes } from './poolRetryCodes'

const { t } = useI18n()
const input = defineModel<string | null>({ required: true })
const invalid = computed(() => parsePoolRetryCodes(input.value) === null)
</script>
