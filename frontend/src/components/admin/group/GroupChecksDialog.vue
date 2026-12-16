<template>
  <BaseDialog :show="true" width="wide" :title="group.name + ' · ' + tr('title')" @close="emit('close')">
    <div class="mb-5 flex flex-wrap items-center gap-2">
      <button
        v-for="name in tabs"
        :key="name"
        type="button"
        class="btn btn-sm"
        :class="tab === name ? 'btn-primary' : 'btn-secondary'"
        :aria-pressed="tab === name"
        @click="tab = name"
      >
        {{ tr(name) }}
      </button>
      <button class="btn btn-secondary ml-auto" :disabled="busy" @click="load()">{{ tr('refresh') }}</button>
    </div>
    <p v-if="error" role="alert" class="mb-3 text-sm text-red-600">{{ error }}</p>
    <fieldset v-if="data" :disabled="busy" class="min-w-0 space-y-4">
      <div v-if="tab === 'routing'" class="space-y-4">
        <label class="flex items-center gap-2 font-medium"
          ><input v-model="enabled" type="checkbox" />{{ tr('enable') }}</label
        >
        <p class="text-sm text-gray-600 dark:text-gray-300">{{ tr('help') }}</p>
        <p v-if="detached" class="text-sm text-amber-600">{{ tr('missing') }}</p>
        <div class="max-h-80 divide-y overflow-auto dark:divide-dark-600">
          <label v-for="a in data.members" :key="a.id" class="flex items-center justify-between gap-3 py-2">
            <span class="truncate text-sm">#{{ a.id }} · {{ a.name }}</span>
            <select v-model="ranks[a.id]" class="input max-w-44">
              <option :value="0">{{ tr('unlisted') }}</option>
              <option v-for="n in 10" :key="n" :value="n">{{ t('admin.pool.tier', { n }) }}</option>
            </select>
          </label>
        </div>
        <button
          class="btn btn-primary"
          :disabled="enabled && !tiers.length"
          @click="save(() => api.routing(enabled, tiers))"
        >
          {{ tr('save') }}
        </button>
      </div>
      <div v-if="tab === 'checks'" class="space-y-4">
        <form class="space-y-3" @submit.prevent="save(() => api.add({ ...check, bank: useBank ? JSON.stringify(bank) : undefined }, selected))">
          <label class="flex items-center gap-2"><input v-model="useBank" type="checkbox" />{{ tr('bank') }}</label>
          <div v-if="useBank" class="space-y-3 rounded-lg bg-gray-50 p-3 dark:bg-dark-800">
            <div class="flex flex-wrap gap-4">
              <label v-for="family in ['candy', 'state', 'instructions']" :key="family" class="flex items-center gap-2">
                <input v-model="bank.families" type="checkbox" :value="family" />{{ tr(family) }}
              </label>
            </div>
            <div class="grid grid-cols-2 gap-3">
              <label>{{ tr('samples') }}<input v-model.number="bank.samples" class="input" type="number" min="1" max="5" required /></label>
              <label>{{ tr('requiredPasses') }}<input v-model.number="bank.required_passes" class="input" type="number" min="1" :max="bank.samples" required /></label>
            </div>
            <div v-for="(question, index) in bank.questions" :key="question.key" class="space-y-2">
              <textarea v-model.trim="question.prompt" class="input" :placeholder="tr('prompt')" required />
              <div class="flex gap-2">
                <input v-model.trim="question.expected" class="input min-w-0" :placeholder="tr('expected')" required />
                <select v-model="question.match" class="input max-w-36">
                  <option value="exact">{{ tr('exact') }}</option>
                  <option value="number">{{ tr('number') }}</option>
                </select>
                <button type="button" class="btn btn-secondary" @click="bank.questions.splice(index, 1)">{{ t('common.delete') }}</button>
              </div>
            </div>
            <div class="flex flex-wrap items-center gap-3">
              <button type="button" class="btn btn-secondary" :disabled="bank.questions.length >= 50" @click="addQuestion">{{ tr('addQuestion') }}</button>
              <label class="flex items-center gap-2"><input v-model="bank.ordered" type="checkbox" />{{ tr('ordered') }}</label>
            </div>
          </div>
          <label class="block"
            >{{ tr('model') }}<input v-model.trim="check.model" class="input" maxlength="100" required
          /></label>
          <div class="grid gap-3 sm:grid-cols-3">
            <label
              >{{ tr('interval') }} ({{ tr('minutes') }})<input
                v-model.number="check.interval_minutes"
                class="input"
                type="number"
                min="1"
                max="1440"
                required
            /></label>
            <label
              >{{ tr('cooldown') }} ({{ tr('minutes') }})<input
                v-model.number="check.cooldown_minutes"
                class="input"
                type="number"
                min="1"
                max="1440"
                required
            /></label>
            <label
              >{{ tr('recovery')
              }}<input
                v-model.number="check.recovery_passes"
                class="input"
                type="number"
                min="1"
                max="10"
                required
            /></label>
          </div>
          <div class="max-h-36 space-y-1 overflow-auto">
            <p v-if="!data.members.length">{{ tr('noMembers') }}</p>
            <label v-for="a in data.members" :key="a.id" class="flex items-center gap-2 text-sm">
              <input v-model="selected" type="checkbox" :value="a.id" /> #{{ a.id }} · {{ a.name }}
            </label>
          </div>
          <label class="flex items-center gap-2"
            ><input v-model="check.auto_isolate" type="checkbox" />{{ tr('isolate') }}</label
          >
          <p class="text-sm text-gray-600 dark:text-gray-300">{{ tr('warning') }}</p>
          <button class="btn btn-primary" :disabled="!selected.length">{{ tr('add') }}</button>
        </form>
        <div
          v-for="job in data.checks"
          :key="job.id"
          class="flex flex-wrap items-center gap-2 border-t py-2 text-sm dark:border-dark-600"
        >
          <div class="mr-auto">
            <div class="break-all font-medium">{{ accountName(job.account_id) }} · {{ job.model }}</div>
            <div>
              {{ job.interval_minutes }} {{ tr('minutes') }} · {{ tr('nextRun') }} {{ time(job.next_run) }}
            </div>
            <strong :class="job.blocked ? 'text-red-600' : 'text-gray-500'">{{
              tr(job.blocked ? 'blocked' : job.auto_isolate ? 'auto' : 'monitor')
            }}</strong>
            <span v-if="job.blocked"> · {{ job.passes }} / {{ job.recovery_passes }}</span>
          </div>
          <button v-if="job.blocked" class="btn btn-secondary" @click="save(() => api.release(job.id))">
            {{ tr('release') }}
          </button>
          <button class="btn btn-secondary" @click="remove(job.id)">{{ tr('remove') }}</button>
        </div>
      </div>
      <form v-if="tab === 'probe'" class="space-y-4" @submit.prevent="save(() => api.probe(probe))">
        <p v-if="data.probe" class="text-sm">
          {{ tr('active') }} · {{ tr('nextRun') }} {{ time(data.probe.next_run) }}
        </p>
        <label class="block"
          >{{ tr('model') }}<input v-model.trim="probe.model" class="input" required maxlength="100"
        /></label>
        <div class="grid gap-3 sm:grid-cols-2">
          <label
            >{{ tr('window') }} ({{ tr('minutes') }})<input
              v-model.number="probe.idle_window_minutes"
              type="number"
              class="input"
              min="1"
              max="1440"
              required
          /></label>
          <label
            >{{ tr('minRequests')
            }}<input v-model.number="probe.min_requests" type="number" class="input" min="1" required
          /></label>
          <label
            >{{ tr('duration') }} ({{ tr('minutes') }})<input
              v-model.number="probe.duration_minutes"
              type="number"
              class="input"
              min="1"
              max="1440"
              required
          /></label>
          <label
            >{{ tr('spacing') }} ({{ tr('seconds') }})<input
              v-model.number="probe.interval_seconds"
              type="number"
              class="input"
              min="15"
              max="86400"
              required
          /></label>
        </div>
        <p class="text-sm text-gray-600 dark:text-gray-300">{{ tr('probeHelp') }}</p>
        <button class="btn btn-primary">{{ tr('save') }}</button>
        <button v-if="data.probe" type="button" class="btn btn-secondary ml-3" @click="save(api.stop)">
          {{ tr('stop') }}
        </button>
      </form>
      <form v-if="tab === 'budget'" class="space-y-4" @submit.prevent="save(() => api.budget(data!.budget))">
        <h3 class="font-semibold">{{ tr('usageToday') }}</h3>
        <div v-if="data.usage.length" class="max-h-52 overflow-auto">
          <table class="w-full whitespace-nowrap text-right text-sm">
            <thead><tr>
              <th class="text-left">{{ tr('scope') }}</th>
              <th v-for="key in ['requests', 'tokens', 'reserved', 'estimate', 'unpriced']" :key="key" class="px-2">{{ tr(key) }}</th>
            </tr></thead>
            <tbody><tr v-for="row in data.usage" :key="String(row.judge) + row.account_id" class="border-t dark:border-dark-700">
              <td class="py-2 text-left">{{ row.account_id ? accountName(row.account_id) : tr(row.judge ? 'judgeTotal' : 'checkTotal') }}</td>
              <td class="px-2">{{ row.requests }}</td><td class="px-2">{{ row.tokens.toLocaleString() }}</td>
              <td class="px-2">{{ row.unknown_requests }}</td>
              <td class="px-2">{{ row.estimated_usd }}</td><td class="px-2">{{ row.unpriced_requests }}</td>
            </tr></tbody>
          </table>
        </div>
        <p v-else class="text-sm text-gray-500">{{ tr('empty') }}</p>
        <p class="text-sm text-gray-500">{{ tr('budgetHint') }} {{ tr('estimateHint') }}</p>
        <div class="flex flex-wrap gap-4">
          <label class="flex items-center gap-2"><input v-model="data.budget.budget_enabled" type="checkbox" />{{ tr('enableBudget') }}</label>
          <label class="flex items-center gap-2"><input v-model="data.budget.dynamic_enabled" type="checkbox" />{{ tr('enableDynamic') }}</label>
          <label class="flex items-center gap-2"><input v-model="data.budget.visual_review" type="checkbox" />{{ tr('visual') }}</label>
        </div>
        <div class="grid gap-3 sm:grid-cols-2">
          <label v-for="key in budgetFields" :key="key">{{ tr(key) }}<input v-model.number="data.budget[key]" class="input" type="number" min="0" required /></label>
        </div>
        <button class="btn btn-primary">{{ tr('save') }}</button>
      </form>
      <div v-if="tab === 'history'" class="divide-y text-sm dark:divide-dark-600">
        <p v-if="!data.history.length">{{ tr('empty') }}</p>
        <div v-for="(item, index) in data.history" :key="index" class="space-y-1 py-2">
          <div class="flex flex-wrap gap-2">
            <strong>{{ tr(item.kind === 'probe' ? 'probe' : 'checks') }}</strong>
            <span v-if="item.account_id">{{ accountName(item.account_id) }}</span>
            <span class="break-all">{{ item.model }}</span>
            <time class="ml-auto">{{ time(item.created_at) }}</time>
          </div>
          <div>{{ tr(item.verdict) }} · {{ item.detail }} · {{ item.latency_ms }} ms · {{ item.tokens || '—' }} tokens</div>
          <details v-if="item.answers">
            <summary class="cursor-pointer">{{ tr('showAnswers') }}</summary>
            <div v-for="(answer, i) in answers(item.answers)" :key="i" class="mt-2 space-y-1 break-words">
              <p>{{ answer.prompt }}</p>
              <p>{{ tr('expected') }}: {{ answer.expected }} · {{ tr(answer.verdict) }}</p>
              <pre class="max-h-48 overflow-auto whitespace-pre-wrap">{{ answer.answer }}</pre>
            </div>
          </details>
        </div>
      </div>
    </fieldset>
    <p v-if="busy" role="status">{{ t('common.loading') }}</p>
  </BaseDialog>
</template>
<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { groupChecks, type Operations } from '@/api/admin/groupChecks'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'

const props = defineProps<{ group: { id: number; name: string } }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const tr = (key: string) => t('admin.pool.' + key)
const api = groupChecks(props.group.id)
const app = useAppStore()
const tabs = ['routing', 'checks', 'probe', 'budget', 'history']
const tab = ref('routing')
const data = ref<Operations>()
const busy = ref(false)
const error = ref('')
const selected = ref<number[]>([])
const enabled = ref(false)
const ranks = ref<Record<number, number>>({})
const budgetFields = ['daily_requests', 'daily_tokens', 'account_daily_requests', 'account_daily_tokens',
  'judge_daily_requests', 'judge_daily_tokens', 'token_reservation', 'healthy_rounds', 'healthy_base_seconds', 'healthy_max_seconds'] as const
const useBank = ref(false)
const bank = ref({
  version: 1, samples: 3, required_passes: 2, families: ['candy', 'state', 'instructions'],
  ordered: false, questions: [] as { key: string; prompt: string; expected: string; match: string }[]
})
let questionID = 0
function addQuestion() {
  bank.value.questions.push({ key: String(++questionID), prompt: '', expected: '', match: 'exact' })
}

function answers(value: string): { prompt: string; answer: string; expected: string; verdict: string }[] {
  return JSON.parse(value).answers ?? []
}
const check = ref({
  model: '',
  auto_isolate: false,
  interval_minutes: 60,
  cooldown_minutes: 30,
  recovery_passes: 2
})
const probe = ref({
  model: '',
  idle_window_minutes: 10,
  min_requests: 5,
  duration_minutes: 5,
  interval_seconds: 60
})
const time = (s: string) => new Date(s).toLocaleString()
const accountName = (id: number) => data.value?.members.find((a) => a.id === id)?.name ?? '#' + id
const tiers = computed(() =>
  Array.from({ length: 10 }, (_, i) =>
    Object.keys(ranks.value)
      .map(Number)
      .filter((id) => ranks.value[id] === i + 1)
  ).filter((x) => x.length)
)
const detached = computed(() => data.value?.routing.tiers.flat().some((id) => !(id in ranks.value)))

async function load() {
  busy.value = true
  error.value = ''
  try {
    const current = await api.load()
    data.value = current
    enabled.value = current.routing.enabled
    ranks.value = Object.fromEntries(
      current.members.map((a) => [a.id, current.routing.tiers.findIndex((ids) => ids.includes(a.id)) + 1])
    )
    if (current.probe) probe.value = current.probe
    selected.value = []
  } catch (e) {
    error.value = extractApiErrorMessage(e, tr('failed'))
  } finally {
    busy.value = false
  }
}
async function save(action: () => Promise<unknown>) {
  busy.value = true
  try {
    await action()
    app.showSuccess(tr('saved'))
    await load()
  } catch (e) {
    error.value = extractApiErrorMessage(e, tr('failed'))
  } finally {
    busy.value = false
  }
}
function remove(id: number) {
  if (window.confirm(tr('removeHint'))) void save(() => api.remove(id))
}
onMounted(load)
</script>
