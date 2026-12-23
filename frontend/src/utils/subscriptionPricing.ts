import type { SupplyQuote } from '@/api/supplyCatalog'

// Subscription rows use the series name as their stable catalog channel.
// Keep the exact model rows for credentials, routing and USD base prices.
export function subscriptionSeries<T extends SupplyQuote>(quotes: T[]) {
  const groups = new Map<string, T[]>()
  for (const q of quotes) {
    if (q.mode !== 'subscription') continue
    const group = groups.get(q.channel)
    if (group) group.push(q)
    else groups.set(q.channel, [q])
  }
  return Array.from(groups, ([name, models]) => ({
    name, models, discount: uniformRate(models), unpriced: models.every(q => q.discount == null)
  }))
}

export function uniformRate(models: SupplyQuote[]) {
  const first = models[0]?.discount
  return first && models.every(q => q.discount === first) ? first : null
}

export function subscriptionPercent(rate: number) {
  return (rate * 100).toFixed(2) + '%'
}
