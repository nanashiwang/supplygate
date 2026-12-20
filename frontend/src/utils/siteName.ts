export const defaultSiteName = '星池'

// Keep custom branding while replacing the inherited installation default.
export function displaySiteName(name?: string | null) {
  const value = name?.trim()
  return value && value !== 'Sub2API' && value !== 'SupplyGate' ? value : defaultSiteName
}
