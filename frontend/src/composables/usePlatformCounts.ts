import { onUnmounted, shallowRef } from 'vue'
import { apiClient } from '@/api/client'

export function usePlatformCounts(resource: 'accounts' | 'groups') {
  const counts = shallowRef<Map<string, number>>()
  let request: AbortController | undefined

  async function refreshPlatformCounts() {
    request?.abort()
    request = new AbortController()
    const { signal } = request
    try {
      const { data } = await apiClient.get<{ platform: string; count: number }[]>(
        `/admin/${resource}/platform-counts`, { signal }
      )
      if (signal.aborted) return
      const totals = new Map(data.map(row => [row.platform, row.count]))
      totals.set('', data.reduce((sum, row) => sum + row.count, 0))
      counts.value = totals
    } catch (error) {
      if (signal.aborted) return
      counts.value = undefined
      console.error('Failed to load platform counts', resource, error)
    }
  }

  onUnmounted(() => request?.abort())
  return { counts, refreshPlatformCounts }
}

export function withPlatformCounts(options: readonly { value: string; label: string }[], counts?: Map<string, number>) {
  return options.map(option => ({
    ...option,
    label: counts ? `${option.label} (${counts.get(option.value) ?? 0})` : option.label
  }))
}
