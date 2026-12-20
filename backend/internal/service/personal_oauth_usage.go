package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/oauth"
)

type PersonalOAuthAnswer struct {
	Text         string `json:"text"`
	InputTokens  int64  `json:"input_tokens"`
	OutputTokens int64  `json:"output_tokens"`
}

// The only caller is a JWT-authenticated owner in the supplier workspace.
// Deliberately no API key, scheduler, custom headers, tools or arbitrary body.
func (s *SupplierService) withPersonalLink(ctx context.Context, uid, id int64, fn func(context.Context, *webProvider, string) (*PersonalOAuthAnswer, error)) (result *PersonalOAuthAnswer, err error) {
	if uid <= 0 || id <= 0 || s.personal == nil {
		return nil, errPersonalInactive
	}
	o := s.personal
	ctx, cancel := context.WithTimeout(ctx, 85*time.Second)
	defer cancel()
	lease, err := oauth.GenerateState()
	if err != nil {
		return nil, errSupplyOAuthStore
	}
	l, err := o.repo.ClaimLink(ctx, id, uid, lease)
	if err != nil {
		return nil, err
	}
	defer func() {
		finishCtx, done := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
		defer done()
		if finishErr := o.repo.FinishLink(finishCtx, id, uid, lease, result); finishErr != nil && err == nil {
			result, err = nil, errSupplyOAuthStore
		}
	}()
	if l.UserID != uid || l.Status != "approved" || l.ID != id {
		return nil, errPersonalInactive
	}
	g, p, err := o.open(l)
	if err != nil {
		return nil, err
	}
	if g.ExpiresAt <= time.Now().Add(time.Minute).Unix() {
		if err = p.refresh(ctx, g); err != nil {
			return nil, err
		}
		sealed, err := o.encrypt(g)
		if err != nil {
			return nil, err
		}
		// The refresh could finish just as the user disconnects.
		saveCtx, done := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
		defer done()
		if err = o.repo.SaveLinkGrant(saveCtx, id, uid, lease, sealed); err != nil {
			if err == ErrPersonalLinkChanged {
				p.revoke(saveCtx, g)
			}
			return nil, err
		}
	}
	return fn(ctx, p, g.Access)
}

func (s *SupplierService) PersonalOAuthModels(ctx context.Context, uid, id int64) ([]string, error) {
	models := []string{}
	_, err := s.withPersonalLink(ctx, uid, id, func(ctx context.Context, p *webProvider, token string) (*PersonalOAuthAnswer, error) {
		var catalog struct {
			Models []struct{ Slug, Visibility string } `json:"models"`
			Data   []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		endpoint := openAIResource + "/models"
		if p.platform == PlatformAnthropic {
			endpoint = claudeResource + "/models?limit=100"
		}
		if err := p.call(ctx, http.MethodGet, endpoint, token, nil, &catalog); err != nil {
			return nil, err
		}
		for _, m := range catalog.Models {
			if p.platform == PlatformOpenAI && m.Visibility == "list" && supplyModelName.MatchString(m.Slug) {
				models = append(models, m.Slug)
			}
		}
		if p.platform == PlatformAnthropic {
			for _, m := range catalog.Data {
				if supplyModelName.MatchString(m.ID) {
					models = append(models, m.ID)
				}
			}
		}
		return nil, nil
	})
	return models, err
}

func (s *SupplierService) InvokePersonalOAuth(ctx context.Context, uid, id int64, model, prompt string, consent bool) (*PersonalOAuthAnswer, error) {
	if !consent || !supplyModelName.MatchString(model) || strings.TrimSpace(prompt) == "" || utf8.RuneCountInString(prompt) > 2000 {
		return nil, supplierAccountInvalid("请选择模型、输入 1 至 2000 字并确认本次调用")
	}
	return s.withPersonalLink(ctx, uid, id, func(ctx context.Context, p *webProvider, token string) (*PersonalOAuthAnswer, error) {
		message := []map[string]string{{"role": "user", "content": prompt}}
		if p.platform == PlatformAnthropic {
			var out struct {
				Content []struct{ Type, Text string } `json:"content"`
				Usage   personalUsage                 `json:"usage"`
			}
			if err := p.call(ctx, http.MethodPost, claudeResource+"/messages", token, map[string]any{
				"model": model, "messages": message, "max_tokens": 512,
			}, &out); err != nil {
				return nil, err
			}
			var text strings.Builder
			for _, b := range out.Content {
				if b.Type == "text" {
					_, _ = text.WriteString(b.Text)
				}
			}
			return out.Usage.answer(text.String())
		}
		resp, err := p.request(ctx, http.MethodPost, openAIResource+"/responses", token, map[string]any{
			"model": model, "input": message, "store": false, "stream": true,
		})
		if err != nil {
			return nil, err
		}
		defer func() { _ = resp.Body.Close() }()
		return personalResponse(resp.Body)
	})
}

type personalUsage struct {
	In  int64 `json:"input_tokens"`
	Out int64 `json:"output_tokens"`
}

func (u personalUsage) answer(text string) (*PersonalOAuthAnswer, error) {
	if u.In < 0 || u.Out < 0 {
		return nil, errPersonalProvider
	}
	return &PersonalOAuthAnswer{Text: text, InputTokens: u.In, OutputTokens: u.Out}, nil
}

// Only return final assistant text and numeric usage. Raw SSE events may
// contain internal metadata that is not part of the answer.
func personalResponse(body io.Reader) (*PersonalOAuthAnswer, error) {
	sc := bufio.NewScanner(io.LimitReader(body, 8<<20))
	sc.Buffer(make([]byte, 64<<10), 2<<20)
	var delta strings.Builder
	for sc.Scan() {
		raw, ok := bytes.CutPrefix(sc.Bytes(), []byte("data:"))
		if !ok {
			continue
		}
		var event struct {
			Type     string `json:"type"`
			Delta    string `json:"delta"`
			Response struct {
				Output []struct {
					Type    string                        `json:"type"`
					Content []struct{ Type, Text string } `json:"content"`
				} `json:"output"`
				Usage personalUsage `json:"usage"`
			} `json:"response"`
		}
		if json.Unmarshal(raw, &event) != nil {
			return nil, errPersonalProvider
		}
		switch event.Type {
		case "response.output_text.delta":
			if delta.Len()+len(event.Delta) > 1<<20 {
				return nil, errPersonalProvider
			}
			_, _ = delta.WriteString(event.Delta)
		case "response.completed":
			var text strings.Builder
			for _, out := range event.Response.Output {
				if out.Type != "message" {
					continue
				}
				for _, part := range out.Content {
					if part.Type == "output_text" {
						_, _ = text.WriteString(part.Text)
					}
				}
			}
			if text.Len() == 0 {
				return event.Response.Usage.answer(delta.String())
			}
			return event.Response.Usage.answer(text.String())
		case "error", "response.failed", "response.incomplete":
			return nil, errPersonalProvider
		}
	}
	return nil, errPersonalProvider
}
