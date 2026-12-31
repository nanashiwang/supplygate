package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/tidwall/gjson"
)

// openAISessionMaxWait 是同一会话已有在途请求时，后续请求的最大等待时间。
// 官方 Codex CLI 在单个 session 下不会并发执行两个 turn，超过等待时间即拒绝，
// 避免同一 session 的并发请求被上游观察到。
const openAISessionMaxWait = 3 * time.Second

// ErrOpenAISessionBusy 表示同一上游会话已有在途请求且等待超时。
var ErrOpenAISessionBusy = errors.New("openai session already has an in-flight request")

type openAISessionGateEntry struct {
	done chan struct{}
}

// openAISessionGate 保证同一上游 session 同时只有一个在途请求，后续请求排队等待。
// 进程内实现即可覆盖当前单实例部署；等待超时返回 ErrOpenAISessionBusy。
type openAISessionGate struct {
	mu      sync.Mutex
	entries map[string]*openAISessionGateEntry
}

func newOpenAISessionGate() *openAISessionGate {
	return &openAISessionGate{entries: make(map[string]*openAISessionGateEntry)}
}

// acquire 获取会话锁，返回释放函数。等待期间遵循 ctx 取消与 maxWait 超时。
func (g *openAISessionGate) acquire(ctx context.Context, key string, maxWait time.Duration) (func(), error) {
	if g == nil || key == "" {
		return func() {}, nil
	}
	if maxWait <= 0 {
		maxWait = openAISessionMaxWait
	}
	deadline := time.Now().Add(maxWait)
	for {
		g.mu.Lock()
		if entry, exists := g.entries[key]; exists {
			done := entry.done
			g.mu.Unlock()
			remaining := time.Until(deadline)
			if remaining <= 0 {
				return nil, ErrOpenAISessionBusy
			}
			timer := time.NewTimer(remaining)
			select {
			case <-done:
				if !timer.Stop() {
					<-timer.C
				}
				continue
			case <-timer.C:
				return nil, ErrOpenAISessionBusy
			case <-ctx.Done():
				if !timer.Stop() {
					<-timer.C
				}
				return nil, ctx.Err()
			}
		}
		entry := &openAISessionGateEntry{done: make(chan struct{})}
		g.entries[key] = entry
		g.mu.Unlock()
		var once sync.Once
		release := func() {
			once.Do(func() {
				g.mu.Lock()
				if g.entries[key] == entry {
					delete(g.entries, key)
				}
				g.mu.Unlock()
				close(entry.done)
			})
		}
		return release, nil
	}
}

func (s *OpenAIGatewayService) openAISessionGate() *openAISessionGate {
	s.openaiSessionGateOnce.Do(func() {
		s.openaiSessionGateInst = newOpenAISessionGate()
	})
	return s.openaiSessionGateInst
}

// acquireOpenAISessionGate 按 OAuth 上游会话标识串行化并发 turn。
// 非 OAuth 账号或无法确定会话时直接放行。
func (s *OpenAIGatewayService) acquireOpenAISessionGate(ctx context.Context, account *Account, sessionKey string) (func(), error) {
	if account == nil || account.Type != AccountTypeOAuth || sessionKey == "" {
		return func() {}, nil
	}
	return s.openAISessionGate().acquire(ctx, sessionKey, openAISessionMaxWait)
}

// openAIOAuthSessionGateKey 从已补齐指纹的 OAuth 请求体提取上游会话标识。
func openAIOAuthSessionGateKey(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	if v := strings.TrimSpace(gjson.GetBytes(body, "client_metadata.session_id").String()); v != "" {
		return v
	}
	return strings.TrimSpace(gjson.GetBytes(body, "prompt_cache_key").String())
}
