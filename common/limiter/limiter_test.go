package limiter

import (
	"sync"
	"testing"
	"time"

	"github.com/eko/gocache/lib/v4/cache"
	"github.com/eko/gocache/lib/v4/marshaler"
	goCacheStore "github.com/eko/gocache/store/go_cache/v4"
	goCache "github.com/patrickmn/go-cache"

	"github.com/XrayR-project/XrayR/api"
)

func newTestInboundInfo() *InboundInfo {
	gs := goCacheStore.NewGoCache(goCache.New(60*time.Second, time.Minute))
	cm := cache.NewChain[any](cache.New[any](gs))
	info := &InboundInfo{
		Tag:          "tag1",
		UserInfo:     new(sync.Map),
		BucketHub:    new(sync.Map),
		UserOnlineIP: new(sync.Map),
	}
	info.GlobalLimit.config = &GlobalDeviceLimitConfig{Enable: true, Timeout: 1, Expiry: 60}
	info.GlobalLimit.globalOnlineIP = marshaler.New(cm)
	return info
}

// waitForPush waits for the asynchronous cache write performed by pushIP.
func waitForPush() { time.Sleep(150 * time.Millisecond) }

// TestGlobalLimitAllowsExactlyDeviceLimit guards against the off-by-one that
// previously let deviceLimit+1 devices through.
func TestGlobalLimitAllowsExactlyDeviceLimit(t *testing.T) {
	info := newTestInboundInfo()
	email := "tag1|user@x|1"

	if globalLimit(info, email, 1, "10.0.0.1", 2) {
		t.Fatal("1st device must be allowed")
	}
	waitForPush()
	if globalLimit(info, email, 1, "10.0.0.2", 2) {
		t.Fatal("2nd device must be allowed")
	}
	waitForPush()
	if !globalLimit(info, email, 1, "10.0.0.3", 2) {
		t.Fatal("3rd device must be rejected when deviceLimit=2")
	}
	// A device that is already part of the set must never be rejected.
	if globalLimit(info, email, 1, "10.0.0.1", 2) {
		t.Fatal("already known device must not be rejected")
	}
}

// TestGlobalLimitKeyIsSharedAcrossNodes ensures the key does not embed the node
// tag nor the device limit, so all nodes share one online-IP set per user.
func TestGlobalLimitKeyIsSharedAcrossNodes(t *testing.T) {
	k1 := globalLimitKey("V2ray_0.0.0.0_443|user@x|1")
	k2 := globalLimitKey("Trojan_0.0.0.0_8443|user@x|1")
	if k1 != k2 {
		t.Fatalf("keys must match across nodes: %q vs %q", k1, k2)
	}
	if k1 != "user@x|1" {
		t.Fatalf("unexpected key: %q", k1)
	}
	if got := globalLimitKey("weird"); got != "weird" {
		t.Fatalf("fallback key = %q, want %q", got, "weird")
	}
}

// TestLocalDeviceLimit verifies the per-node device limit.
func TestLocalDeviceLimit(t *testing.T) {
	l := New()
	users := []api.UserInfo{{UID: 1, Email: "user@x", DeviceLimit: 2}}
	if err := l.AddInboundLimiter("tag1", 0, &users, nil); err != nil {
		t.Fatal(err)
	}
	for i, ip := range []string{"192.168.0.1", "192.168.0.2"} {
		if _, _, reject := l.GetUserBucket("tag1", "tag1|user@x|1", ip); reject {
			t.Fatalf("device %d must be allowed", i+1)
		}
	}
	if _, _, reject := l.GetUserBucket("tag1", "tag1|user@x|1", "192.168.0.3"); !reject {
		t.Fatal("3rd device must be rejected when deviceLimit=2")
	}
}
