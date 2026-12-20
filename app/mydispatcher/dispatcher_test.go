package mydispatcher_test

import (
	"testing"

	"github.com/xtls/xray-core/app/proxyman"
	"github.com/xtls/xray-core/app/stats"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/routing"

	"github.com/XrayR-project/XrayR/app/mydispatcher"
	_ "github.com/XrayR-project/XrayR/cmd/distro/all"
)

// TestDispatcherReplacesCoreDispatcher guards the invariant that XrayR's
// dispatcher is the one proxies actually dispatch through. If this fails,
// rate limiting, device limiting and audit rules are silently disabled,
// because every proxy resolves its dispatcher via routing.DispatcherType().
func TestDispatcherReplacesCoreDispatcher(t *testing.T) {
	config := &core.Config{
		App: []*serial.TypedMessage{
			serial.ToTypedMessage(&mydispatcher.Config{}),
			serial.ToTypedMessage(&stats.Config{}),
			serial.ToTypedMessage(&proxyman.InboundConfig{}),
			serial.ToTypedMessage(&proxyman.OutboundConfig{}),
		},
	}

	server, err := core.New(config)
	if err != nil {
		t.Fatalf("core.New: %v", err)
	}
	defer server.Close()

	feature := server.GetFeature(routing.DispatcherType())
	if _, ok := feature.(*mydispatcher.DefaultDispatcher); !ok {
		t.Fatalf("routing.DispatcherType() resolved to %T, want *mydispatcher.DefaultDispatcher; "+
			"rate limiting, device limiting and audit rules would be silently disabled", feature)
	}
}
