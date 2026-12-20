// Package controller Package generate the InboundConfig used by add inbound
package controller

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/sagernet/sing-shadowsocks/shadowaead_2022"
	C "github.com/sagernet/sing/common"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf"

	"github.com/XrayR-project/XrayR/api"
	"github.com/XrayR-project/XrayR/common/mylego"
)

// pqePrefix is the mandatory prefix of VLESS post-quantum encryption strings
// understood by xray-core (mlkem768x25519plus.<mode>.<from>-<to>s.<padding>).
const pqePrefix = "mlkem768x25519plus."

// InboundBuilder build Inbound config for different protocol
func InboundBuilder(config *Config, nodeInfo *api.NodeInfo, tag string) (*core.InboundHandlerConfig, error) {
	inboundDetourConfig := &conf.InboundDetourConfig{}
	// Build Listen IP address
	if nodeInfo.NodeType == "Shadowsocks-Plugin" {
		// Shdowsocks listen in 127.0.0.1 for safety
		inboundDetourConfig.ListenOn = &conf.Address{Address: net.ParseAddress("127.0.0.1")}
	} else if config.ListenIP != "" {
		ipAddress := net.ParseAddress(config.ListenIP)
		inboundDetourConfig.ListenOn = &conf.Address{Address: ipAddress}
	}

	// Build Port
	portList := &conf.PortList{
		Range: []conf.PortRange{{From: nodeInfo.Port, To: nodeInfo.Port}},
	}
	inboundDetourConfig.PortList = portList
	// Build Tag
	inboundDetourConfig.Tag = tag
	// SniffingConfig
	sniffingConfig := &conf.SniffingConfig{
		Enabled:      true,
		DestOverride: conf.StringList{"http", "tls", "quic", "fakedns"},
	}
	if config.DisableSniffing {
		sniffingConfig.Enabled = false
	}
	inboundDetourConfig.SniffingConfig = sniffingConfig

	var (
		protocol      string
		streamSetting *conf.StreamConfig
		setting       json.RawMessage
	)

	var proxySetting any
	// Build Protocol and Protocol setting
	switch nodeInfo.NodeType {
	case "V2ray", "Vmess", "Vless":
		if nodeInfo.EnableVless || (nodeInfo.NodeType == "Vless" && nodeInfo.NodeType != "Vmess") {
			protocol = "vless"
			// Determine decryption string: PQE overrides "none" when enabled.
			// PQE requires a full mlkem768x25519plus string with padding material;
			// operators must provide both Decryption (inbound) and Encryption (users).
			// XrayR does not fabricate key material, and an inbound that requires PQE
			// while its users carry no Encryption string would silently break every
			// user, so both values are validated here.
			decryption := "none"
			if nodeInfo.VlessDecryption != "" && nodeInfo.VlessDecryption != "none" {
				// Panel-provided VLESS decryption string (e.g. Xboard vless
				// encryption settings) takes precedence over local PQEConfig.
				if !strings.HasPrefix(nodeInfo.VlessDecryption, pqePrefix) {
					return nil, fmt.Errorf("VLESS decryption from panel must start with %q, got %q", pqePrefix, nodeInfo.VlessDecryption)
				}
				decryption = nodeInfo.VlessDecryption
			} else if config.PQEConfig != nil && config.PQEConfig.Enable {
				if config.PQEConfig.Decryption == "" {
					return nil, errors.New("PQEConfig is enabled but Decryption is empty; provide a full mlkem768x25519plus string")
				}
				if config.PQEConfig.Encryption == "" {
					return nil, errors.New("PQEConfig is enabled but Encryption is empty; provide a full mlkem768x25519plus string compatible with Decryption")
				}
				if !strings.HasPrefix(config.PQEConfig.Decryption, pqePrefix) {
					return nil, fmt.Errorf("PQEConfig.Decryption must start with %q, got %q", pqePrefix, config.PQEConfig.Decryption)
				}
				if !strings.HasPrefix(config.PQEConfig.Encryption, pqePrefix) {
					return nil, fmt.Errorf("PQEConfig.Encryption must start with %q, got %q", pqePrefix, config.PQEConfig.Encryption)
				}
				decryption = config.PQEConfig.Decryption
			}
			// Enable fallback
			if config.EnableFallback {
				fallbackConfigs, err := buildVlessFallbacks(config.FallBackConfigs)
				if err == nil {
					proxySetting = &conf.VLessInboundConfig{
						Decryption: decryption,
						Fallbacks:  fallbackConfigs,
					}
				} else {
					return nil, err
				}
			} else {
				proxySetting = &conf.VLessInboundConfig{
					Decryption: decryption,
				}
			}
		} else {
			protocol = "vmess"
			proxySetting = &conf.VMessInboundConfig{}
		}
	case "Trojan":
		protocol = "trojan"
		// Enable fallback
		if config.EnableFallback {
			fallbackConfigs, err := buildTrojanFallbacks(config.FallBackConfigs)
			if err == nil {
				proxySetting = &conf.TrojanServerConfig{
					Fallbacks: fallbackConfigs,
				}
			} else {
				return nil, err
			}
		} else {
			proxySetting = &conf.TrojanServerConfig{}
		}
	case "Shadowsocks", "Shadowsocks-Plugin":
		protocol = "shadowsocks"
		cipher := strings.ToLower(nodeInfo.CypherMethod)

		proxySetting = &conf.ShadowsocksServerConfig{
			Cipher:   cipher,
			Password: nodeInfo.ServerKey, // shadowsocks2022 shareKey
		}

		proxySetting, _ := proxySetting.(*conf.ShadowsocksServerConfig)
		if C.Contains(shadowaead_2022.List, cipher) {
			// shadowsocks2022's password == user PSK; its decoded length must
			// match the cipher key length (16 bytes for aes-128, 32 for aes-256).
			// xray-core only supports multi-user mode for the aes-blake3 ciphers.
			var keyLen int
			switch cipher {
			case "2022-blake3-aes-128-gcm":
				keyLen = 16
			case "2022-blake3-aes-256-gcm":
				keyLen = 32
			default:
				return nil, fmt.Errorf("unsupported Shadowsocks 2022 cipher %q: xray-core multi-user mode only supports 2022-blake3-aes-128-gcm and 2022-blake3-aes-256-gcm", cipher)
			}
			b := make([]byte, keyLen)
			rand.Read(b)
			proxySetting.Users = append(proxySetting.Users, &conf.ShadowsocksUserConfig{
				Password: base64.StdEncoding.EncodeToString(b),
			})
		} else {
			// shadowsocks must have a random password
			b := make([]byte, 32)
			rand.Read(b)
			proxySetting.Password = hex.EncodeToString(b)
		}

		proxySetting.NetworkList = &conf.NetworkList{"tcp", "udp"}

	case "dokodemo-door":
		protocol = "dokodemo-door"
		proxySetting = struct {
			Host        string   `json:"address"`
			NetworkList []string `json:"network"`
		}{
			// Do not use "v1.mux.cool": xray-core intercepts that address as a
			// mux.cool destination before routing, so the Shadowsocks-Plugin
			// transport inbound would try to demux raw traffic as mux frames.
			// The actual forwarding target is set by OutboundBuilder's Redirect.
			Host:        "127.0.0.1",
			NetworkList: []string{"tcp", "udp"},
		}
	default:
		return nil, fmt.Errorf("unsupported node type: %s, Only support: V2ray, Trojan, Shadowsocks, and Shadowsocks-Plugin", nodeInfo.NodeType)
	}

	setting, err := json.Marshal(proxySetting)
	if err != nil {
		return nil, fmt.Errorf("marshal proxy %s config failed: %s", nodeInfo.NodeType, err)
	}
	inboundDetourConfig.Protocol = protocol
	inboundDetourConfig.Settings = &setting

	// Build streamSettings
	streamSetting = new(conf.StreamConfig)
	transportProtocol := conf.TransportProtocol(nodeInfo.TransportProtocol)
	networkType, err := transportProtocol.Build()
	if err != nil {
		return nil, fmt.Errorf("convert TransportProtocol failed: %s", err)
	}

	acceptProxyProtocol := config.EnableProxyProtocol || nodeInfo.AcceptProxyProtocol
	switch networkType {
	case "tcp":
		tcpSetting := &conf.TCPConfig{
			AcceptProxyProtocol: acceptProxyProtocol,
			HeaderConfig:        nodeInfo.Header,
		}
		streamSetting.TCPSettings = tcpSetting
	case "websocket":
		headers := make(map[string]string)
		headers["Host"] = nodeInfo.Host
		wsSettings := &conf.WebSocketConfig{
			AcceptProxyProtocol: acceptProxyProtocol,
			Host:                nodeInfo.Host,
			Path:                nodeInfo.Path,
			Headers:             headers,
		}
		streamSetting.WSSettings = wsSettings
	case "grpc":
		grpcSettings := &conf.GRPCConfig{
			ServiceName: nodeInfo.ServiceName,
			Authority:   nodeInfo.Authority,
		}
		streamSetting.GRPCSettings = grpcSettings
	case "httpupgrade":
		httpupgradeSettings := &conf.HttpUpgradeConfig{
			Headers:             withoutHostHeader(nodeInfo.Headers),
			Path:                nodeInfo.Path,
			Host:                nodeInfo.Host,
			AcceptProxyProtocol: acceptProxyProtocol,
		}
		streamSetting.HTTPUPGRADESettings = httpupgradeSettings
	case "splithttp", "xhttp":
		splithttpSetting := &conf.SplitHTTPConfig{
			Path: nodeInfo.Path,
			Host: nodeInfo.Host,
		}
		// Apply extended XHTTP options introduced in Xray-core v26.x
		if xc := nodeInfo.XHTTPConfig; xc != nil {
			splithttpSetting.Mode = xc.Mode
			splithttpSetting.XPaddingObfsMode = xc.XPaddingObfsMode
			splithttpSetting.NoGRPCHeader = xc.NoGRPCHeader
			if xc.ScMaxEachPostBytes.From > 0 || xc.ScMaxEachPostBytes.To > 0 {
				splithttpSetting.ScMaxEachPostBytes = conf.Int32Range{
					From: xc.ScMaxEachPostBytes.From,
					To:   xc.ScMaxEachPostBytes.To,
				}
			}
			if xc.ScMinPostsIntervalMs.From > 0 || xc.ScMinPostsIntervalMs.To > 0 {
				splithttpSetting.ScMinPostsIntervalMs = conf.Int32Range{
					From: xc.ScMinPostsIntervalMs.From,
					To:   xc.ScMinPostsIntervalMs.To,
				}
			}
			splithttpSetting.Xmux = conf.XmuxConfig{
				MaxConcurrency: conf.Int32Range{
					From: xc.Xmux.MaxConcurrency.From,
					To:   xc.Xmux.MaxConcurrency.To,
				},
				MaxConnections: conf.Int32Range{
					From: xc.Xmux.MaxConnections.From,
					To:   xc.Xmux.MaxConnections.To,
				},
				CMaxReuseTimes: conf.Int32Range{
					From: xc.Xmux.CMaxReuseTimes.From,
					To:   xc.Xmux.CMaxReuseTimes.To,
				},
				HMaxRequestTimes: conf.Int32Range{
					From: xc.Xmux.HMaxRequestTimes.From,
					To:   xc.Xmux.HMaxRequestTimes.To,
				},
				HMaxReusableSecs: conf.Int32Range{
					From: xc.Xmux.HMaxReusableSecs.From,
					To:   xc.Xmux.HMaxReusableSecs.To,
				},
				HKeepAlivePeriod: xc.Xmux.HKeepAlivePeriod,
			}
			splithttpSetting.Extra = xc.Extra
		}
		streamSetting.SplitHTTPSettings = splithttpSetting
	}
	streamSetting.Network = &transportProtocol

	// Build TLS and REALITY settings
	var isREALITY bool
	if nodeInfo.REALITYConfig != nil && nodeInfo.EnableREALITY && (config.DisableLocalREALITYConfig || !config.EnableREALITY) {
		isREALITY = true
		streamSetting.Security = "reality"

		r := nodeInfo.REALITYConfig
		show := false
		if config.REALITYConfigs != nil {
			show = config.REALITYConfigs.Show
		}
		streamSetting.REALITYSettings = &conf.REALITYConfig{
			Show:         show,
			Dest:         []byte(`"` + r.Dest + `"`),
			Xver:         r.ProxyProtocolVer,
			ServerNames:  r.ServerNames,
			PrivateKey:   r.PrivateKey,
			MinClientVer: r.MinClientVer,
			MaxClientVer: r.MaxClientVer,
			MaxTimeDiff:  r.MaxTimeDiff,
			ShortIds:     r.ShortIds,
		}
	} else if !config.DisableLocalREALITYConfig && config.EnableREALITY && config.REALITYConfigs != nil {
		isREALITY = true
		streamSetting.Security = "reality"

		streamSetting.REALITYSettings = &conf.REALITYConfig{
			Show:         config.REALITYConfigs.Show,
			Dest:         []byte(`"` + config.REALITYConfigs.Dest + `"`),
			Xver:         config.REALITYConfigs.ProxyProtocolVer,
			ServerNames:  config.REALITYConfigs.ServerNames,
			PrivateKey:   config.REALITYConfigs.PrivateKey,
			MinClientVer: config.REALITYConfigs.MinClientVer,
			MaxClientVer: config.REALITYConfigs.MaxClientVer,
			MaxTimeDiff:  config.REALITYConfigs.MaxTimeDiff,
			ShortIds:     config.REALITYConfigs.ShortIds,
		}
	}

	if !isREALITY && nodeInfo.EnableTLS && config.CertConfig.CertMode != "none" {
		streamSetting.Security = "tls"
		certFile, keyFile, err := getCertFile(config.CertConfig)
		if err != nil {
			return nil, err
		}
		tlsSettings := &conf.TLSConfig{
			RejectUnknownSNI: config.CertConfig.RejectUnknownSni,
		}
		tlsSettings.Certs = append(tlsSettings.Certs, &conf.TLSCertConfig{CertFile: certFile, KeyFile: keyFile, OcspStapling: 3600})
		streamSetting.TLSSettings = tlsSettings
	}

	// Support ProxyProtocol for any transport protocol
	if networkType != "tcp" && networkType != "ws" && acceptProxyProtocol {
		sockoptConfig := &conf.SocketConfig{
			AcceptProxyProtocol: config.EnableProxyProtocol,
		}
		streamSetting.SocketSettings = sockoptConfig
	}
	inboundDetourConfig.StreamSetting = streamSetting

	return inboundDetourConfig.Build()
}

// withoutHostHeader removes any Host header from a header map. xray-core's
// HTTPUpgrade transport requires Host to be passed via HttpUpgradeConfig.Host.
func withoutHostHeader(headers map[string]string) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	out := make(map[string]string, len(headers))
	for k, v := range headers {
		if strings.EqualFold(k, "host") {
			continue
		}
		out[k] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func getCertFile(certConfig *mylego.CertConfig) (certFile string, keyFile string, err error) {
	switch certConfig.CertMode {
	case "file":
		if certConfig.CertFile == "" || certConfig.KeyFile == "" {
			return "", "", fmt.Errorf("cert file path or key file path not exist")
		}
		return certConfig.CertFile, certConfig.KeyFile, nil
	case "dns":
		lego, err := mylego.New(certConfig)
		if err != nil {
			return "", "", err
		}
		certPath, keyPath, err := lego.DNSCert()
		if err != nil {
			return "", "", err
		}
		return certPath, keyPath, err
	case "http", "tls":
		lego, err := mylego.New(certConfig)
		if err != nil {
			return "", "", err
		}
		certPath, keyPath, err := lego.HTTPCert()
		if err != nil {
			return "", "", err
		}
		return certPath, keyPath, err
	default:
		return "", "", fmt.Errorf("unsupported certmode: %s", certConfig.CertMode)
	}
}

func buildVlessFallbacks(fallbackConfigs []*FallBackConfig) ([]*conf.VLessInboundFallback, error) {
	if fallbackConfigs == nil {
		return nil, fmt.Errorf("you must provide FallBackConfigs")
	}

	vlessFallBacks := make([]*conf.VLessInboundFallback, len(fallbackConfigs))
	for i, c := range fallbackConfigs {

		if c.Dest == "" {
			return nil, fmt.Errorf("dest is required for fallback failed")
		}

		var dest json.RawMessage
		dest, err := json.Marshal(c.Dest)
		if err != nil {
			return nil, fmt.Errorf("marshal dest %s config failed: %s", dest, err)
		}
		vlessFallBacks[i] = &conf.VLessInboundFallback{
			Name: c.SNI,
			Alpn: c.Alpn,
			Path: c.Path,
			Dest: dest,
			Xver: c.ProxyProtocolVer,
		}
	}
	return vlessFallBacks, nil
}

func buildTrojanFallbacks(fallbackConfigs []*FallBackConfig) ([]*conf.TrojanInboundFallback, error) {
	if fallbackConfigs == nil {
		return nil, fmt.Errorf("you must provide FallBackConfigs")
	}

	trojanFallBacks := make([]*conf.TrojanInboundFallback, len(fallbackConfigs))
	for i, c := range fallbackConfigs {

		if c.Dest == "" {
			return nil, fmt.Errorf("dest is required for fallback failed")
		}

		var dest json.RawMessage
		dest, err := json.Marshal(c.Dest)
		if err != nil {
			return nil, fmt.Errorf("marshal dest %s config failed: %s", dest, err)
		}
		trojanFallBacks[i] = &conf.TrojanInboundFallback{
			Name: c.SNI,
			Alpn: c.Alpn,
			Path: c.Path,
			Dest: dest,
			Xver: c.ProxyProtocolVer,
		}
	}
	return trojanFallBacks, nil
}
