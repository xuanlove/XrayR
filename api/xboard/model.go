package xboard

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/XrayR-project/XrayR/api"
)

// serverConfig mirrors the node config payload returned by
// GET /api/v1/server/UniProxy/config of an Xboard panel
// (see app/Services/ServerService.php::buildNodeConfig).
type serverConfig struct {
	Protocol        string           `json:"protocol"`
	ListenIP        string           `json:"listen_ip"`
	ServerPort      int              `json:"server_port"`
	Network         string           `json:"network"`
	NetworkSettings *networkSettings `json:"networkSettings"`

	BaseConfig struct {
		PushInterval int `json:"push_interval"`
		PullInterval int `json:"pull_interval"`
	} `json:"base_config"`

	Routes []route `json:"routes"`

	// Shadowsocks
	Cipher     string `json:"cipher"`
	Plugin     string `json:"plugin"`
	PluginOpts string `json:"plugin_opts"`
	ServerKey  string `json:"server_key"`

	// VMess / VLESS / Trojan
	TLS         int          `json:"tls"`
	TLSSettings *tlsSettings `json:"tls_settings"`
	Flow        string       `json:"flow"`
	Decryption  string       `json:"decryption"`
	Host        string       `json:"host"`
	ServerName  string       `json:"server_name"`

	AcceptProxyProtocol bool `json:"accept_proxy_protocol"`
}

// networkSettings is the camelCase `networkSettings` object of Xboard.
type networkSettings struct {
	Path                string          `json:"path"`
	Host                string          `json:"host"`
	Headers             json.RawMessage `json:"headers"`
	Header              json.RawMessage `json:"header"`
	ServiceName         string          `json:"serviceName"`
	ServiceNameSnake    string          `json:"service_name"`
	Mode                string          `json:"mode"`
	Extra               json.RawMessage `json:"extra"`
	AcceptProxyProtocol bool            `json:"acceptProxyProtocol"`
}

// tlsSettings covers both the TLS settings (tls == 1) and the REALITY settings
// (tls == 2) which Xboard returns in the same `tls_settings` field.
type tlsSettings struct {
	ServerName    string         `json:"server_name"`
	ServerPort    flexString     `json:"server_port"`
	Dest          string         `json:"dest"`
	Xver          uint64         `json:"xver"`
	PrivateKey    string         `json:"private_key"`
	PublicKey     string         `json:"public_key"`
	ShortId       flexStringList `json:"short_id"`
	AllowInsecure bool           `json:"allow_insecure"`
}

// flexString accepts a JSON string or number and stores the textual value.
type flexString string

func (f *flexString) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		*f = ""
		return nil
	}
	if s[0] == '"' {
		var v string
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*f = flexString(v)
		return nil
	}
	*f = flexString(s)
	return nil
}

// flexStringList accepts a JSON string or an array of strings.
type flexStringList []string

func (l *flexStringList) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		*l = nil
		return nil
	}
	if s[0] == '[' {
		var arr []flexString
		if err := json.Unmarshal(data, &arr); err != nil {
			return err
		}
		out := make([]string, 0, len(arr))
		for _, v := range arr {
			out = append(out, string(v))
		}
		*l = out
		return nil
	}
	var v flexString
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*l = []string{string(v)}
	return nil
}

type route struct {
	Id          int      `json:"id"`
	Match       []string `json:"match"`
	Action      string   `json:"action"`
	ActionValue string   `json:"action_value"`
}

type user struct {
	Id          int    `json:"id"`
	Uuid        string `json:"uuid"`
	SpeedLimit  int    `json:"speed_limit"`
	DeviceLimit int    `json:"device_limit"`
}

// headerMap converts the raw `headers` JSON object into a map[string]string
// suitable for xray-core transport configs. Values may be strings or arrays
// (e.g. {"Host":"example.com"} or {"Host":["example.com"]}).
func (ns *networkSettings) headerMap() map[string]string {
	if ns == nil || len(ns.Headers) == 0 {
		return nil
	}
	var m map[string]interface{}
	if err := json.Unmarshal(ns.Headers, &m); err != nil || len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		switch t := v.(type) {
		case string:
			out[k] = t
		case []interface{}:
			if len(t) > 0 {
				if s, ok := t[0].(string); ok {
					out[k] = s
				}
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// hostFromHeaders extracts the Host value out of a raw `headers` JSON object.
func (ns *networkSettings) hostFromHeaders() string {
	for k, v := range ns.headerMap() {
		if strings.EqualFold(k, "host") {
			return v
		}
	}
	return ""
}

// headerMapWithoutHost returns headerMap without the Host entry. xray-core's
// HTTPUpgrade transport rejects headers containing "host" and expects the Host
// to be set through the dedicated field instead.
func (ns *networkSettings) headerMapWithoutHost() map[string]string {
	m := ns.headerMap()
	for k := range m {
		if strings.EqualFold(k, "host") {
			delete(m, k)
		}
	}
	if len(m) == 0 {
		return nil
	}
	return m
}

func (ns *networkSettings) serviceName() string {
	if ns == nil {
		return ""
	}
	if ns.ServiceName != "" {
		return ns.ServiceName
	}
	return ns.ServiceNameSnake
}

// parsePluginOpts parses a SIP003 style plugin_opts string
// ("obfs=http;obfs-host=xxx;tls") into a key/value map.
func parsePluginOpts(opts string) map[string]string {
	out := make(map[string]string)
	for _, part := range strings.Split(opts, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if k, v, ok := strings.Cut(part, "="); ok {
			out[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		} else {
			out[strings.ToLower(part)] = ""
		}
	}
	return out
}

// buildRealityConfig builds an api.REALITYConfig out of the Xboard reality
// settings (tls == 2, returned in `tls_settings`).
func buildRealityConfig(ts *tlsSettings) *api.REALITYConfig {
	if ts == nil {
		ts = &tlsSettings{}
	}
	port := string(ts.ServerPort)
	if port == "" {
		port = "443"
	}
	dest := ts.Dest
	if dest == "" {
		dest = fmt.Sprintf("%s:%s", ts.ServerName, port)
	} else if !strings.Contains(dest, ":") {
		dest = fmt.Sprintf("%s:%s", dest, port)
	}
	shortIds := []string(ts.ShortId)
	if len(shortIds) == 0 {
		shortIds = []string{""}
	}
	return &api.REALITYConfig{
		Dest:             dest,
		ProxyProtocolVer: ts.Xver,
		ServerNames:      []string{ts.ServerName},
		PrivateKey:       ts.PrivateKey,
		ShortIds:         shortIds,
	}
}
