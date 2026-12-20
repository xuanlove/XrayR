package controller

import (
	"encoding/json"

	"github.com/XrayR-project/XrayR/common/limiter"
	"github.com/XrayR-project/XrayR/common/mylego"
)

type Config struct {
	ListenIP             string             `mapstructure:"ListenIP"`
	SendIP               string             `mapstructure:"SendIP"`
	UpdatePeriodic       int                `mapstructure:"UpdatePeriodic"`
	CertConfig           *mylego.CertConfig `mapstructure:"CertConfig"`
	EnableDNS            bool               `mapstructure:"EnableDNS"`
	DNSType              string             `mapstructure:"DNSType"`
	DisableUploadTraffic bool               `mapstructure:"DisableUploadTraffic"`
	DisableGetRule       bool               `mapstructure:"DisableGetRule"`
	EnableProxyProtocol  bool               `mapstructure:"EnableProxyProtocol"`
	// AllowPrivateOutbound allows the freedom outbound to dial private,
	// loopback and LAN destinations. xray-core v26 blocks those targets by
	// default for proxy inbounds; keep false unless internal proxying is needed.
	AllowPrivateOutbound      bool                             `mapstructure:"AllowPrivateOutbound"`
	EnableFallback            bool                             `mapstructure:"EnableFallback"`
	DisableIVCheck            bool                             `mapstructure:"DisableIVCheck"`
	DisableSniffing           bool                             `mapstructure:"DisableSniffing"`
	AutoSpeedLimitConfig      *AutoSpeedLimitConfig            `mapstructure:"AutoSpeedLimitConfig"`
	GlobalDeviceLimitConfig   *limiter.GlobalDeviceLimitConfig `mapstructure:"GlobalDeviceLimitConfig"`
	FallBackConfigs           []*FallBackConfig                `mapstructure:"FallBackConfigs"`
	DisableLocalREALITYConfig bool                             `mapstructure:"DisableLocalREALITYConfig"`
	EnableREALITY             bool                             `mapstructure:"EnableREALITY"`
	REALITYConfigs            *REALITYConfig                   `mapstructure:"REALITYConfigs"`
	// VLESS Post-Quantum Encryption (Xray-core v26.6.22+, mlkem768x25519plus).
	// When enabled, both Decryption (inbound) and Encryption (per user) must be
	// provided; XrayR does not fabricate key material.
	PQEConfig *PQEConfig `mapstructure:"PQEConfig"`
	// TUN inbound configuration (Xray-core v26.1.23+). When non-nil, an additional
	// TUN inbound is registered for transparent proxying on the node.
	TUNConfig *TUNConfig `mapstructure:"TUNConfig"`
	// MetricsConfig enables xray-core's app/metrics HTTP listener.
	// Note: xray-core v26.9.30 serves /debug/vars (expvar) and /debug/pprof/*
	// only — there is no Prometheus /metrics endpoint. Listen must be loopback.
	MetricsConfig *MetricsConfig `mapstructure:"MetricsConfig"`
}

// PQEConfig configures VLESS Post-Quantum Encryption.
// The string format is: mlkem768x25519plus.<mode>.<from>-<to>s.<padding/base64>
// where mode in {native, xorpub, random}.
type PQEConfig struct {
	// Enable turns on PQE for the VLESS inbound and its users.
	Enable bool `mapstructure:"Enable"`
	// Decryption is the PQE decryption string for the inbound. Required when Enable is true.
	Decryption string `mapstructure:"Decryption"`
	// Encryption is the PQE encryption string applied to each VLESS user.
	// Required when Enable is true and must be compatible with Decryption.
	Encryption string `mapstructure:"Encryption"`
}

// TUNConfig configures a TUN inbound. Xray-core's TUN inbound requires a JSON
// settings blob; XrayR forwards SettingsRaw verbatim to xray-core.
type TUNConfig struct {
	Enable      bool            `mapstructure:"Enable"`
	Name        string          `mapstructure:"Name"`
	Tag         string          `mapstructure:"Tag"`
	SettingsRaw json.RawMessage `mapstructure:"Settings"`
}

// MetricsConfig configures xray-core's app/metrics listener.
type MetricsConfig struct {
	Enable bool   `mapstructure:"Enable"`
	Listen string `mapstructure:"Listen"` // must be a loopback address, e.g. "127.0.0.1:9090"
}

type AutoSpeedLimitConfig struct {
	Limit         int `mapstructure:"Limit"` // mbps
	WarnTimes     int `mapstructure:"WarnTimes"`
	LimitSpeed    int `mapstructure:"LimitSpeed"`    // mbps
	LimitDuration int `mapstructure:"LimitDuration"` // minute
}

type FallBackConfig struct {
	SNI              string `mapstructure:"SNI"`
	Alpn             string `mapstructure:"Alpn"`
	Path             string `mapstructure:"Path"`
	Dest             string `mapstructure:"Dest"`
	ProxyProtocolVer uint64 `mapstructure:"ProxyProtocolVer"`
}

type REALITYConfig struct {
	Show             bool     `mapstructure:"Show"`
	Dest             string   `mapstructure:"Dest"`
	ProxyProtocolVer uint64   `mapstructure:"ProxyProtocolVer"`
	ServerNames      []string `mapstructure:"ServerNames"`
	PrivateKey       string   `mapstructure:"PrivateKey"`
	MinClientVer     string   `mapstructure:"MinClientVer"`
	MaxClientVer     string   `mapstructure:"MaxClientVer"`
	MaxTimeDiff      uint64   `mapstructure:"MaxTimeDiff"`
	ShortIds         []string `mapstructure:"ShortIds"`
}
