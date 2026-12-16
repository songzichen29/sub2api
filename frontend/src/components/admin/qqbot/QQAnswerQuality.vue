<template>
  <section class="card mt-4 space-y-4 p-5">
    <div class="flex items-center justify-between gap-3">
      <h2 class="font-semibold">{{ tr('title') }}</h2>
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="refresh">
        {{ tr('refresh') }}
      </button>
    </div>
    <p v-if="error" class="text-sm text-red-600" role="alert">{{ error }}</p>
    <details>
      <summary class="cursor-pointer font-medium">{{ tr('feedback') }} ({{ data.feedback.length }})</summary>
      <p v-if="!data.feedback.length" class="py-3 text-sm text-gray-500">{{ tr('noFeedback') }}</p>
      <div class="max-h-80 divide-y overflow-auto dark:divide-dark-600">
        <div v-for="(item, index) in data.feedback" :key="index" class="space-y-2 py-3 text-sm">
          <p>
            {{ labels[item.group_id] || item.group_id }} · {{ new Date(item.updated_at).toLocaleString() }} ·
            <strong>{{ item.reason }}</strong>
          </p>
          <p class="break-words">{{ item.question }}</p>
          <p class="whitespace-pre-wrap break-words text-gray-600 dark:text-gray-300">{{ item.answer }}</p>
          <button
            type="button"
            class="btn btn-secondary"
            @click="
              draft = { group_id: item.group_id, question: item.question, expected: 'chat', keyword: '' }
            "
          >
            {{ tr('draft') }}
          </button>
        </div>
      </div>
    </details>
    <h3 class="font-medium">{{ tr('tests') }}</h3>
    <fieldset class="grid gap-3 text-sm sm:grid-cols-2" :disabled="busy">
      <label
        >{{ tr('group')
        }}<select v-model="draft.group_id" class="input">
          <option v-for="id in groups" :key="id" :value="id">{{ labels[id] || id }}</option>
        </select></label
      >
      <label
        >{{ tr('expected')
        }}<select v-model="draft.expected" class="input" @change="draft.keyword = ''">
          <option v-for="r in ['chat', 'business', 'drop']" :key="r" :value="r">{{ tr(r) }}</option>
        </select></label
      >
      <label class="sm:col-span-2"
        >{{ tr('question')
        }}<textarea v-model.trim="draft.question" rows="2" maxlength="6000" class="input" />
      </label>
      <label v-if="draft.expected === 'chat'"
        >{{ tr('keyword') }}<input v-model.trim="draft.keyword" maxlength="255" class="input"
      /></label>
      <button
        type="button"
        :disabled="!draft.question || !groups.includes(draft.group_id)"
        class="btn btn-primary self-end justify-self-start"
        @click="add"
      >
        {{ tr('add') }}
      </button>
      <p class="text-gray-600 dark:text-gray-300 sm:col-span-2">{{ tr('hint') }}</p>
    </fieldset>
    <p v-if="!data.cases.length" class="text-sm text-gray-500">{{ tr('noCases') }}</p>
    <div
      v-for="item in data.cases"
      :key="item.id"
      class="space-y-2 border-t pt-3 text-sm dark:border-dark-600"
    >
      <div class="flex flex-wrap items-center gap-2">
        <strong
          :class="{
            'text-green-600': item.status === 'passed',
            'text-red-600': ['failed', 'error'].includes(item.status)
          }"
          >{{ tr(item.status) }}</strong
        >
        <span
          >{{ labels[item.group_id] || item.group_id }} · {{ tr('expected') }}: {{ tr(item.expected) }}
          {{ item.keyword }}</span
        >
        <span v-if="item.model_route">{{ item.model_route }}</span>
        <span v-if="item.actual">{{ tr('actual') }}: {{ tr(item.actual) }}</span>
      </div>
      <p class="break-words">{{ item.question }}</p>
      <p v-if="item.answer" class="whitespace-pre-wrap break-words">{{ item.answer }}</p>
      <button
        type="button"
        class="btn btn-secondary mr-2"
        :disabled="busy || pending(item.status)"
        @click="run(item.id, !!item.keyword)"
      >
        {{ tr(item.keyword ? 'testAnswer' : 'run') }}
      </button>
      <button
        type="button"
        class="text-red-600"
        :disabled="busy || pending(item.status)"
        @click="remove(item.id)"
      >
        {{ tr('remove') }}
      </button>
    </div>
  </section>
</template>
<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import { qqbotAPI, type AnswerQuality } from '@/api/qqcommunity'
import { extractApiErrorMessage } from '@/utils/apiError'

const props = defineProps<{ groups: string[]; labels: Record<string, string> }>()
const { t } = useI18n()
const tr = (key: string) => t('qqbot.quality.' + key)
const data = ref<AnswerQuality>({ feedback: [], cases: [] })
const draft = ref({ group_id: props.groups[0] ?? '', question: '', expected: 'chat', keyword: '' })
const busy = ref(false)
const error = ref('')
const pending = (status: string) => ['queued', 'running'].includes(status)
async function request(action?: () => Promise<unknown>) {
  busy.value = true
  error.value = ''
  try {
    if (action) await action()
    data.value = await qqbotAPI.answerQuality()
  } catch (e) {
    error.value = extractApiErrorMessage(e, tr('saveFail'))
  } finally {
    busy.value = false
  }
}
function refresh() {
  void request()
}
function add() {
  void request(async () => {
    await qqbotAPI.addReview(draft.value)
    draft.value.question = ''
    draft.value.keyword = ''
  })
}
function run(id: number, paid: boolean) {
  if (paid && !window.confirm(tr('confirm'))) return
  void request(() => qqbotAPI.runReview(id))
}
function remove(id: number) {
  if (window.confirm(tr('removeConfirm'))) void request(() => qqbotAPI.removeReview(id))
}
onMounted(refresh)
const timer = window.setInterval(() => {
  if (!busy.value && !error.value && data.value.cases.some((item) => pending(item.status))) refresh()
}, 5000)
onBeforeUnmount(() => window.clearInterval(timer))
</script>
