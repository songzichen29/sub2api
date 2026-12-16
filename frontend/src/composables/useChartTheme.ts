import { computed, onBeforeUnmount, onMounted, ref } from 'vue'

const lightSeries = [
  '#3b82f6', '#7774ed', '#56bacd', '#70ae89', '#f6ab49', '#df7999', '#40a48e', '#a277c3',
  '#607ac9', '#90ba59', '#eb795c', '#bc6a93'
]
const darkSeries = [
  '#3b82f6',
  '#10b981',
  '#f59e0b',
  '#ef4444',
  '#8b5cf6',
  '#ec4899',
  '#14b8a6',
  '#f97316',
  '#6366f1',
  '#84cc16',
  '#06b6d4',
  '#a855f7'
]

// Canvas 不会像 CSS 一样随根节点的主题类自动重绘。
export function useChartTheme() {
  const root = document.documentElement
  const isDarkMode = ref(root.classList.contains('dark'))
  const observer = new MutationObserver(() => {
    isDarkMode.value = root.classList.contains('dark')
  })
  onMounted(() => observer.observe(root, { attributes: true, attributeFilter: ['class'] }))
  onBeforeUnmount(() => observer.disconnect())

  const chartColors = computed(() => ({
    text: isDarkMode.value ? '#e5e7eb' : '#53535d',
    grid: isDarkMode.value ? '#374151' : '#ececee',
    series: isDarkMode.value ? darkSeries : lightSeries,
    input: isDarkMode.value ? '#3b82f6' : '#006de5',
    output: isDarkMode.value ? '#10b981' : '#6969df',
    cacheCreation: isDarkMode.value ? '#f59e0b' : '#b57221',
    cacheRead: isDarkMode.value ? '#06b6d4' : '#1b8b8f',
    cacheHitRate: isDarkMode.value ? '#8b5cf6' : '#9354af'
  }))
  return { isDarkMode, chartColors }
}
