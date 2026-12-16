// 未设置用默认值，空数组明确关闭，非法输入必须阻止保存。
export function parsePoolRetryCodes(input: string | null): number[] | undefined | null {
  if (input === null) return []
  if (!input.trim()) return undefined
  const tokens = input.split(/[,，\s]+/).filter(Boolean)
  if (!tokens.length || tokens.some(token => !/^[1-5]\d{2}$/.test(token))) return null
  return [...new Set(tokens.map(Number))].sort((a, b) => a - b)
}

export function formatPoolRetryCodes(value: unknown): string | null {
  if (!Array.isArray(value)) return ''
  return value.length ? value.join(', ') : null
}
