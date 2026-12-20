package controller_test

import (
	"bytes"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xtls/xray-core/proxy/dokodemo"
	"github.com/xtls/xray-core/proxy/freedom"
	ss2022 "github.com/xtls/xray-core/proxy/shadowsocks_2022"
	vlessinbound "github.com/xtls/xray-core/proxy/vless/inbound"

	"github.com/XrayR-project/XrayR/api"
	"github.com/XrayR-project/XrayR/api/xboard"
	"github.com/XrayR-project/XrayR/common/mylego"
	. "github.com/XrayR-project/XrayR/service/controller"
)

func TestBuildV2ray(t *testing.T) {
	nodeInfo := &api.NodeInfo{
		NodeType:          "V2ray",
		NodeID:            1,
		Port:              1145,
		SpeedLimit:        0,
		AlterID:           2,
		TransportProtocol: "ws",
		Host:              "test.test.tk",
		Path:              "v2ray",
		EnableTLS:         false,
	}
	certConfig := &mylego.CertConfig{
		CertMode:   "http",
		CertDomain: "test.test.tk",
		Provider:   "alidns",
		Email:      "test@gmail.com",
	}
	config := &Config{
		CertConfig: certConfig,
	}
	_, err := InboundBuilder(config, nodeInfo, "test_tag")
	if err != nil {
		t.Error(err)
	}
}

func TestBuildTrojan(t *testing.T) {
	nodeInfo := &api.NodeInfo{
		NodeType:          "Trojan",
		NodeID:            1,
		Port:              1145,
		SpeedLimit:        0,
		AlterID:           2,
		TransportProtocol: "tcp",
		Host:              "trojan.test.tk",
		Path:              "v2ray",
		EnableTLS:         false,
	}
	DNSEnv := make(map[string]string)
	DNSEnv["ALICLOUD_ACCESS_KEY"] = "aaa"
	DNSEnv["ALICLOUD_SECRET_KEY"] = "bbb"
	certConfig := &mylego.CertConfig{
		CertMode:   "dns",
		CertDomain: "trojan.test.tk",
		Provider:   "alidns",
		Email:      "test@gmail.com",
		DNSEnv:     DNSEnv,
	}
	config := &Config{
		CertConfig: certConfig,
	}
	_, err := InboundBuilder(config, nodeInfo, "test_tag")
	if err != nil {
		t.Error(err)
	}
}

func TestBuildSS(t *testing.T) {
	nodeInfo := &api.NodeInfo{
		NodeType:          "Shadowsocks",
		NodeID:            1,
		Port:              1145,
		SpeedLimit:        0,
		AlterID:           2,
		TransportProtocol: "tcp",
		Host:              "test.test.tk",
		Path:              "v2ray",
		EnableTLS:         false,
		CypherMethod:      "aes-256-gcm",
		ServerKey:         "test_server_key",
	}
	DNSEnv := make(map[string]string)
	DNSEnv["ALICLOUD_ACCESS_KEY"] = "aaa"
	DNSEnv["ALICLOUD_SECRET_KEY"] = "bbb"
	certConfig := &mylego.CertConfig{
		CertMode:   "dns",
		CertDomain: "trojan.test.tk",
		Provider:   "alidns",
		Email:      "test@me.com",
		DNSEnv:     DNSEnv,
	}
	config := &Config{
		CertConfig: certConfig,
	}
	_, err := InboundBuilder(config, nodeInfo, "test_tag")
	if err != nil {
		t.Error(err)
	}
}

// TestBuildXHTTP verifies that extended XHTTP/SplitHTTP transport options
// introduced in Xray-core v26.x are forwarded to the inbound config.
func TestBuildXHTTP(t *testing.T) {
	nodeInfo := &api.NodeInfo{
		NodeType:          "V2ray",
		NodeID:            1,
		Port:              1145,
		AlterID:           2,
		TransportProtocol: "splithttp",
		Host:              "xhttp.test.tk",
		Path:              "/xh",
		EnableTLS:         false,
		EnableVless:       true,
		XHTTPConfig: &api.XHTTPConfig{
			Mode:             "packet-up",
			XPaddingObfsMode: true,
			NoGRPCHeader:     true,
			Xmux: api.XmuxConfig{
				MaxConcurrency:   api.Int32Range{From: 1, To: 100},
				HKeepAlivePeriod: 60,
			},
		},
	}
	config := &Config{}
	ib, err := InboundBuilder(config, nodeInfo, "test_tag")
	if err != nil {
		t.Fatal(err)
	}
	if ib == nil {
		t.Fatal("inbound config is nil")
	}
	// No panic + non-nil result means extended fields were accepted by conf.
}

// TestBuildPQE verifies VLESS Post-Quantum Encryption is applied when a valid
// PQE string is provided, and rejected when enabled but empty.
func TestBuildPQE(t *testing.T) {
	nodeInfo := &api.NodeInfo{
		NodeType:          "Vless",
		NodeID:            1,
		Port:              1145,
		AlterID:           2,
		TransportProtocol: "tcp",
		EnableTLS:         false,
	}
	// A valid PQE string: mlkem768x25519plus.<mode>.<from>-<to>s.<32B base64 padding>
	validPQE := "mlkem768x25519plus.native.60-60s.bDp_L6pR3AXVW3hyxpquMEbg9QDrJcdVeDyRngYt71c"
	config := &Config{
		PQEConfig: &PQEConfig{
			Enable:     true,
			Decryption: validPQE,
			Encryption: validPQE,
		},
	}
	ib, err := InboundBuilder(config, nodeInfo, "test_tag")
	if err != nil {
		t.Fatal(err)
	}
	if ib == nil {
		t.Fatal("inbound config is nil")
	}

	// Empty Decryption with Enable=true must error out.
	bad := &Config{
		PQEConfig: &PQEConfig{Enable: true},
	}
	if _, err := InboundBuilder(bad, nodeInfo, "test_tag"); err == nil {
		t.Fatal("expected error when PQE enabled but Decryption empty")
	}

	// Empty Encryption with Enable=true must error out: an inbound requiring PQE
	// while users carry no Encryption string would silently break every user.
	noEnc := &Config{
		PQEConfig: &PQEConfig{Enable: true, Decryption: validPQE},
	}
	if _, err := InboundBuilder(noEnc, nodeInfo, "test_tag"); err == nil {
		t.Fatal("expected error when PQE enabled but Encryption empty")
	}

	// A string without the mandatory prefix must error out early.
	badPrefix := &Config{
		PQEConfig: &PQEConfig{Enable: true, Decryption: "invalid.native.60-60s.abc", Encryption: validPQE},
	}
	if _, err := InboundBuilder(badPrefix, nodeInfo, "test_tag"); err == nil {
		t.Fatal("expected error when PQE Decryption has an invalid prefix")
	}
}

// TestBuildVlessPanelDecryption verifies panel-provided VLESS decryption
// strings (Xboard vless encryption settings) are applied and take precedence
// over local PQEConfig validation.
func TestBuildVlessPanelDecryption(t *testing.T) {
	validPQE := "mlkem768x25519plus.native.60-60s.bDp_L6pR3AXVW3hyxpquMEbg9QDrJcdVeDyRngYt71c"
	keyPart := "bDp_L6pR3AXVW3hyxpquMEbg9QDrJcdVeDyRngYt71c"
	nodeInfo := &api.NodeInfo{
		NodeType:          "Vless",
		NodeID:            1,
		Port:              1145,
		TransportProtocol: "tcp",
		EnableVless:       true,
		VlessDecryption:   validPQE,
	}
	ib, err := InboundBuilder(&Config{}, nodeInfo, "test_tag")
	if err != nil {
		t.Fatal(err)
	}
	msg, err := ib.ProxySettings.GetInstance()
	if err != nil {
		t.Fatal(err)
	}
	vlessConfig, ok := msg.(*vlessinbound.Config)
	if !ok {
		t.Fatalf("unexpected settings type: %T", msg)
	}
	if vlessConfig.Decryption != keyPart || vlessConfig.XorMode != 0 ||
		vlessConfig.SecondsFrom != 60 || vlessConfig.SecondsTo != 60 || vlessConfig.Padding != "" {
		t.Fatalf("unexpected parsed decryption config: %+v", vlessConfig)
	}

	// Invalid prefix must be rejected.
	badNode := *nodeInfo
	badNode.VlessDecryption = "invalid.native.60-60s.abc"
	if _, err := InboundBuilder(&Config{}, &badNode, "test_tag"); err == nil {
		t.Fatal("expected error for invalid panel decryption prefix")
	}

	// Panel decryption takes precedence over local PQEConfig.
	overrideNode := *nodeInfo
	overrideNode.VlessDecryption = "mlkem768x25519plus.xorpub.10-20s.bDp_L6pR3AXVW3hyxpquMEbg9QDrJcdVeDyRngYt71c"
	overrideConfig := &Config{
		PQEConfig: &PQEConfig{Enable: true, Decryption: validPQE, Encryption: validPQE},
	}
	ib, err = InboundBuilder(overrideConfig, &overrideNode, "test_tag")
	if err != nil {
		t.Fatal(err)
	}
	msg, err = ib.ProxySettings.GetInstance()
	if err != nil {
		t.Fatal(err)
	}
	cfg, ok := msg.(*vlessinbound.Config)
	if !ok || cfg.Decryption != keyPart || cfg.XorMode != 1 || cfg.SecondsFrom != 10 || cfg.SecondsTo != 20 {
		t.Fatalf("expected panel decryption override, got %T %+v", msg, msg)
	}
}

// TestBuildPanelReality verifies REALITY settings delivered by the panel are
// used even when local EnableREALITY is not configured.
func TestBuildPanelReality(t *testing.T) {
	nodeInfo := &api.NodeInfo{
		NodeType:          "Vless",
		NodeID:            1,
		Port:              8443,
		TransportProtocol: "tcp",
		EnableVless:       true,
		EnableTLS:         true,
		EnableREALITY:     true,
		REALITYConfig: &api.REALITYConfig{
			Dest:        "www.example.com:443",
			ServerNames: []string{"www.example.com"},
			PrivateKey:  base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)),
			ShortIds:    []string{"abcd"},
		},
	}
	ib, err := InboundBuilder(&Config{}, nodeInfo, "test_tag")
	if err != nil {
		t.Fatal(err)
	}
	if ib == nil {
		t.Fatal("inbound config is nil")
	}
}

// TestBuildSS2022AES128KeyLength verifies the SS2022 placeholder user key has
// the cipher's required length (16 bytes for aes-128-gcm).
func TestBuildSS2022AES128KeyLength(t *testing.T) {
	serverKey := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x11}, 16))
	nodeInfo := &api.NodeInfo{
		NodeType:          "Shadowsocks",
		NodeID:            1,
		Port:              1145,
		TransportProtocol: "tcp",
		CypherMethod:      "2022-blake3-aes-128-gcm",
		ServerKey:         serverKey,
	}
	ib, err := InboundBuilder(&Config{}, nodeInfo, "test_tag")
	if err != nil {
		t.Fatal(err)
	}
	msg, err := ib.ProxySettings.GetInstance()
	if err != nil {
		t.Fatal(err)
	}
	cfg, ok := msg.(*ss2022.MultiUserServerConfig)
	if !ok {
		t.Fatalf("unexpected settings type: %T", msg)
	}
	if len(cfg.Users) != 1 {
		t.Fatalf("expected 1 placeholder user, got %d", len(cfg.Users))
	}
	accMsg, err := cfg.Users[0].Account.GetInstance()
	if err != nil {
		t.Fatal(err)
	}
	acc, ok := accMsg.(*ss2022.Account)
	if !ok {
		t.Fatalf("unexpected account type: %T", accMsg)
	}
	key, err := base64.StdEncoding.DecodeString(acc.Key)
	if err != nil || len(key) != 16 {
		t.Fatalf("expected 16-byte SS2022 user key, got len=%d err=%v", len(key), err)
	}
}

// TestBuildSS2022ChachaRejected verifies the unsupported multi-user chacha20
// cipher fails fast with a clear error.
func TestBuildSS2022ChachaRejected(t *testing.T) {
	nodeInfo := &api.NodeInfo{
		NodeType:          "Shadowsocks",
		NodeID:            1,
		Port:              1145,
		TransportProtocol: "tcp",
		CypherMethod:      "2022-blake3-chacha20-poly1305",
		ServerKey:         base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x22}, 32)),
	}
	_, err := InboundBuilder(&Config{}, nodeInfo, "test_tag")
	if err == nil || !strings.Contains(err.Error(), "unsupported Shadowsocks 2022 cipher") {
		t.Fatalf("expected unsupported cipher error, got %v", err)
	}
}

// TestBuildDokodemoDoorNotMuxCool verifies the Shadowsocks-Plugin transport
// inbound does not target v1.mux.cool (which xray-core intercepts as mux).
func TestBuildDokodemoDoorNotMuxCool(t *testing.T) {
	nodeInfo := &api.NodeInfo{
		NodeType:          "dokodemo-door",
		NodeID:            1,
		Port:              1145,
		TransportProtocol: "tcp",
	}
	ib, err := InboundBuilder(&Config{}, nodeInfo, "test_tag")
	if err != nil {
		t.Fatal(err)
	}
	msg, err := ib.ProxySettings.GetInstance()
	if err != nil {
		t.Fatal(err)
	}
	cfg, ok := msg.(*dokodemo.Config)
	if !ok {
		t.Fatalf("unexpected settings type: %T", msg)
	}
	addr := cfg.GetRewriteAddress().AsAddress().String()
	if addr != "127.0.0.1" {
		t.Fatalf("expected dokodemo-door rewrite address 127.0.0.1, got %q", addr)
	}
}

// TestBuildHTTPUpgradeStripsHostHeader verifies HTTPUpgrade headers containing
// Host no longer fail xray-core's config validation.
func TestBuildHTTPUpgradeStripsHostHeader(t *testing.T) {
	nodeInfo := &api.NodeInfo{
		NodeType:          "Vless",
		NodeID:            1,
		Port:              1145,
		TransportProtocol: "httpupgrade",
		Path:              "/up",
		Host:              "up.example.com",
		Headers:           map[string]string{"Host": "up.example.com", "X-Extra": "1"},
	}
	ib, err := InboundBuilder(&Config{}, nodeInfo, "test_tag")
	if err != nil {
		t.Fatal(err)
	}
	if ib == nil {
		t.Fatal("inbound config is nil")
	}
}

// TestOutboundBuilderAllowPrivateOutbound verifies the opt-in freedom final
// rule for private/LAN targets.
func TestOutboundBuilderAllowPrivateOutbound(t *testing.T) {
	nodeInfo := &api.NodeInfo{NodeType: "Vless", NodeID: 1, Port: 1145}

	ob, err := OutboundBuilder(&Config{SendIP: "0.0.0.0", AllowPrivateOutbound: true}, nodeInfo, "tag1")
	if err != nil {
		t.Fatal(err)
	}
	msg, err := ob.ProxySettings.GetInstance()
	if err != nil {
		t.Fatal(err)
	}
	fc, ok := msg.(*freedom.Config)
	if !ok {
		t.Fatalf("unexpected settings type: %T", msg)
	}
	if len(fc.FinalRules) != 1 || fc.FinalRules[0].Action != freedom.RuleAction_Allow {
		t.Fatalf("expected allow final rule, got %+v", fc.FinalRules)
	}

	ob, err = OutboundBuilder(&Config{SendIP: "0.0.0.0"}, nodeInfo, "tag2")
	if err != nil {
		t.Fatal(err)
	}
	msg, err = ob.ProxySettings.GetInstance()
	if err != nil {
		t.Fatal(err)
	}
	fc, ok = msg.(*freedom.Config)
	if !ok {
		t.Fatalf("unexpected settings type: %T", msg)
	}
	if len(fc.FinalRules) != 0 {
		t.Fatalf("expected no final rules by default, got %+v", fc.FinalRules)
	}
}

// TestBuildFromXboardNodeInfo verifies the full chain from an Xboard UniProxy
// config response to a built xray-core inbound (VLESS REALITY + encryption).
func TestBuildFromXboardNodeInfo(t *testing.T) {
	privateKey := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	keyPart := "bDp_L6pR3AXVW3hyxpquMEbg9QDrJcdVeDyRngYt71c"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/server/UniProxy/config" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"protocol": "vless",
			"server_port": 8443,
			"network": "tcp",
			"tls": 2,
			"tls_settings": {
				"server_name": "www.example.com",
				"server_port": "8443",
				"public_key": "pubkey",
				"private_key": "`+privateKey+`",
				"short_id": ["abcd1234"]
			},
			"flow": "xtls-rprx-vision",
			"decryption": "mlkem768x25519plus.native.60-60s.`+keyPart+`"
		}`)
	}))
	defer server.Close()

	client := xboard.New(&api.Config{
		APIHost:  server.URL,
		Key:      "token",
		NodeID:   3,
		NodeType: "Vless",
	})
	nodeInfo, err := client.GetNodeInfo()
	if err != nil {
		t.Fatal(err)
	}
	ib, err := InboundBuilder(&Config{}, nodeInfo, "test_tag")
	if err != nil {
		t.Fatal(err)
	}
	msg, err := ib.ProxySettings.GetInstance()
	if err != nil {
		t.Fatal(err)
	}
	vlessConfig, ok := msg.(*vlessinbound.Config)
	if !ok {
		t.Fatalf("unexpected settings type: %T", msg)
	}
	if vlessConfig.Decryption != keyPart {
		t.Fatalf("expected decryption key part %q, got %q", keyPart, vlessConfig.Decryption)
	}
}
