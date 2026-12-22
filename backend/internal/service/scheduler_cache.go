package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

const (
	SchedulerModeSingle = "single"
	SchedulerModeMixed  = "mixed"
	SchedulerModeForced = "forced"

	// SchedulerAllPoolGroupID 标识管理员全号池统一调度分桶（跨所有分组调度该平台全部可用账号）。
	SchedulerAllPoolGroupID int64 = -1
)

// WithAllPoolScheduling 标记当前请求由管理员全号池 Key 发起，可跨全部分组调度已批准账号。
func WithAllPoolScheduling(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, ctxkey.AllPoolScheduling, true)
}

// IsAllPoolScheduling 判断当前请求是否启用管理员全号池统一调度。
func IsAllPoolScheduling(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, ok := ctx.Value(ctxkey.AllPoolScheduling).(bool)
	return ok && v
}

// WithDefaultPlatform 为未绑定单一分组的请求设置默认目标平台（保留混合调度语义）。
func WithDefaultPlatform(ctx context.Context, platform string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, ctxkey.DefaultPlatform, strings.TrimSpace(platform))
}

// DefaultPlatformFromContext 读取默认目标平台提示。
func DefaultPlatformFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(ctxkey.DefaultPlatform).(string)
	return strings.TrimSpace(v)
}

// AccountListOwnerFilter 定义管理员账号列表按来源（platform/supplier）与供号主体筛选的条件。
type AccountListOwnerFilter struct {
	OwnerType  string
	SupplierID int64
}

func WithAccountListOwnerFilter(ctx context.Context, filter AccountListOwnerFilter) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	filter.OwnerType = strings.TrimSpace(filter.OwnerType)
	if filter.OwnerType == "" && filter.SupplierID <= 0 {
		return ctx
	}
	return context.WithValue(ctx, ctxkey.AccountListOwnerFilter, filter)
}

func AccountListOwnerFilterFromContext(ctx context.Context) (AccountListOwnerFilter, bool) {
	if ctx == nil {
		return AccountListOwnerFilter{}, false
	}
	v, ok := ctx.Value(ctxkey.AccountListOwnerFilter).(AccountListOwnerFilter)
	if !ok || (v.OwnerType == "" && v.SupplierID <= 0) {
		return AccountListOwnerFilter{}, false
	}
	return v, true
}

type SchedulerBucket struct {
	GroupID  int64
	Platform string
	Mode     string
}

func (b SchedulerBucket) String() string {
	return fmt.Sprintf("%d:%s:%s", b.GroupID, b.Platform, b.Mode)
}

func ParseSchedulerBucket(raw string) (SchedulerBucket, bool) {
	parts := strings.Split(raw, ":")
	if len(parts) != 3 {
		return SchedulerBucket{}, false
	}
	groupID, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return SchedulerBucket{}, false
	}
	if parts[1] == "" || parts[2] == "" {
		return SchedulerBucket{}, false
	}
	return SchedulerBucket{
		GroupID:  groupID,
		Platform: parts[1],
		Mode:     parts[2],
	}, true
}

// SchedulerCache 负责调度快照与账号快照的缓存读写。
type SchedulerCache interface {
	// GetSnapshot 读取快照并返回命中与否（ready + active + 数据完整）。
	GetSnapshot(ctx context.Context, bucket SchedulerBucket) ([]*Account, bool, error)
	// SetSnapshot 写入快照并切换激活版本。
	SetSnapshot(ctx context.Context, bucket SchedulerBucket, accounts []Account) error
	// GetAccount 获取单账号快照。
	GetAccount(ctx context.Context, accountID int64) (*Account, error)
	// SetAccount 写入单账号快照（包含不可调度状态）。
	SetAccount(ctx context.Context, account *Account) error
	// DeleteAccount 删除单账号快照。
	DeleteAccount(ctx context.Context, accountID int64) error
	// UpdateLastUsed 批量更新账号的最后使用时间。
	UpdateLastUsed(ctx context.Context, updates map[int64]time.Time) error
	// TryLockBucket 尝试获取分桶重建锁。
	TryLockBucket(ctx context.Context, bucket SchedulerBucket, ttl time.Duration) (bool, error)
	// UnlockBucket 释放分桶重建锁。
	UnlockBucket(ctx context.Context, bucket SchedulerBucket) error
	// ListBuckets 返回已注册的分桶集合。
	ListBuckets(ctx context.Context) ([]SchedulerBucket, error)
	// GetOutboxWatermark 读取 outbox 水位。
	GetOutboxWatermark(ctx context.Context) (int64, error)
	// SetOutboxWatermark 保存 outbox 水位。
	SetOutboxWatermark(ctx context.Context, id int64) error
}
