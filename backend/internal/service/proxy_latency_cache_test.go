package service

import "context"

type stubProxyLatencyCache struct {
	data map[int64]*ProxyLatencyInfo
}

func (c *stubProxyLatencyCache) GetProxyLatencies(_ context.Context, ids []int64) (map[int64]*ProxyLatencyInfo, error) {
	out := make(map[int64]*ProxyLatencyInfo, len(ids))
	for _, id := range ids {
		if info, ok := c.data[id]; ok {
			out[id] = info
		}
	}
	return out, nil
}

func (c *stubProxyLatencyCache) SetProxyLatency(_ context.Context, proxyID int64, info *ProxyLatencyInfo) error {
	if c.data == nil {
		c.data = make(map[int64]*ProxyLatencyInfo)
	}
	c.data[proxyID] = info
	return nil
}
