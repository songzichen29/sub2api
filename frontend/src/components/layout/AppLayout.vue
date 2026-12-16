<template>
  <div class="app-shell min-h-screen bg-gray-50 dark:bg-dark-950" :class="{ 'sidebar-collapsed': sidebarCollapsed }">
    <!-- Sidebar -->
    <AppSidebar />

    <!-- Main Content Area -->
    <div
      class="relative min-h-screen transition-[margin-left] duration-300 lg:ml-[var(--console-sidebar-width)]"
    >
      <!-- Header -->
      <AppHeader />

      <!-- Main Content -->
      <main class="app-main w-full min-w-0">
        <slot />
      </main>
    </div>
  </div>
</template>

<script setup lang="ts">
import '@/styles/onboarding.css'
import { computed, onMounted } from 'vue'
import { useAppStore } from '@/stores'
import { useAuthStore } from '@/stores/auth'
import { useOnboardingTour } from '@/composables/useOnboardingTour'
import { useOnboardingStore } from '@/stores/onboarding'
import AppSidebar from './AppSidebar.vue'
import AppHeader from './AppHeader.vue'

const appStore = useAppStore()
const authStore = useAuthStore()
const sidebarCollapsed = computed(() => appStore.sidebarCollapsed)
const isAdmin = computed(() => authStore.user?.role === 'admin')

const { replayTour } = useOnboardingTour({
  storageKey: isAdmin.value ? 'admin_guide' : 'user_guide',
  autoStart: true
})

const onboardingStore = useOnboardingStore()

onMounted(() => {
  onboardingStore.setReplayCallback(replayTour)
})

defineExpose({ replayTour })
</script>

<style scoped>
.app-shell {
  --console-sidebar-width: 13.75rem;
  --console-bar-height: 3.5rem;
  --console-gutter: clamp(1rem, 2vw, 1.5rem);
  --console-bottom: 0px;
}

.sidebar-collapsed {
  --console-sidebar-width: 4rem;
}

.app-main {
  padding: var(--console-gutter);
  padding-bottom: calc(var(--console-gutter) + var(--console-bottom));
}

@media (max-width: 1023px) {
  .app-shell {
    --console-bottom: calc(4rem + env(safe-area-inset-bottom));
  }
}
</style>
