<template>
  <section class="space-y-3">
    <h2 class="text-lg font-semibold">{{ t('admin.userTags.memberList') }}</h2>
    <form class="flex gap-2" @submit.prevent="searchUsers">
      <input
        v-model.trim="query"
        class="input flex-1"
        type="search"
        :placeholder="t('admin.userTags.searchMembers')"
      />
      <button class="btn btn-secondary" :disabled="busy">{{ t('common.search') }}</button>
    </form>
    <div v-if="results" class="space-y-2">
      <label v-for="user in results" :key="user.id" class="flex items-center gap-2 text-sm">
        <input v-model="picked" type="checkbox" :value="user.id" :disabled="existing.has(user.id)" />
        <span class="break-all">{{ user.username }} · {{ user.email }}</span>
        <span v-if="existing.has(user.id)">{{ t('admin.userTags.alreadyMember') }}</span>
      </label>
      <p v-if="!results.length">{{ t('admin.userTags.noSearchResults') }}</p>
      <button class="btn btn-primary" :disabled="busy || !picked.length" @click="update(picked, 'add')">
        {{ t('admin.userTags.addMembers') }} ({{ picked.length }})
      </button>
      <button class="btn btn-secondary ml-2" @click="results = null">{{ t('common.close') }}</button>
    </div>
    <div class="max-h-64 divide-y overflow-auto dark:divide-dark-600">
      <div
        v-for="user in members"
        :key="user.id"
        class="flex items-center justify-between gap-3 py-2 text-sm"
      >
        <span class="break-all">#{{ user.id }} · {{ user.email }}</span>
        <button class="btn btn-secondary shrink-0" :disabled="busy" @click="update([user.id], 'remove')">
          {{ t('common.remove') }}
        </button>
      </div>
    </div>
  </section>
</template>
<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { list } from '@/api/admin/users'
import { listMembers, setTagMembers, type UserTag, type TagMember } from '@/api/admin/userTags'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'

const props = defineProps<{ tag: UserTag }>()
const emit = defineEmits<{ count: [number] }>()
const { t } = useI18n()
const app = useAppStore()
const busy = ref(false)
const members = ref<TagMember[]>([])
const existing = computed(() => new Set(members.value.map((x) => x.id)))
const picked = ref<number[]>([])
const results = ref<TagMember[] | null>(null)
const query = ref('')
async function refresh() {
  members.value = await listMembers(props.tag.id)
  emit('count', members.value.length)
}
async function searchUsers() {
  busy.value = true
  try {
    results.value = (await list(1, 50, { search: query.value, include_subscriptions: false })).items
    picked.value = []
  } catch (e) {
    app.showError(extractApiErrorMessage(e, t('admin.userTags.failed')))
  } finally {
    busy.value = false
  }
}
async function update(ids: number[], action: 'add' | 'remove') {
  busy.value = true
  try {
    await setTagMembers(props.tag.id, ids, action)
    results.value = null
    await refresh()
  } catch (e) {
    app.showError(extractApiErrorMessage(e, t('admin.userTags.failed')))
  } finally {
    busy.value = false
  }
}
onMounted(() => refresh().catch((e) => app.showError(extractApiErrorMessage(e, t('admin.userTags.failed')))))
</script>
