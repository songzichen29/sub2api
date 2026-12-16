<template>
  <div v-if="subscriptionFeatureEnabled && hasActiveSubscriptions" class="relative" ref="containerRef">
    <!-- Mini Progress Display -->
    <button
      @click="toggleTooltip"
      class="flex cursor-pointer items-center gap-2 rounded-full bg-purple-50 px-1.5 py-1.5 sm:px-3 transition-colors hover:bg-purple-100 dark:bg-purple-900/20 dark:hover:bg-purple-900/30"
      :title="t('subscriptionProgress.viewDetails')"
    >
      <Icon name="creditCard" size="sm" class="text-purple-600 dark:text-purple-400" />
      <div class="hidden items-center gap-1.5 sm:flex">
        <!-- Combined progress indicator -->
        <div class="flex items-center gap-0.5">
          <div
            v-for="sub in displaySubscriptions.slice(0, 3)"
            :key="sub.id"
            class="h-2 w-2 rounded-full"
            :class="getProgressDotClass(sub)"
          ></div>
        </div>
        <span class="text-xs font-medium text-purple-700 dark:text-purple-300">
          {{ activeSubscriptions.length }}
        </span>
      </div>
    </button>

    <!-- Hover/Click Tooltip -->
    <transition name="dropdown">
      <div
        v-if="tooltipOpen"
        class="menu-surface absolute right-0 z-50 mt-2 max-h-[75dvh] w-[340px] overflow-auto p-0 max-sm:fixed max-sm:inset-x-3 max-sm:mx-auto max-sm:max-w-[calc(100vw-1.5rem)]"
      >
        <div class="border-b border-gray-100 p-3 dark:border-dark-700">
          <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ t('subscriptionProgress.title') }}
          </h3>
          <p class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">
            {{ t('subscriptionProgress.activeCount', { count: activeSubscriptions.length }) }}
          </p>
        </div>

        <div class="max-h-64 overflow-y-auto">
          <div
            v-for="subscription in displaySubscriptions"
            :key="subscription.id"
            class="border-b border-gray-50 p-3 last:border-b-0 dark:border-dark-700/50"
          >
            <div class="mb-2 flex items-start justify-between gap-3">
              <span class="text-sm font-medium text-gray-900 dark:text-white">
                {{ subscription.group?.name || `Group #${subscription.group_id}` }}
                <span class="ml-1 text-xs font-normal text-gray-500 dark:text-dark-400">#{{ subscription.id }}</span>
              </span>
              <span
                v-if="subscription.expires_at"
                class="shrink-0 text-xs"
                :class="getDaysRemainingClass(subscription.expires_at)"
              >
                {{ formatDaysRemaining(subscription.expires_at) }}
              </span>
            </div>

            <!-- Progress bars or Unlimited badge -->
            <div class="space-y-1.5">
              <!-- Unlimited subscription badge -->
              <div
                v-if="isUnlimited(subscription)"
                class="flex items-center gap-2 rounded-lg bg-gradient-to-r from-emerald-50 to-teal-50 px-2.5 py-1.5 dark:from-emerald-900/20 dark:to-teal-900/20"
              >
                <span class="text-lg text-emerald-600 dark:text-emerald-400">∞</span>
                <span class="text-xs font-medium text-emerald-700 dark:text-emerald-300">
                  {{ t('subscriptionProgress.unlimited') }}
                </span>
              </div>

              <!-- Progress bars for limited subscriptions -->
              <template v-else>
                <div v-if="hasTotalQuota(subscription)" class="flex items-center gap-2">
                  <span class="w-8 flex-shrink-0 text-[10px] text-gray-500">{{
                    t('subscriptionProgress.totalQuota')
                  }}</span>
                  <div class="h-1.5 min-w-0 flex-1 rounded-full bg-gray-200 dark:bg-dark-600">
                    <div
                      class="h-1.5 rounded-full transition-all"
                      :class="getProgressBarClass(getTotalQuotaUsed(subscription), getTotalQuotaLimit(subscription))"
                      :style="{ width: getProgressWidth(getTotalQuotaUsed(subscription), getTotalQuotaLimit(subscription)) }"
                    ></div>
                  </div>
                  <span class="w-24 flex-shrink-0 text-right text-[10px] text-gray-500">
                    {{ formatUsage(getTotalQuotaUsed(subscription), getTotalQuotaLimit(subscription)) }}
                  </span>
                </div>

                <div v-if="getOverdraftLimit(subscription) || subscription.group?.weekly_limit_usd" class="flex items-center gap-2">
                  <span class="w-8 flex-shrink-0 text-[10px] text-gray-500">{{
                    getOverdraftLimit(subscription)
                      ? t('subscriptionProgress.overdraftTotal')
                      : t('subscriptionProgress.weekly')
                  }}</span>
                  <div class="h-1.5 min-w-0 flex-1 rounded-full bg-gray-200 dark:bg-dark-600">
                    <div
                      class="h-1.5 rounded-full transition-all"
                      :class="
                        getProgressBarClass(
                          getOverdraftDisplayUsed(subscription) ?? subscription.weekly_usage_usd,
                          getOverdraftLimit(subscription) || subscription.group?.weekly_limit_usd
                        )
                      "
                      :style="{
                        width: getProgressWidth(
                          getOverdraftDisplayUsed(subscription) ?? subscription.weekly_usage_usd,
                          getOverdraftLimit(subscription) || subscription.group?.weekly_limit_usd
                        )
                      }"
                    ></div>
                  </div>
                  <span class="w-24 flex-shrink-0 text-right text-[10px] text-gray-500">
                    {{
                      formatUsage(
                        getOverdraftDisplayUsed(subscription) ?? subscription.weekly_usage_usd,
                        getOverdraftLimit(subscription) || subscription.group?.weekly_limit_usd
                      )
                    }}
                  </span>
                </div>

                <div v-if="subscription.group?.daily_limit_usd && !getOverdraftLimit(subscription)" class="flex items-center gap-2">
                  <span class="w-8 flex-shrink-0 text-[10px] text-gray-500">{{
                    t('subscriptionProgress.daily')
                  }}</span>
                  <div class="h-1.5 min-w-0 flex-1 rounded-full bg-gray-200 dark:bg-dark-600">
                    <div
                      class="h-1.5 rounded-full transition-all"
                      :class="
                        getProgressBarClass(
                          subscription.daily_usage_usd,
                          subscription.group?.daily_limit_usd
                        )
                      "
                      :style="{
                        width: getProgressWidth(
                          subscription.daily_usage_usd,
                          subscription.group?.daily_limit_usd
                        )
                      }"
                    ></div>
                  </div>
                  <span class="w-24 flex-shrink-0 text-right text-[10px] text-gray-500">
                    {{
                      formatUsage(subscription.daily_usage_usd, subscription.group?.daily_limit_usd)
                    }}
                  </span>
                </div>

                <div
                  v-if="getOverdraftLimit(subscription)"
                  class="grid gap-1 rounded-md bg-gray-50 px-2 py-1 dark:bg-dark-700/50"
                >
                  <div class="flex items-center justify-between gap-2">
                    <span class="text-[10px] text-gray-500 dark:text-dark-400">
                      {{ t('subscriptionProgress.todayOverdraft') }}
                    </span>
                    <span
                      class="text-[10px] font-medium"
                      :class="getTodayOverdraftAmount(subscription) > 0 ? 'text-amber-700 dark:text-amber-300' : 'text-gray-500 dark:text-dark-400'"
                    >
                      ${{ getTodayOverdraftAmount(subscription).toFixed(2) }}
                    </span>
                  </div>
                  <div class="flex items-center justify-between gap-2">
                    <span class="text-[10px] text-gray-500 dark:text-dark-400">
                      {{ t('subscriptionProgress.overdraftRemaining') }}
                    </span>
                    <span class="text-[10px] font-medium text-gray-600 dark:text-dark-300">
                      ${{ getOverdraftRemaining(subscription).toFixed(2) }}
                    </span>
                  </div>
                </div>

                <div v-if="!getOverdraftLimit(subscription) && subscription.group?.monthly_limit_usd" class="flex items-center gap-2">
                  <span class="w-8 flex-shrink-0 text-[10px] text-gray-500">{{
                    t('subscriptionProgress.monthly')
                  }}</span>
                  <div class="h-1.5 min-w-0 flex-1 rounded-full bg-gray-200 dark:bg-dark-600">
                    <div
                      class="h-1.5 rounded-full transition-all"
                      :class="
                        getProgressBarClass(
                          subscription.monthly_usage_usd,
                          subscription.group?.monthly_limit_usd
                        )
                      "
                      :style="{
                        width: getProgressWidth(
                          subscription.monthly_usage_usd,
                          subscription.group?.monthly_limit_usd
                        )
                      }"
                    ></div>
                  </div>
                  <span class="w-24 flex-shrink-0 text-right text-[10px] text-gray-500">
                    {{
                      formatUsage(
                        subscription.monthly_usage_usd,
                        subscription.group?.monthly_limit_usd
                      )
                    }}
                  </span>
                </div>
              </template>
            </div>
          </div>
        </div>

        <div class="border-t border-gray-100 p-2 dark:border-dark-700">
          <router-link
            to="/subscriptions"
            @click="closeTooltip"
            class="block w-full py-1 text-center text-xs text-primary-600 hover:underline dark:text-primary-400"
          >
            {{ t('subscriptionProgress.viewAll') }}
          </router-link>
        </div>
      </div>
    </transition>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useSubscriptionStore } from '@/stores'
import { FeatureFlags, isFeatureFlagEnabled } from '@/utils/featureFlags'
import type { UserSubscription } from '@/types'
import { formatRemainingDuration } from '@/utils/format'
import { getSubscriptionUsagePriority } from '@/utils/subscriptionQuota'
import { getExpirationDateRelation } from '@/utils/subscriptionQuota'

const { t } = useI18n()

const subscriptionStore = useSubscriptionStore()

const containerRef = ref<HTMLElement | null>(null)
const tooltipOpen = ref(false)

// Use store data instead of local state
const activeSubscriptions = computed(() => subscriptionStore.activeSubscriptions)
const hasActiveSubscriptions = computed(() => subscriptionStore.hasActiveSubscriptions)
// 订阅功能关闭后，即使用户仍持有后台分配的订阅，顶栏也不再露出订阅进度与「查看全部订阅」入口。
const subscriptionFeatureEnabled = computed(() => isFeatureFlagEnabled(FeatureFlags.subscription))

const displaySubscriptions = computed(() => {
  // Sort by most usage (highest percentage first)
  return [...activeSubscriptions.value].sort((a, b) => {
    const aMax = getSubscriptionUsagePriority(a)
    const bMax = getSubscriptionUsagePriority(b)
    return bMax - aMax
  })
})

function getMaxUsagePercentage(sub: UserSubscription): number {
  return getSubscriptionUsagePriority(sub)
}

function isUnlimited(sub: UserSubscription): boolean {
  return (
    !hasTotalQuota(sub) &&
    !sub.group?.daily_limit_usd &&
    !getOverdraftLimit(sub) &&
    !sub.group?.weekly_limit_usd &&
    !sub.group?.monthly_limit_usd
  )
}

function hasTotalQuota(sub: UserSubscription): boolean {
  return sub.quota_limit_usd != null && sub.quota_limit_usd > 0
}

function getTotalQuotaLimit(sub: UserSubscription): number {
  return sub.quota_limit_usd && sub.quota_limit_usd > 0 ? sub.quota_limit_usd : 0
}

function getTotalQuotaUsed(sub: UserSubscription): number {
  return Math.max(sub.quota_used_usd || 0, 0)
}

function getOverdraftLimit(sub: UserSubscription): number | null {
  return sub.allow_daily_overdraft && sub.overdraft_limit_usd && sub.overdraft_limit_usd > 0
    ? sub.overdraft_limit_usd
    : null
}

function getOverdraftDisplayUsed(sub: UserSubscription): number | null {
  if (getOverdraftLimit(sub) === null) return null
  return isDayValidityUnit(sub.validity_unit)
    ? getDayValidityOverdraftUsed(sub)
    : (sub.overdraft_used_usd ?? sub.weekly_usage_usd ?? 0)
}

function isDayValidityUnit(unit?: string | null): boolean {
  const normalized = (unit || 'day').trim().toLowerCase()
  return normalized === '' || normalized === 'day' || normalized === 'days'
}

function getTodayOverdraftAmount(sub: UserSubscription): number {
  const dailyLimit = sub.group?.daily_limit_usd
  if (!dailyLimit || dailyLimit <= 0 || getOverdraftLimit(sub) === null) return 0
  return Math.max((sub.daily_usage_usd || 0) - dailyLimit, 0)
}

function getElapsedOverdraftQuota(sub: UserSubscription): number {
  const dailyLimit = sub.group?.daily_limit_usd
  const overdraftLimit = getOverdraftLimit(sub)
  if (!dailyLimit || dailyLimit <= 0 || overdraftLimit === null) return 0

  return Math.min(dailyLimit * getElapsedFullOverdraftDays(sub), overdraftLimit)
}

function getDayValidityOverdraftUsed(sub: UserSubscription): number {
  const dailyLimit = sub.group?.daily_limit_usd
  const overdraftLimit = getOverdraftLimit(sub)
  if (!dailyLimit || dailyLimit <= 0 || overdraftLimit === null) return 0

  const expiredQuota = getElapsedOverdraftQuota(sub)
  const currentDailyUsage = getCurrentDailyWindowUsage(sub)
  const effectiveUsed = expiredQuota + currentDailyUsage
  const actualUsed = sub.weekly_usage_usd ?? sub.overdraft_used_usd ?? 0
  return Math.min(Math.max(actualUsed, effectiveUsed), overdraftLimit)
}

function getElapsedFullOverdraftDays(sub: UserSubscription): number {
  const dailyLimit = sub.group?.daily_limit_usd
  const overdraftLimit = getOverdraftLimit(sub)
  if (!dailyLimit || dailyLimit <= 0 || overdraftLimit === null) return 0

  const startsAt = sub.starts_at ? new Date(sub.starts_at).getTime() : NaN
  if (!Number.isFinite(startsAt)) return 0

  const dayMs = 24 * 60 * 60 * 1000
  const elapsedDays = Math.max(0, Math.floor((Date.now() - startsAt) / dayMs))
  const validityDays = Math.max(1, Math.ceil(overdraftLimit / dailyLimit))
  return Math.min(elapsedDays, validityDays)
}

function getCurrentDailyWindowUsage(sub: UserSubscription): number {
  if (!sub.daily_window_start || !sub.starts_at) return 0

  const startsAt = new Date(sub.starts_at).getTime()
  const dailyWindowStart = new Date(sub.daily_window_start).getTime()
  if (!Number.isFinite(startsAt) || !Number.isFinite(dailyWindowStart)) return 0

  const dayMs = 24 * 60 * 60 * 1000
  const elapsedDays = Math.max(0, Math.floor((Date.now() - startsAt) / dayMs))
  const currentWindowStart = startsAt + elapsedDays * dayMs
  if (dailyWindowStart !== currentWindowStart) return 0

  return Math.max(sub.daily_usage_usd || 0, 0)
}

function getOverdraftRemaining(sub: UserSubscription): number {
  const limit = getOverdraftLimit(sub)
  if (limit === null) return 0
  return Math.max(limit - (getOverdraftDisplayUsed(sub) ?? 0), 0)
}

function getProgressDotClass(sub: UserSubscription): string {
  // Unlimited subscriptions get a special color
  if (isUnlimited(sub)) {
    return 'bg-emerald-500'
  }
  const maxPercentage = getMaxUsagePercentage(sub)
  if (maxPercentage >= 90) return 'bg-red-500'
  if (maxPercentage >= 70) return 'bg-orange-500'
  return 'bg-green-500'
}

function getProgressBarClass(used: number | undefined, limit: number | null | undefined): string {
  if (!limit || limit === 0) return 'bg-gray-400'
  const percentage = ((used || 0) / limit) * 100
  if (percentage >= 90) return 'bg-red-500'
  if (percentage >= 70) return 'bg-orange-500'
  return 'bg-green-500'
}

function getProgressWidth(used: number | undefined, limit: number | null | undefined): string {
  if (!limit || limit === 0) return '0%'
  const percentage = Math.min(((used || 0) / limit) * 100, 100)
  return `${percentage}%`
}

function formatUsage(used: number | undefined, limit: number | null | undefined): string {
  const usedValue = (used || 0).toFixed(2)
  const limitValue = limit?.toFixed(2) || '∞'
  return `$${usedValue}/$${limitValue}`
}

function formatDaysRemaining(expiresAt: string): string {
  const now = new Date()
  const expires = new Date(expiresAt)
  const diff = expires.getTime() - now.getTime()
  const relation = getExpirationDateRelation(expires, now)
  if (relation === 'expired') return t('subscriptionProgress.expired')
  if (relation === 'today') return t('subscriptionProgress.expiresToday')
  if (relation === 'tomorrow') return t('subscriptionProgress.expiresTomorrow')
  const days = Math.ceil(diff / (1000 * 60 * 60 * 24))
  if (relation === 'later') return t('subscriptionProgress.daysRemaining', { days })
  const remaining = formatRemainingDuration(expiresAt)
  return remaining ? t('userSubscriptions.exactRemaining', { time: remaining }) : t('subscriptionProgress.expired')
}

function getDaysRemainingClass(expiresAt: string): string {
  const now = new Date()
  const expires = new Date(expiresAt)
  const diff = expires.getTime() - now.getTime()
  const days = Math.ceil(diff / (1000 * 60 * 60 * 24))
  if (days <= 3) return 'text-red-600 dark:text-red-400'
  if (days <= 7) return 'text-orange-600 dark:text-orange-400'
  return 'text-gray-500 dark:text-dark-400'
}

function toggleTooltip() {
  tooltipOpen.value = !tooltipOpen.value
}

function closeTooltip() {
  tooltipOpen.value = false
}

function handleClickOutside(event: MouseEvent) {
  if (containerRef.value && !containerRef.value.contains(event.target as Node)) {
    closeTooltip()
  }
}

onMounted(() => {
  document.addEventListener('click', handleClickOutside)
  // Trigger initial fetch if not already loaded
  // The actual data loading is handled by App.vue globally
  if (!subscriptionFeatureEnabled.value) return
  subscriptionStore.fetchActiveSubscriptions().catch((error) => {
    console.error('Failed to load subscriptions in SubscriptionProgressMini:', error)
  })
})

onBeforeUnmount(() => {
  document.removeEventListener('click', handleClickOutside)
})
</script>

<style scoped>
.dropdown-enter-active,
.dropdown-leave-active {
  transition: all 0.2s ease;
}

.dropdown-enter-from,
.dropdown-leave-to {
  opacity: 0;
  transform: scale(0.95) translateY(-4px);
}
</style>
