package service

import (
	"bufio"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

var errAntigravityClientVersion = infraerrors.ServiceUnavailable("ANTIGRAVITY_CLIENT_OUTDATED", "上游已停止支持当前 Antigravity 客户端版本，请联系管理员更新网关")

const antigravityVersionNotice = "This version of Antigravity is no longer supported."

type antigravityScanEvent struct {
	line string
	err  error
}

// Antigravity can send its upgrade notice as the first candidate of a 200 SSE
// response. Hold only a possible prefix, before headers, conversion and usage
// recording. Never search arbitrary text later in a model's answer.
func scanAntigravityEvents(body io.Reader, maxLineSize int, done <-chan struct{}, lastReadAt *int64) <-chan antigravityScanEvent {
	events := make(chan antigravityScanEvent, 16)
	send := func(ev antigravityScanEvent) bool {
		select {
		case events <- ev:
			return true
		case <-done:
			return false
		}
	}
	atomic.StoreInt64(lastReadAt, time.Now().UnixNano())
	go func() {
		defer close(events)
		buf := getSSEScannerBuf64K()
		defer putSSEScannerBuf64K(buf)
		scanner := bufio.NewScanner(body)
		scanner.Buffer(buf[:0], maxLineSize)
		var pending []string
		var prefix string
		checking := true
		flush := func() bool {
			for _, line := range pending {
				if !send(antigravityScanEvent{line: line}) {
					return false
				}
			}
			pending = nil
			return true
		}
		for scanner.Scan() {
			atomic.StoreInt64(lastReadAt, time.Now().UnixNano())
			line := scanner.Text()
			if checking {
				checking = len(line) <= 8192 && len(pending) < 64
				if checking {
					checking = matchAntigravityNotice(line, &prefix)
					if strings.HasPrefix(prefix, antigravityVersionNotice) {
						send(antigravityScanEvent{err: errAntigravityClientVersion})
						return
					}
				}
				if checking {
					pending = append(pending, line)
					continue
				}
				if !flush() {
					return
				}
			}
			if !send(antigravityScanEvent{line: line}) {
				return
			}
		}
		if flush() && scanner.Err() != nil {
			send(antigravityScanEvent{err: scanner.Err()})
		}
	}()
	return events
}

func matchAntigravityNotice(line string, prefix *string) bool {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, ":") || strings.HasPrefix(line, "event:") {
		return true
	}
	payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
	if payload == "" || payload[0] != '{' {
		return false
	}
	resp := gjson.Parse(payload)
	if nested := resp.Get("response"); nested.Exists() {
		resp = nested
	}
	if resp.Get("modelVersion").Exists() || resp.Get("usageMetadata.totalTokenCount").Int() > 0 {
		return false
	}
	parts := resp.Get("candidates.0.content.parts").Array()
	if len(parts) == 0 {
		return false
	}
	for _, part := range parts {
		if part.Get("thought").Bool() || !part.Get("text").Exists() {
			return false
		}
		*prefix += part.Get("text").String()
	}
	*prefix = strings.TrimLeft(*prefix, " \t\r\n")
	return strings.HasPrefix(antigravityVersionNotice, *prefix)
}

func (s *AntigravityGatewayService) rejectAntigravityNotice(c *gin.Context, gemini bool) error {
	const msg = "Antigravity client version is no longer supported. Contact the gateway administrator."
	setOpsUpstreamError(c, http.StatusBadGateway, msg, "")
	if c.Writer.Written() {
		// A downstream keepalive may have committed the HTTP status already.
		c.SSEvent("error", gin.H{"error": gin.H{"code": http.StatusBadGateway, "message": msg, "status": "UNAVAILABLE"}})
		c.Writer.Flush()
	} else {
		c.Header("Content-Type", "application/json")
		if gemini {
			_ = s.writeGoogleError(c, http.StatusBadGateway, msg)
		} else {
			_ = s.writeClaudeError(c, http.StatusBadGateway, "upstream_error", msg)
		}
	}
	return errAntigravityClientVersion
}
