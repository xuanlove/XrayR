package xboard_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/XrayR-project/XrayR/api"
	"github.com/XrayR-project/XrayR/api/xboard"
)

func writeJSON(w http.ResponseWriter, body string, etag string) {
	w.Header().Set("Content-Type", "application/json")
	if etag != "" {
		w.Header().Set("ETag", etag)
	}
	_, _ = io.WriteString(w, body)
}

func newTestClient(t *testing.T, handler http.HandlerFunc, mutate func(*api.Config)) *xboard.APIClient {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	cfg := &api.Config{
		APIHost:  server.URL,
		Key:      "test-token",
		NodeID:   7,
		NodeType: "V2ray",
	}
	if mutate != nil {
		mutate(cfg)
	}
	return xboard.New(cfg)
}

func TestGetNodeInfoVmessWS(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/server/UniProxy/config" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("node_id") != "7" || q.Get("node_type") != "vmess" || q.Get("token") != "test-token" {
			t.Errorf("unexpected query: %s", r.URL.RawQuery)
		}
		writeJSON(w, `{
			"protocol": "vmess",
			"server_port": 443,
			"network": "ws",
			"networkSettings": {"path": "/ws", "headers": {"Host": ["ws.example.com"]}},
			"tls": 1,
			"tls_settings": {"server_name": "example.com"},
			"base_config": {"push_interval": 60, "pull_interval": 60}
		}`, `"node-etag-1"`)
	}, nil)

	nodeInfo, err := client.GetNodeInfo()
	if err != nil {
		t.Fatal(err)
	}
	if nodeInfo.NodeType != "Vmess" || nodeInfo.EnableVless {
		t.Fatalf("unexpected node type: %s vless=%v", nodeInfo.NodeType, nodeInfo.EnableVless)
	}
	if nodeInfo.Port != 443 || nodeInfo.TransportProtocol != "ws" {
		t.Fatalf("unexpected port/transport: %d %s", nodeInfo.Port, nodeInfo.TransportProtocol)
	}
	if nodeInfo.Host != "ws.example.com" || nodeInfo.Path != "/ws" {
		t.Fatalf("unexpected host/path: %q %q", nodeInfo.Host, nodeInfo.Path)
	}
	if !nodeInfo.EnableTLS || nodeInfo.EnableREALITY {
		t.Fatalf("unexpected tls flags: tls=%v reality=%v", nodeInfo.EnableTLS, nodeInfo.EnableREALITY)
	}
	if nodeInfo.NodeID != 7 {
		t.Fatalf("unexpected node id: %d", nodeInfo.NodeID)
	}
}

func TestGetNodeInfoVlessReality(t *testing.T) {
	validDecryption := "mlkem768x25519plus.native.60-60s.bDp_L6pR3AXVW3hyxpquMEbg9QDrJcdVeDyRngYt71c"
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("node_type"); got != "vless" {
			t.Errorf("unexpected node_type: %s", got)
		}
		writeJSON(w, `{
			"protocol": "vless",
			"server_port": 8443,
			"network": "tcp",
			"tls": 2,
			"tls_settings": {
				"server_name": "www.example.com",
				"server_port": "8443",
				"public_key": "pubkey",
				"private_key": "privkey",
				"short_id": "abcd1234",
				"allow_insecure": false
			},
			"flow": "xtls-rprx-vision",
			"decryption": "`+validDecryption+`"
		}`, "")
	}, func(c *api.Config) { c.NodeType = "Vless" })

	nodeInfo, err := client.GetNodeInfo()
	if err != nil {
		t.Fatal(err)
	}
	if nodeInfo.NodeType != "Vless" || !nodeInfo.EnableVless {
		t.Fatalf("unexpected node type: %s vless=%v", nodeInfo.NodeType, nodeInfo.EnableVless)
	}
	if nodeInfo.VlessFlow != "xtls-rprx-vision" {
		t.Fatalf("unexpected flow: %s", nodeInfo.VlessFlow)
	}
	if nodeInfo.VlessDecryption != validDecryption {
		t.Fatalf("unexpected decryption: %q", nodeInfo.VlessDecryption)
	}
	if !nodeInfo.EnableTLS || !nodeInfo.EnableREALITY || nodeInfo.REALITYConfig == nil {
		t.Fatalf("expected reality: tls=%v reality=%v cfg=%v", nodeInfo.EnableTLS, nodeInfo.EnableREALITY, nodeInfo.REALITYConfig)
	}
	reality := nodeInfo.REALITYConfig
	if reality.Dest != "www.example.com:8443" {
		t.Fatalf("unexpected reality dest: %s", reality.Dest)
	}
	if len(reality.ServerNames) != 1 || reality.ServerNames[0] != "www.example.com" {
		t.Fatalf("unexpected reality server names: %v", reality.ServerNames)
	}
	if reality.PrivateKey != "privkey" || len(reality.ShortIds) != 1 || reality.ShortIds[0] != "abcd1234" {
		t.Fatalf("unexpected reality keys: %+v", reality)
	}
}

func TestGetNodeInfoXHTTP(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, `{
			"protocol": "vless",
			"server_port": 443,
			"network": "xhttp",
			"networkSettings": {
				"path": "/xh",
				"host": "xhttp.example.com",
				"mode": "packet-up",
				"extra": {"xPaddingBytes": "100-1000", "sockopt": [], "nested": {"empty": []}}
			},
			"tls": 1
		}`, "")
	}, func(c *api.Config) { c.NodeType = "Vless" })

	nodeInfo, err := client.GetNodeInfo()
	if err != nil {
		t.Fatal(err)
	}
	if nodeInfo.TransportProtocol != "splithttp" || nodeInfo.Path != "/xh" || nodeInfo.Host != "xhttp.example.com" {
		t.Fatalf("unexpected transport: %s %q %q", nodeInfo.TransportProtocol, nodeInfo.Path, nodeInfo.Host)
	}
	if nodeInfo.XHTTPConfig == nil {
		t.Fatal("expected XHTTP config")
	}
	if nodeInfo.XHTTPConfig.Mode != "packet-up" {
		t.Fatalf("unexpected xhttp mode: %s", nodeInfo.XHTTPConfig.Mode)
	}
	if len(nodeInfo.XHTTPConfig.Extra) == 0 {
		t.Fatal("expected sanitized extra")
	}
	var extra map[string]interface{}
	if err := json.Unmarshal(nodeInfo.XHTTPConfig.Extra, &extra); err != nil {
		t.Fatal(err)
	}
	if extra["xPaddingBytes"] != "100-1000" {
		t.Fatalf("unexpected extra: %v", extra)
	}
	if _, ok := extra["sockopt"]; ok {
		t.Fatalf("empty array should be stripped from extra: %v", extra)
	}
	nested, ok := extra["nested"].(map[string]interface{})
	if !ok {
		t.Fatalf("unexpected nested extra: %v", extra["nested"])
	}
	if _, ok := nested["empty"]; ok {
		t.Fatalf("empty array should be stripped from nested extra: %v", nested)
	}
}

func TestGetNodeInfoTransports(t *testing.T) {
	cases := []struct {
		name     string
		config   string
		nodeType string
		check    func(t *testing.T, nodeInfo *api.NodeInfo)
	}{
		{
			name:     "tcp http header",
			config:   `{"protocol":"vmess","server_port":80,"network":"tcp","networkSettings":{"header":{"type":"http","request":{"path":["/"],"headers":{"Host":["www.bing.com"]}}}},"tls":0}`,
			nodeType: "V2ray",
			check: func(t *testing.T, nodeInfo *api.NodeInfo) {
				if nodeInfo.TransportProtocol != "tcp" || len(nodeInfo.Header) == 0 {
					t.Fatalf("unexpected tcp header: %s %s", nodeInfo.TransportProtocol, string(nodeInfo.Header))
				}
				var header map[string]interface{}
				if err := json.Unmarshal(nodeInfo.Header, &header); err != nil || header["type"] != "http" {
					t.Fatalf("unexpected tcp header json: %s", string(nodeInfo.Header))
				}
			},
		},
		{
			name:     "tcp empty php array header",
			config:   `{"protocol":"vmess","server_port":80,"network":"tcp","networkSettings":{"header":[]},"tls":0}`,
			nodeType: "V2ray",
			check: func(t *testing.T, nodeInfo *api.NodeInfo) {
				if len(nodeInfo.Header) != 0 {
					t.Fatalf("expected empty header, got %s", string(nodeInfo.Header))
				}
			},
		},
		{
			name:     "grpc",
			config:   `{"protocol":"vmess","server_port":443,"network":"grpc","networkSettings":{"serviceName":"grpc-svc"},"tls":1}`,
			nodeType: "V2ray",
			check: func(t *testing.T, nodeInfo *api.NodeInfo) {
				if nodeInfo.TransportProtocol != "grpc" || nodeInfo.ServiceName != "grpc-svc" {
					t.Fatalf("unexpected grpc settings: %s %q", nodeInfo.TransportProtocol, nodeInfo.ServiceName)
				}
			},
		},
		{
			name:     "httpupgrade",
			config:   `{"protocol":"vless","server_port":443,"network":"httpupgrade","networkSettings":{"path":"/up","host":"up.example.com"},"tls":1}`,
			nodeType: "Vless",
			check: func(t *testing.T, nodeInfo *api.NodeInfo) {
				if nodeInfo.TransportProtocol != "httpupgrade" || nodeInfo.Path != "/up" || nodeInfo.Host != "up.example.com" {
					t.Fatalf("unexpected httpupgrade settings: %s %q %q", nodeInfo.TransportProtocol, nodeInfo.Path, nodeInfo.Host)
				}
			},
		},
		{
			name:     "trojan tls host",
			config:   `{"protocol":"trojan","server_port":443,"host":"trojan.example.com","server_name":"trojan.example.com","network":"tcp","tls":1,"tls_settings":{"server_name":"trojan.example.com"}}`,
			nodeType: "Trojan",
			check: func(t *testing.T, nodeInfo *api.NodeInfo) {
				if nodeInfo.NodeType != "Trojan" || !nodeInfo.EnableTLS || nodeInfo.EnableREALITY {
					t.Fatalf("unexpected trojan settings: type=%s tls=%v reality=%v", nodeInfo.NodeType, nodeInfo.EnableTLS, nodeInfo.EnableREALITY)
				}
				if nodeInfo.Host != "trojan.example.com" {
					t.Fatalf("unexpected trojan host: %q", nodeInfo.Host)
				}
			},
		},
		{
			name:     "trojan default tls",
			config:   `{"protocol":"trojan","server_port":443,"host":"trojan.example.com","network":"tcp","tls":0}`,
			nodeType: "Trojan",
			check: func(t *testing.T, nodeInfo *api.NodeInfo) {
				if !nodeInfo.EnableTLS {
					t.Fatal("trojan must keep TLS enabled")
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, tc.config, "")
			}, func(c *api.Config) { c.NodeType = tc.nodeType })
			nodeInfo, err := client.GetNodeInfo()
			if err != nil {
				t.Fatal(err)
			}
			tc.check(t, nodeInfo)
		})
	}
}

func TestGetNodeInfoShadowsocks(t *testing.T) {
	cases := []struct {
		name    string
		config  string
		check   func(t *testing.T, nodeInfo *api.NodeInfo)
		wantErr bool
	}{
		{
			name:   "plain ss2022",
			config: `{"protocol":"shadowsocks","server_port":8388,"cipher":"2022-blake3-aes-128-gcm","server_key":"c2VydmVyX2tleV9zZXJ2ZXJfa2V5","plugin":null,"plugin_opts":null}`,
			check: func(t *testing.T, nodeInfo *api.NodeInfo) {
				if nodeInfo.NodeType != "Shadowsocks" || nodeInfo.Port != 8388 {
					t.Fatalf("unexpected ss node: %s %d", nodeInfo.NodeType, nodeInfo.Port)
				}
				if nodeInfo.CypherMethod != "2022-blake3-aes-128-gcm" || nodeInfo.ServerKey != "c2VydmVyX2tleV9zZXJ2ZXJfa2V5" {
					t.Fatalf("unexpected ss cipher/key: %s %s", nodeInfo.CypherMethod, nodeInfo.ServerKey)
				}
				if nodeInfo.TransportProtocol != "tcp" {
					t.Fatalf("unexpected ss transport: %s", nodeInfo.TransportProtocol)
				}
			},
		},
		{
			name:   "obfs plugin",
			config: `{"protocol":"shadowsocks","server_port":8388,"cipher":"chacha20-ietf-poly1305","plugin":"obfs","plugin_opts":"obfs=http;obfs-host=www.bing.com"}`,
			check: func(t *testing.T, nodeInfo *api.NodeInfo) {
				if nodeInfo.NodeType != "Shadowsocks" || nodeInfo.Port != 8388 {
					t.Fatalf("unexpected ss node: %s %d", nodeInfo.NodeType, nodeInfo.Port)
				}
				var header map[string]interface{}
				if err := json.Unmarshal(nodeInfo.Header, &header); err != nil {
					t.Fatalf("invalid header: %v", err)
				}
				if header["type"] != "http" {
					t.Fatalf("unexpected header: %v", header)
				}
			},
		},
		{
			name:    "obfs tls mode unsupported",
			config:  `{"protocol":"shadowsocks","server_port":8388,"cipher":"aes-256-gcm","plugin":"obfs","plugin_opts":"obfs=tls;obfs-host=www.bing.com"}`,
			wantErr: true,
		},
		{
			name:   "v2ray-plugin",
			config: `{"protocol":"shadowsocks","server_port":8443,"cipher":"aes-256-gcm","plugin":"v2ray-plugin","plugin_opts":"mode=websocket;tls;host=cdn.example.com;path=/v2"}`,
			check: func(t *testing.T, nodeInfo *api.NodeInfo) {
				if nodeInfo.NodeType != "Shadowsocks-Plugin" {
					t.Fatalf("unexpected node type: %s", nodeInfo.NodeType)
				}
				if nodeInfo.Port != 8442 {
					t.Fatalf("unexpected internal port: %d", nodeInfo.Port)
				}
				if nodeInfo.TransportProtocol != "ws" || !nodeInfo.EnableTLS {
					t.Fatalf("unexpected plugin transport: %s tls=%v", nodeInfo.TransportProtocol, nodeInfo.EnableTLS)
				}
				if nodeInfo.Host != "cdn.example.com" || nodeInfo.Path != "/v2" {
					t.Fatalf("unexpected plugin host/path: %q %q", nodeInfo.Host, nodeInfo.Path)
				}
			},
		},
		{
			name:    "unsupported plugin",
			config:  `{"protocol":"shadowsocks","server_port":8388,"cipher":"aes-256-gcm","plugin":"shadow-tls","plugin_opts":"host=www.bing.com"}`,
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, tc.config, "")
			}, func(c *api.Config) { c.NodeType = "Shadowsocks" })
			nodeInfo, err := client.GetNodeInfo()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nodeInfo: %+v", nodeInfo)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			tc.check(t, nodeInfo)
		})
	}
}

func TestUnsupportedProtocolAndNetwork(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, `{"protocol":"hysteria","server_port":443,"version":2}`, "")
	}, nil)
	if _, err := client.GetNodeInfo(); err == nil || !strings.Contains(err.Error(), "unsupported node protocol") {
		t.Fatalf("expected unsupported protocol error, got %v", err)
	}

	client = newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, `{"protocol":"vless","server_port":443,"network":"h2","tls":1}`, "")
	}, func(c *api.Config) { c.NodeType = "Vless" })
	if _, err := client.GetNodeInfo(); err == nil || !strings.Contains(err.Error(), "unsupported transport network") {
		t.Fatalf("expected unsupported network error, got %v", err)
	}
}

func TestNodeTypeQueryParam(t *testing.T) {
	cases := []struct {
		nodeType    string
		enableVless bool
		want        string
	}{
		{"V2ray", false, "vmess"},
		{"V2ray", true, "vless"},
		{"Vmess", false, "vmess"},
		{"Vless", false, "vless"},
		{"Trojan", false, "trojan"},
		{"Shadowsocks", false, "shadowsocks"},
		{"Shadowsocks-Plugin", false, "shadowsocks"},
	}

	for _, tc := range cases {
		var got string
		client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			got = r.URL.Query().Get("node_type")
			writeJSON(w, `{"protocol":"vmess","server_port":80,"network":"tcp","tls":0}`, "")
		}, func(c *api.Config) {
			c.NodeType = tc.nodeType
			c.EnableVless = tc.enableVless
		})
		if _, err := client.GetNodeInfo(); err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Fatalf("%s(vless=%v): got node_type %q, want %q", tc.nodeType, tc.enableVless, got, tc.want)
		}
	}
}

func TestNotModifiedETag(t *testing.T) {
	configCalls, userCalls := 0, 0
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/server/UniProxy/config":
			configCalls++
			if r.Header.Get("If-None-Match") == `"node-etag"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			writeJSON(w, `{"protocol":"vmess","server_port":80,"network":"tcp","tls":0}`, `"node-etag"`)
		case "/api/v1/server/UniProxy/user":
			userCalls++
			if r.Header.Get("If-None-Match") == `"users-etag"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			writeJSON(w, `{"users":[{"id":1,"uuid":"11111111-1111-1111-1111-111111111111","speed_limit":0,"device_limit":0}]}`, `"users-etag"`)
		default:
			http.NotFound(w, r)
		}
	}, nil)

	if _, err := client.GetNodeInfo(); err != nil {
		t.Fatal(err)
	}
	if _, err := client.GetNodeInfo(); err == nil || err.Error() != api.NodeNotModified {
		t.Fatalf("expected NodeNotModified, got %v", err)
	}
	if _, err := client.GetUserList(); err != nil {
		t.Fatal(err)
	}
	if _, err := client.GetUserList(); err == nil || err.Error() != api.UserNotModified {
		t.Fatalf("expected UserNotModified, got %v", err)
	}
	if configCalls != 2 || userCalls != 2 {
		t.Fatalf("unexpected call counts: config=%d user=%d", configCalls, userCalls)
	}
}

func TestGetUserList(t *testing.T) {
	uuidA := "11111111-2222-3333-4444-555555555555"
	uuidB := "66666666-2222-3333-4444-555555555555"

	newUsersClient := func(t *testing.T, usersBody string, mutate func(*api.Config)) *xboard.APIClient {
		return newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/server/UniProxy/config":
				writeJSON(w, `{"protocol":"shadowsocks","server_port":8388,"network":"","cipher":"2022-blake3-aes-128-gcm","server_key":"server-key"}`, "")
			case "/api/v1/server/UniProxy/user":
				writeJSON(w, usersBody, "")
			default:
				http.NotFound(w, r)
			}
		}, func(c *api.Config) {
			c.NodeType = "Shadowsocks"
			if mutate != nil {
				mutate(c)
			}
		})
	}

	t.Run("per user limits", func(t *testing.T) {
		client := newUsersClient(t, `{"users":[
			{"id":10,"uuid":"`+uuidA+`","speed_limit":10,"device_limit":3},
			{"id":11,"uuid":"`+uuidB+`","speed_limit":5,"device_limit":0}
		]}`, nil)
		if _, err := client.GetNodeInfo(); err != nil {
			t.Fatal(err)
		}
		users, err := client.GetUserList()
		if err != nil {
			t.Fatal(err)
		}
		if len(*users) != 2 {
			t.Fatalf("unexpected user count: %d", len(*users))
		}
		u0 := (*users)[0]
		if u0.UID != 10 || u0.UUID != uuidA || u0.DeviceLimit != 3 {
			t.Fatalf("unexpected user: %+v", u0)
		}
		if u0.SpeedLimit != uint64(10*1000000/8) {
			t.Fatalf("unexpected speed limit: %d", u0.SpeedLimit)
		}
		if u0.Email != uuidA+"@xboard.user" || u0.Passwd != uuidA || u0.Method != "2022-blake3-aes-128-gcm" {
			t.Fatalf("unexpected ss fields: %+v", u0)
		}
		if (*users)[1].DeviceLimit != 0 {
			t.Fatalf("unexpected device limit for second user: %d", (*users)[1].DeviceLimit)
		}
	})

	t.Run("local limits override", func(t *testing.T) {
		client := newUsersClient(t, `{"users":[
			{"id":10,"uuid":"`+uuidA+`","speed_limit":10,"device_limit":3}
		]}`, func(c *api.Config) {
			c.SpeedLimit = 20
			c.DeviceLimit = 5
		})
		if _, err := client.GetNodeInfo(); err != nil {
			t.Fatal(err)
		}
		users, err := client.GetUserList()
		if err != nil {
			t.Fatal(err)
		}
		if (*users)[0].DeviceLimit != 5 {
			t.Fatalf("expected local device limit override, got %d", (*users)[0].DeviceLimit)
		}
		if (*users)[0].SpeedLimit != uint64(20*1000000/8) {
			t.Fatalf("expected local speed limit override, got %d", (*users)[0].SpeedLimit)
		}
	})

	t.Run("empty users array", func(t *testing.T) {
		client := newUsersClient(t, `{"users":[]}`, nil)
		users, err := client.GetUserList()
		if err != nil {
			t.Fatal(err)
		}
		if len(*users) != 0 {
			t.Fatalf("expected empty user list, got %d", len(*users))
		}
	})

	t.Run("null users", func(t *testing.T) {
		client := newUsersClient(t, `{"users":null}`, nil)
		if _, err := client.GetUserList(); err == nil {
			t.Fatal("expected error for null users")
		}
	})
}

func TestReportUserTraffic(t *testing.T) {
	var gotPath string
	var gotQuery url.Values
	var body map[string][]int64
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query()
		data, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(data, &body); err != nil {
			t.Errorf("invalid push body: %v", err)
		}
		writeJSON(w, `{"data":true}`, "")
	}, func(c *api.Config) { c.NodeID = 9 })

	traffic := []api.UserTraffic{
		{UID: 1, Upload: 100, Download: 200},
		{UID: 2, Upload: 3, Download: 4},
	}
	if err := client.ReportUserTraffic(&traffic); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/v1/server/UniProxy/push" {
		t.Fatalf("unexpected path: %s", gotPath)
	}
	if gotQuery.Get("node_id") != "9" || gotQuery.Get("token") != "test-token" {
		t.Fatalf("unexpected query: %v", gotQuery)
	}
	if len(body["1"]) != 2 || body["1"][0] != 100 || body["1"][1] != 200 {
		t.Fatalf("unexpected traffic for uid 1: %v", body["1"])
	}
	if len(body["2"]) != 2 || body["2"][0] != 3 || body["2"][1] != 4 {
		t.Fatalf("unexpected traffic for uid 2: %v", body["2"])
	}
}

func TestReportNodeOnlineUsers(t *testing.T) {
	var gotPath string
	var body map[string][]string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		data, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(data, &body); err != nil {
			t.Errorf("invalid alive body: %v", err)
		}
		writeJSON(w, `{"data":true}`, "")
	}, nil)

	online := []api.OnlineUser{
		{UID: 1, IP: "1.1.1.1"},
		{UID: 1, IP: "1.1.1.1"},
		{UID: 1, IP: "2.2.2.2"},
		{UID: 2, IP: "3.3.3.3"},
	}
	if err := client.ReportNodeOnlineUsers(&online); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/v1/server/UniProxy/alive" {
		t.Fatalf("unexpected path: %s", gotPath)
	}
	if len(body["1"]) != 2 {
		t.Fatalf("expected 2 unique ips for uid 1, got %v", body["1"])
	}
	if len(body["2"]) != 1 || body["2"][0] != "3.3.3.3" {
		t.Fatalf("unexpected ips for uid 2: %v", body["2"])
	}

	// Empty online list must not hit the panel.
	called := false
	emptyClient := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		called = true
	}, nil)
	empty := []api.OnlineUser{}
	if err := emptyClient.ReportNodeOnlineUsers(&empty); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("expected no request for empty online list")
	}
}

func TestReportNodeStatus(t *testing.T) {
	var gotPath string
	var body struct {
		CPU float64 `json:"cpu"`
		Mem struct {
			Total uint64 `json:"total"`
			Used  uint64 `json:"used"`
		} `json:"mem"`
		Swap struct {
			Total uint64 `json:"total"`
			Used  uint64 `json:"used"`
		} `json:"swap"`
		Disk struct {
			Total uint64 `json:"total"`
			Used  uint64 `json:"used"`
		} `json:"disk"`
	}
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		data, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(data, &body); err != nil {
			t.Errorf("invalid status body: %v", err)
		}
		writeJSON(w, `{"data":true,"code":0,"message":"success"}`, "")
	}, nil)

	status := &api.NodeStatus{
		CPU:       42.5,
		MemTotal:  100,
		MemUsed:   60,
		SwapTotal: 10,
		SwapUsed:  5,
		DiskTotal: 1000,
		DiskUsed:  400,
	}
	if err := client.ReportNodeStatus(status); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/v1/server/UniProxy/status" {
		t.Fatalf("unexpected path: %s", gotPath)
	}
	if body.CPU != 42.5 {
		t.Fatalf("unexpected cpu: %v", body.CPU)
	}
	if body.Mem.Total != 100 || body.Mem.Used != 60 || body.Swap.Total != 10 || body.Swap.Used != 5 {
		t.Fatalf("unexpected mem/swap: %+v", body)
	}
	if body.Disk.Total != 1000 || body.Disk.Used != 400 {
		t.Fatalf("unexpected disk: %+v", body.Disk)
	}
}

func TestGetNodeRule(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, `{
			"protocol": "vmess",
			"server_port": 80,
			"network": "tcp",
			"tls": 0,
			"routes": [
				{"id": 11, "match": ["^ad\\.example\\.com$", "ads\\.example\\.net$"], "action": "block", "action_value": null},
				{"id": 12, "match": ["domain:example.org"], "action": "dns", "action_value": "8.8.8.8"},
				{"id": 13, "match": ["^bad[", "regex"], "action": "block", "action_value": null}
			]
		}`, "")
	}, nil)

	nodeInfo, err := client.GetNodeInfo()
	if err != nil {
		t.Fatal(err)
	}
	if len(nodeInfo.NameServerConfig) != 1 || nodeInfo.NameServerConfig[0].Domains[0] != "domain:example.org" {
		t.Fatalf("unexpected dns config: %+v", nodeInfo.NameServerConfig)
	}

	rules, err := client.GetNodeRule()
	if err != nil {
		t.Fatal(err)
	}
	if len(*rules) != 1 {
		t.Fatalf("expected 1 valid block rule, got %d", len(*rules))
	}
	rule := (*rules)[0]
	if rule.ID != 11 {
		t.Fatalf("unexpected rule id: %d", rule.ID)
	}
	if !rule.Pattern.MatchString("ad.example.com") || !rule.Pattern.MatchString("ads.example.net") || rule.Pattern.MatchString("example.com") {
		t.Fatalf("unexpected rule pattern: %s", rule.Pattern.String())
	}
}

func TestGetNodeRuleWithLocalList(t *testing.T) {
	dir := t.TempDir()
	rulePath := filepath.Join(dir, "rulelist")
	if err := os.WriteFile(rulePath, []byte("^local\\.example\\.com$\n^invalid[\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, `{"protocol":"vmess","server_port":80,"network":"tcp","tls":0}`, "")
	}, func(c *api.Config) { c.RuleListPath = rulePath })

	if _, err := client.GetNodeInfo(); err != nil {
		t.Fatal(err)
	}
	rules, err := client.GetNodeRule()
	if err != nil {
		t.Fatal(err)
	}
	if len(*rules) != 1 {
		t.Fatalf("expected 1 local rule, got %d", len(*rules))
	}
	if (*rules)[0].ID != -1 || !(*rules)[0].Pattern.MatchString("local.example.com") {
		t.Fatalf("unexpected local rule: %+v", (*rules)[0])
	}
}

func TestGetNodeInfoHTTPUpgradeHeadersHostStripped(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, `{
			"protocol": "vless",
			"server_port": 443,
			"network": "httpupgrade",
			"networkSettings": {
				"path": "/up",
				"host": "up.example.com",
				"headers": {"Host": ["up.example.com"], "X-Extra": "1"}
			},
			"tls": 1
		}`, "")
	}, func(c *api.Config) { c.NodeType = "Vless" })

	nodeInfo, err := client.GetNodeInfo()
	if err != nil {
		t.Fatal(err)
	}
	if nodeInfo.Host != "up.example.com" || nodeInfo.Path != "/up" {
		t.Fatalf("unexpected host/path: %q %q", nodeInfo.Host, nodeInfo.Path)
	}
	if _, ok := nodeInfo.Headers["Host"]; ok {
		t.Fatalf("Host must not be present in HTTPUpgrade headers: %v", nodeInfo.Headers)
	}
	if nodeInfo.Headers["X-Extra"] != "1" {
		t.Fatalf("unexpected headers: %v", nodeInfo.Headers)
	}
}

func TestReportEndpointsRejectInvalidJSON(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html>bad gateway</html>")
	}, nil)

	traffic := []api.UserTraffic{{UID: 1, Upload: 1, Download: 2}}
	if err := client.ReportUserTraffic(&traffic); err == nil || !strings.Contains(err.Error(), "invalid json response") {
		t.Fatalf("expected invalid json error for push, got %v", err)
	}
	online := []api.OnlineUser{{UID: 1, IP: "1.1.1.1"}}
	if err := client.ReportNodeOnlineUsers(&online); err == nil || !strings.Contains(err.Error(), "invalid json response") {
		t.Fatalf("expected invalid json error for alive, got %v", err)
	}
	if err := client.ReportNodeStatus(&api.NodeStatus{}); err == nil || !strings.Contains(err.Error(), "invalid json response") {
		t.Fatalf("expected invalid json error for status, got %v", err)
	}
}
