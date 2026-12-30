package service

import (
	"math/rand/v2"
	"slices"
)

// FallbackModelWeightsKey holds per-model relative weights for platform-owned
// Antigravity fallbacks. It is independent of authorization and slot limits.
const FallbackModelWeightsKey = "fallback_model_weights"

func (a *Account) fallbackModelWeight(model string) int {
	weights, _ := a.Extra[FallbackModelWeightsKey].(map[string]any)
	if w := parseExtraInt(weights[model]); w > 0 && w < 100 && a.IsAntigravitySubscriptionFallback() {
		return w
	}
	return 100
}

// Within one priority/load tier, draw a weight class in proportion to its
// remaining total weight. Keep the scheduler's usage/LRU ordering inside each
// class and leave all non-fallback positions untouched. No slot is discarded.
func weightFallbackTier[T any](tier []T, model string, account func(T) *Account, draw func(int) int) {
	if len(tier) < 2 || model == "" {
		return
	}
	if !slices.ContainsFunc(tier, func(t T) bool { return account(t).fallbackModelWeight(model) != 100 }) {
		return
	}
	queues := make(map[int][]T)
	var weights []int
	total := 0
	for _, t := range tier {
		a := account(t)
		if !a.IsAntigravitySubscriptionFallback() {
			continue
		}
		w := a.fallbackModelWeight(model)
		if queues[w] == nil {
			weights = append(weights, w)
		}
		queues[w] = append(queues[w], t)
		total += w
	}
	if len(weights) < 2 {
		return
	}
	for i, t := range tier {
		if !account(t).IsAntigravitySubscriptionFallback() {
			continue
		}
		ticket := draw(total)
		for _, w := range weights {
			bucket := queues[w]
			ticket -= len(bucket) * w
			if ticket < 0 {
				tier[i] = bucket[0]
				queues[w] = bucket[1:]
				total -= w
				break
			}
		}
	}
}

// The Redis reservation script still compares live loads before using
// this order. Snapshot scheduling already has load rates, so split on both.
func weightLoadedFallbacks(order []accountWithLoad, model string) {
	for len(order) > 1 {
		end := 1
		for end < len(order) && order[end].account.Priority == order[0].account.Priority &&
			order[end].loadInfo.LoadRate == order[0].loadInfo.LoadRate {
			end++
		}
		weightFallbackTier(order[:end], model, func(t accountWithLoad) *Account { return t.account }, rand.IntN)
		order = order[end:]
	}
}

func weightLegacyFallbacks(order []*Account, model string) {
	for len(order) > 1 {
		end := 1
		for end < len(order) && order[end].Priority == order[0].Priority {
			end++
		}
		weightFallbackTier(order[:end], model, func(a *Account) *Account { return a }, rand.IntN)
		order = order[end:]
	}
}

// Legacy selection has already filtered exclusions, quotas and model support.
// Only reconsider the winner if it is itself a fallback.
func pickLegacyFallback(selected *Account, peers []*Account, model string) *Account {
	if !selected.IsAntigravitySubscriptionFallback() || len(peers) < 2 {
		return selected
	}
	for _, a := range peers {
		if a.Priority == selected.Priority && a.fallbackModelWeight(model) != 100 {
			sortAccountsByPriorityAndLastUsed(peers, false)
			weightLegacyFallbacks(peers, model)
			return peers[0]
		}
	}
	return selected
}
