// Only offer platforms currently open for enrollment. Gateway types also cover historical data.
export const platforms = [
  { id: 'anthropic', name: 'Claude', color: '#e17e5e' },
  { id: 'openai', name: 'OpenAI', color: 'currentColor' },
  { id: 'gemini', name: 'Gemini', color: '#6875ea' }
] as const

export function isSelectablePlatform(id: string) {
  return platforms.some(platform => platform.id === id)
}

export const adminPlatformOptions = platforms.map(({ id, name }) => ({
  value: id,
  label: id === 'anthropic' ? 'Anthropic' : name
}))
