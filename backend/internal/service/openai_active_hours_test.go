package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestOpenAIActiveHoursAllows(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Skip("tzdata unavailable")
	}
	account := &Account{Extra: map[string]any{
		"openai_active_hours_start":    "09:00",
		"openai_active_hours_end":      "23:00",
		"openai_active_hours_timezone": "Asia/Shanghai",
	}}
	assert.True(t, openAIActiveHoursAllows(account, time.Date(2026, 12, 31, 10, 0, 0, 0, loc)))
	assert.False(t, openAIActiveHoursAllows(account, time.Date(2026, 12, 31, 23, 30, 0, 0, loc)))
	assert.False(t, openAIActiveHoursAllows(account, time.Date(2026, 12, 31, 8, 59, 0, 0, loc)))

	overnight := &Account{Extra: map[string]any{
		"openai_active_hours_start":    "22:00",
		"openai_active_hours_end":      "06:00",
		"openai_active_hours_timezone": "Asia/Shanghai",
	}}
	assert.True(t, openAIActiveHoursAllows(overnight, time.Date(2026, 12, 31, 23, 0, 0, 0, loc)))
	assert.True(t, openAIActiveHoursAllows(overnight, time.Date(2026, 12, 31, 5, 0, 0, 0, loc)))
	assert.False(t, openAIActiveHoursAllows(overnight, time.Date(2026, 12, 31, 12, 0, 0, 0, loc)))

	// 未配置或非法配置时始终放行
	assert.True(t, openAIActiveHoursAllows(&Account{Extra: map[string]any{}}, time.Now()))
	assert.True(t, openAIActiveHoursAllows(nil, time.Now()))
	assert.True(t, openAIActiveHoursAllows(&Account{Extra: map[string]any{"openai_active_hours_start": "bad", "openai_active_hours_end": "23:00"}}, time.Now()))
}
