<template>
  <div class="quality-answer overflow-auto leading-6">
    <p v-if="result.candy" class="mb-2 font-semibold text-gray-900 dark:text-gray-100" data-final-answer>{{ result.candy.final_answer === null ? t('modelQuality.noFinalAnswer') : t('modelQuality.candyFinalAnswer', { count: result.candy.final_answer }) }}</p>
    <div v-html="answerHTML" />
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import DOMPurify from 'dompurify'
import { marked } from 'marked'
import type { QualityRun } from '@/api/modelQuality'

const props = defineProps<{ result: NonNullable<QualityRun['result']> }>()
const { t } = useI18n()
const answerHTML = computed(() => DOMPurify.sanitize(marked.parse(props.result.candy?.proof ?? props.result.answer ?? '', { async: false, breaks: true }), {
  ALLOWED_TAGS: ['p', 'br', 'strong', 'em', 'ul', 'ol', 'li', 'pre', 'code', 'blockquote', 'h1', 'h2', 'h3', 'h4', 'table', 'thead', 'tbody', 'tr', 'th', 'td', 'hr'],
  ALLOWED_ATTR: [],
}))
</script>

<style scoped>
.quality-answer :deep(p + p), .quality-answer :deep(ul), .quality-answer :deep(ol) { margin-top: .5rem; }
.quality-answer :deep(ul), .quality-answer :deep(ol) { padding-left: 1rem; list-style: revert; }
.quality-answer :deep(pre) { white-space: pre-wrap; overflow-wrap: anywhere; }
.quality-answer :deep(h1), .quality-answer :deep(h2), .quality-answer :deep(h3) { font-size: inherit; font-weight: 600; }
.quality-answer { overflow-wrap: anywhere; }
.quality-answer :deep(table) { margin-block: .5rem; font-size: inherit; }
.quality-answer :deep(table :is(th, td)) { padding: .2rem .4rem; text-align: left; border-bottom: 1px solid rgb(148 163 184 / .3); }
.quality-answer :deep(th) { white-space: nowrap; }
</style>
