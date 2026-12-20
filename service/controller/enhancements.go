package controller

import (
	"encoding/json"
	"fmt"
	"net"

	"github.com/xtls/xray-core/infra/conf"
)

// IsLoopbackListen reports whether the given listen address only binds to the
// loopback interface. The metrics app of xray-core exposes /debug/pprof and
// /debug/vars, so it must never be bound to a public address.
func IsLoopbackListen(listen string) bool {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// addTUNInbound registers a TUN inbound handler when TUNConfig is enabled.
// Introduced in Xray-core v26.1.23. The TUN inbound allows transparent
// proxying on the node host itself.
func (c *Controller) addTUNInbound() error {
	tc := c.config.TUNConfig
	if tc == nil || !tc.Enable {
		return nil
	}

	tag := tc.Tag
	if tag == "" {
		tag = fmt.Sprintf("tun_%s", c.Tag)
	}

	// TUN inbound settings are forwarded verbatim from config; if empty,
	// use a minimal default that lets xray-core pick an interface address.
	settings := tc.SettingsRaw
	if len(settings) == 0 {
		settings = json.RawMessage(`{}`)
	}

	inboundDetourConfig := &conf.InboundDetourConfig{
		Protocol: "tun",
		Tag:      tag,
		Settings: &settings,
		PortList: &conf.PortList{}, // TUN does not use a real port, but the builder requires a non-nil value
	}

	inboundConfig, err := inboundDetourConfig.Build()
	if err != nil {
		return fmt.Errorf("build TUN inbound failed: %w", err)
	}
	return c.addInbound(inboundConfig)
}

// startMetricsServer validates the metrics configuration. The actual HTTP
// listener is owned by xray-core's app/metrics, which is registered in
// panel.loadCore. Note that xray-core v26.9.30's metrics app only serves
// /debug/vars (expvar) and /debug/pprof/* — there is no Prometheus /metrics
// endpoint.
func (c *Controller) startMetricsServer() error {
	mc := c.config.MetricsConfig
	if mc == nil || !mc.Enable {
		return nil
	}
	if mc.Listen == "" {
		return fmt.Errorf("MetricsConfig enabled but Listen is empty")
	}
	if !IsLoopbackListen(mc.Listen) {
		return fmt.Errorf("MetricsConfig.Listen %q is not a loopback address; "+
			"the metrics app exposes /debug/pprof and /debug/vars and must not be publicly reachable", mc.Listen)
	}
	c.logger.Printf("Metrics app enabled on http://%s (endpoints: /debug/vars, /debug/pprof/)", mc.Listen)
	return nil
}

// applyEnhancements wires up all v26.x enhancements after the main inbound
// is registered. Errors are logged but non-fatal to preserve node availability.
func (c *Controller) applyEnhancements() {
	if c.config.TUNConfig != nil && c.config.TUNConfig.Enable {
		if err := c.addTUNInbound(); err != nil {
			c.logger.Printf("TUN inbound failed: %s", err)
		} else {
			c.logger.Printf("TUN inbound registered")
		}
	}

	if c.config.MetricsConfig != nil && c.config.MetricsConfig.Enable {
		if err := c.startMetricsServer(); err != nil {
			c.logger.Printf("Metrics server failed: %s", err)
		}
	}
}
