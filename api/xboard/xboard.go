// Package xboard implements the Xboard (cedar2025/Xboard) panel API client
// (UniProxy v1 endpoints) for XrayR.
package xboard

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	log "github.com/sirupsen/logrus"

	"github.com/go-resty/resty/v2"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/infra/conf"

	"github.com/XrayR-project/XrayR/api"
)

// APIClient create an api client to the panel.
type APIClient struct {
	client        *resty.Client
	APIHost       string
	NodeID        int
	Key           string
	NodeType      string
	EnableVless   bool
	VlessFlow     string
	SpeedLimit    float64
	DeviceLimit   int
	LocalRuleList []api.DetectRule
	resp          atomic.Value
	eTags         map[string]string
}

// New create an api instance
func New(apiConfig *api.Config) *APIClient {
	client := resty.New()
	client.SetRetryCount(3)
	if apiConfig.Timeout > 0 {
		client.SetTimeout(time.Duration(apiConfig.Timeout) * time.Second)
	} else {
		client.SetTimeout(5 * time.Second)
	}
	client.OnError(func(req *resty.Request, err error) {
		if v, ok := err.(*resty.ResponseError); ok {
			log.Print(v.Err)
		}
	})
	client.SetBaseURL(apiConfig.APIHost)
	// Create Key for each requests
	client.SetQueryParams(map[string]string{
		"node_id":   strconv.Itoa(apiConfig.NodeID),
		"node_type": xboardNodeType(apiConfig.NodeType, apiConfig.EnableVless),
		"token":     apiConfig.Key,
	})
	// Read local rule list
	localRuleList := readLocalRuleList(apiConfig.RuleListPath)
	apiClient := &APIClient{
		client:        client,
		NodeID:        apiConfig.NodeID,
		Key:           apiConfig.Key,
		APIHost:       apiConfig.APIHost,
		NodeType:      apiConfig.NodeType,
		EnableVless:   apiConfig.EnableVless,
		VlessFlow:     apiConfig.VlessFlow,
		SpeedLimit:    apiConfig.SpeedLimit,
		DeviceLimit:   apiConfig.DeviceLimit,
		LocalRuleList: localRuleList,
		eTags:         make(map[string]string),
	}
	return apiClient
}

// xboardNodeType maps an XrayR node type to the normalized node_type expected
// by the Xboard server middleware.
func xboardNodeType(nodeType string, enableVless bool) string {
	switch nodeType {
	case "V2ray":
		if enableVless {
			return "vless"
		}
		return "vmess"
	case "Vmess":
		return "vmess"
	case "Vless":
		return "vless"
	case "Trojan":
		return "trojan"
	case "Shadowsocks", "Shadowsocks-Plugin":
		return "shadowsocks"
	default:
		return strings.ToLower(nodeType)
	}
}

// readLocalRuleList reads the local rule list file
func readLocalRuleList(path string) (LocalRuleList []api.DetectRule) {
	LocalRuleList = make([]api.DetectRule, 0)

	if path == "" {
		return LocalRuleList
	}

	file, err := os.Open(path)
	if err != nil {
		log.Printf("Error when opening rule list file %s: %s", path, err)
		return LocalRuleList
	}
	defer func() {
		if err := file.Close(); err != nil {
			log.Printf("Error when closing rule list file %s: %s", path, err)
		}
	}()

	fileScanner := bufio.NewScanner(file)
	for fileScanner.Scan() {
		line := fileScanner.Text()
		pattern, err := regexp.Compile(line)
		if err != nil {
			// Skip invalid rules instead of crashing the node at startup.
			log.Printf("Skipping invalid rule %q in %s: %s", line, path, err)
			continue
		}
		LocalRuleList = append(LocalRuleList, api.DetectRule{
			ID:      -1,
			Pattern: pattern,
		})
	}
	if err := fileScanner.Err(); err != nil {
		log.Printf("Error while reading rule list file %s: %s", path, err)
	}

	return LocalRuleList
}

// Describe return a description of the client
func (c *APIClient) Describe() api.ClientInfo {
	return api.ClientInfo{APIHost: c.APIHost, NodeID: c.NodeID, Key: c.Key, NodeType: c.NodeType}
}

// Debug set the client debug for client
func (c *APIClient) Debug() {
	c.client.SetDebug(true)
}

func (c *APIClient) assembleURL(path string) string {
	return c.APIHost + path
}

func (c *APIClient) parseResponse(res *resty.Response, path string, err error) ([]byte, error) {
	if err != nil {
		return nil, fmt.Errorf("request %s failed: %v", c.assembleURL(path), err)
	}

	if res.StatusCode() > 399 {
		return nil, fmt.Errorf("request %s failed: %s", c.assembleURL(path), res.String())
	}

	body := res.Body()
	if !json.Valid(body) {
		return nil, fmt.Errorf("request %s failed: invalid json response: %s", c.assembleURL(path), string(body))
	}
	return body, nil
}

func (c *APIClient) currentConfig() *serverConfig {
	if v := c.resp.Load(); v != nil {
		if sc, ok := v.(*serverConfig); ok {
			return sc
		}
	}
	return nil
}

// resolveProtocol returns the xray-facing protocol of a node config.
// Xboard's `protocol` field is authoritative; when it is missing we fall back
// to the configured node type.
func (c *APIClient) resolveProtocol(s *serverConfig) (string, error) {
	protocol := ""
	if s != nil {
		protocol = strings.ToLower(strings.TrimSpace(s.Protocol))
	}
	if protocol == "" {
		protocol = xboardNodeType(c.NodeType, c.EnableVless)
	}
	switch protocol {
	case "vmess", "v2ray":
		return "vmess", nil
	case "vless":
		return "vless", nil
	case "trojan":
		return "trojan", nil
	case "shadowsocks", "ss":
		return "shadowsocks", nil
	default:
		return "", fmt.Errorf("unsupported node protocol: %s", protocol)
	}
}

// GetNodeInfo will pull NodeInfo Config from panel
func (c *APIClient) GetNodeInfo() (nodeInfo *api.NodeInfo, err error) {
	server := new(serverConfig)
	path := "/api/v1/server/UniProxy/config"

	res, err := c.client.R().
		SetHeader("If-None-Match", c.eTags["node"]).
		ForceContentType("application/json").
		Get(path)

	// Etag identifier for a specific version of a resource. StatusCode = 304 means no changed
	if res != nil && res.StatusCode() == 304 {
		return nil, errors.New(api.NodeNotModified)
	}
	// update etag
	if res != nil && res.Header().Get("Etag") != "" && res.Header().Get("Etag") != c.eTags["node"] {
		c.eTags["node"] = res.Header().Get("Etag")
	}

	body, err := c.parseResponse(res, path, err)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(body, server); err != nil {
		return nil, fmt.Errorf("parse node info failed: %v, body: %s", err, string(body))
	}
	if server.ServerPort <= 0 {
		return nil, errors.New("server port must > 0")
	}
	c.resp.Store(server)

	nodeInfo, err = c.parseNodeResponse(server)
	if err != nil {
		return nil, fmt.Errorf("parse node info failed: %s, \nError: %v", string(body), err)
	}

	return nodeInfo, nil
}

func (c *APIClient) parseNodeResponse(s *serverConfig) (*api.NodeInfo, error) {
	protocol, err := c.resolveProtocol(s)
	if err != nil {
		return nil, err
	}
	switch protocol {
	case "vmess", "vless":
		return c.parseV2rayNodeResponse(s, protocol)
	case "trojan":
		return c.parseTrojanNodeResponse(s)
	case "shadowsocks":
		return c.parseSSNodeResponse(s)
	default:
		return nil, fmt.Errorf("unsupported node protocol: %s", protocol)
	}
}

type streamInfo struct {
	network string
	path    string
	host    string
	header  json.RawMessage
	headers map[string]string
	service string
	xhttp   *api.XHTTPConfig
}

// streamInfo extracts the transport settings out of the panel's `network` and
// `networkSettings` fields.
func (s *serverConfig) streamInfo() (*streamInfo, error) {
	network := strings.ToLower(strings.TrimSpace(s.Network))
	if network == "" {
		network = "tcp"
	}
	ns := s.NetworkSettings
	si := &streamInfo{}

	switch network {
	case "tcp", "raw":
		si.network = "tcp"
		if ns != nil {
			si.header = normalizeTCPHeader(ns.Header)
		}
	case "ws", "websocket":
		si.network = "ws"
		if ns != nil {
			si.path = ns.Path
			si.host = ns.Host
			if si.host == "" {
				si.host = ns.hostFromHeaders()
			}
		}
	case "grpc":
		si.network = "grpc"
		if ns != nil {
			si.service = ns.serviceName()
		}
	case "httpupgrade":
		si.network = "httpupgrade"
		if ns != nil {
			si.path = ns.Path
			si.host = ns.Host
			if si.host == "" {
				si.host = ns.hostFromHeaders()
			}
			si.headers = ns.headerMapWithoutHost()
		}
	case "xhttp", "splithttp":
		si.network = "splithttp"
		if ns != nil {
			si.path = ns.Path
			si.host = ns.Host
			if si.host == "" {
				si.host = ns.hostFromHeaders()
			}
			si.xhttp = &api.XHTTPConfig{
				Mode:  ns.Mode,
				Path:  si.path,
				Host:  si.host,
				Extra: sanitizeXHTTPExtra(ns.Extra),
			}
		}
	case "h2", "h3", "http", "quic":
		return nil, fmt.Errorf("unsupported transport network %q: HTTP/QUIC transports were removed from xray-core, migrate the node to XHTTP", s.Network)
	default:
		return nil, fmt.Errorf("unsupported transport network: %s", s.Network)
	}
	return si, nil
}

// normalizeTCPHeader keeps only valid xray TCP header configs. Xboard/PHP may
// send empty arrays ([]), null or objects without a recognisable type.
func normalizeTCPHeader(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	var header map[string]interface{}
	if err := json.Unmarshal(raw, &header); err != nil {
		return nil
	}
	if t, _ := header["type"].(string); t == "http" || t == "none" {
		return raw
	}
	return nil
}

// sanitizeXHTTPExtra normalizes Xboard's networkSettings.extra object for
// xray-core. PHP encodes empty objects as [] which xray rejects for object
// fields, so empty arrays are stripped recursively.
func sanitizeXHTTPExtra(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]interface{}
	if err := json.Unmarshal(raw, &m); err != nil {
		// null, [] or non-object values carry no xhttp settings.
		return nil
	}
	sanitizeEmptyArrays(m)
	if len(m) == 0 {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return b
}

func sanitizeEmptyArrays(m map[string]interface{}) {
	for k, v := range m {
		switch val := v.(type) {
		case []interface{}:
			if len(val) == 0 {
				delete(m, k)
			}
		case map[string]interface{}:
			sanitizeEmptyArrays(val)
		}
	}
}

// parseTLS maps Xboard's tls field (0: none, 1: TLS, 2: REALITY) to NodeInfo.
func parseTLS(s *serverConfig) (enableTLS bool, enableREALITY bool, realityConfig *api.REALITYConfig) {
	switch s.TLS {
	case 2:
		return true, true, buildRealityConfig(s.TLSSettings)
	case 0:
		return false, false, nil
	default:
		return true, false, nil
	}
}

func (s *serverConfig) proxyProtocol() bool {
	if s.AcceptProxyProtocol {
		return true
	}
	return s.NetworkSettings != nil && s.NetworkSettings.AcceptProxyProtocol
}

func (c *APIClient) parseV2rayNodeResponse(s *serverConfig, protocol string) (*api.NodeInfo, error) {
	si, err := s.streamInfo()
	if err != nil {
		return nil, err
	}

	enableTLS, enableREALITY, realityConfig := parseTLS(s)

	nodeType := "Vmess"
	enableVless := false
	vlessFlow := ""
	vlessDecryption := ""
	if protocol == "vless" {
		nodeType = "Vless"
		enableVless = true
		vlessFlow = s.Flow
		if d := strings.TrimSpace(s.Decryption); d != "" && !strings.EqualFold(d, "none") {
			vlessDecryption = d
		}
	}

	return &api.NodeInfo{
		NodeType:            nodeType,
		NodeID:              c.NodeID,
		Port:                uint32(s.ServerPort),
		TransportProtocol:   si.network,
		Host:                si.host,
		Path:                si.path,
		Header:              si.header,
		Headers:             si.headers,
		ServiceName:         si.service,
		EnableTLS:           enableTLS,
		EnableVless:         enableVless,
		VlessFlow:           vlessFlow,
		VlessDecryption:     vlessDecryption,
		EnableREALITY:       enableREALITY,
		REALITYConfig:       realityConfig,
		XHTTPConfig:         si.xhttp,
		AcceptProxyProtocol: s.proxyProtocol(),
		NameServerConfig:    s.parseDNSConfig(),
	}, nil
}

func (c *APIClient) parseTrojanNodeResponse(s *serverConfig) (*api.NodeInfo, error) {
	si, err := s.streamInfo()
	if err != nil {
		return nil, err
	}

	enableTLS, enableREALITY, realityConfig := parseTLS(s)
	if !enableREALITY {
		// Trojan is a TLS protocol and Xboard defaults tls to 1; keep TLS on
		// even if the panel leaves the field unset (0).
		enableTLS = true
	}

	host := si.host
	if host == "" {
		host = s.Host
	}

	return &api.NodeInfo{
		NodeType:            "Trojan",
		NodeID:              c.NodeID,
		Port:                uint32(s.ServerPort),
		TransportProtocol:   si.network,
		Host:                host,
		Path:                si.path,
		Header:              si.header,
		Headers:             si.headers,
		ServiceName:         si.service,
		EnableTLS:           enableTLS,
		EnableREALITY:       enableREALITY,
		REALITYConfig:       realityConfig,
		XHTTPConfig:         si.xhttp,
		AcceptProxyProtocol: s.proxyProtocol(),
		NameServerConfig:    s.parseDNSConfig(),
	}, nil
}

func (c *APIClient) parseSSNodeResponse(s *serverConfig) (*api.NodeInfo, error) {
	cipher := strings.ToLower(strings.TrimSpace(s.Cipher))
	if cipher == "" {
		return nil, errors.New("shadowsocks cipher is empty")
	}

	nodeInfo := &api.NodeInfo{
		NodeType:            "Shadowsocks",
		NodeID:              c.NodeID,
		Port:                uint32(s.ServerPort),
		TransportProtocol:   "tcp",
		CypherMethod:        cipher,
		ServerKey:           s.ServerKey,
		AcceptProxyProtocol: s.proxyProtocol(),
		NameServerConfig:    s.parseDNSConfig(),
	}

	plugin := strings.ToLower(strings.TrimSpace(s.Plugin))
	if plugin == "" {
		return nodeInfo, nil
	}

	opts := parsePluginOpts(s.PluginOpts)
	switch plugin {
	case "obfs", "obfs-local", "simple-obfs":
		// simple-obfs HTTP mode is wire-compatible with xray-core's TCP HTTP
		// header obfuscation, so keep a plain Shadowsocks node with a tcp
		// http header instead of spawning a second inbound.
		mode := strings.ToLower(firstNonEmpty(opts["obfs"], opts["mode"], "http"))
		if mode != "http" {
			return nil, fmt.Errorf("unsupported shadowsocks obfs mode: %s", mode)
		}
		path := firstNonEmpty(opts["obfs-uri"], opts["path"], "/")
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		header, _ := json.Marshal(map[string]interface{}{
			"type": "http",
			"request": map[string]interface{}{
				"path": []string{path},
			},
		})
		nodeInfo.Header = header
		return nodeInfo, nil

	case "v2ray-plugin":
		mode := strings.ToLower(firstNonEmpty(opts["mode"], "websocket"))
		if mode != "websocket" && mode != "ws" {
			return nil, fmt.Errorf("unsupported v2ray-plugin mode: %s", mode)
		}
		// XrayR's Shadowsocks-Plugin listens on port-1 with Shadowsocks and
		// wraps port (server_port) with the streaming transport.
		port := s.ServerPort - 1
		if port <= 0 {
			return nil, errors.New("Shadowsocks-Plugin listen port must bigger than 1")
		}
		host := firstNonEmpty(opts["host"], opts["obfs-host"])
		path := firstNonEmpty(opts["path"], "/")
		nodeInfo.NodeType = "Shadowsocks-Plugin"
		nodeInfo.Port = uint32(port)
		nodeInfo.TransportProtocol = "ws"
		nodeInfo.EnableTLS = flagEnabled(opts, "tls")
		nodeInfo.Host = host
		nodeInfo.Path = path
		return nodeInfo, nil

	default:
		return nil, fmt.Errorf("unsupported shadowsocks plugin: %s", plugin)
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func flagEnabled(opts map[string]string, key string) bool {
	v, ok := opts[key]
	if !ok {
		return false
	}
	switch strings.ToLower(v) {
	case "false", "0", "no":
		return false
	default:
		return true
	}
}

// GetUserList will pull user form panel
func (c *APIClient) GetUserList() (UserList *[]api.UserInfo, err error) {
	var userResp struct {
		Users []user `json:"users"`
	}
	path := "/api/v1/server/UniProxy/user"

	res, err := c.client.R().
		SetHeader("If-None-Match", c.eTags["users"]).
		ForceContentType("application/json").
		Get(path)

	// Etag identifier for a specific version of a resource. StatusCode = 304 means no changed
	if res != nil && res.StatusCode() == 304 {
		return nil, errors.New(api.UserNotModified)
	}
	// update etag
	if res != nil && res.Header().Get("Etag") != "" && res.Header().Get("Etag") != c.eTags["users"] {
		c.eTags["users"] = res.Header().Get("Etag")
	}

	body, err := c.parseResponse(res, path, err)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(body, &userResp); err != nil {
		return nil, fmt.Errorf("ret %s invalid", string(body))
	}
	if userResp.Users == nil {
		return nil, errors.New("users is null")
	}

	sc := c.currentConfig()
	protocol, _ := c.resolveProtocol(sc)
	isShadowsocks := protocol == "shadowsocks"
	shadowsocksCipher := ""
	if sc != nil {
		shadowsocksCipher = strings.ToLower(strings.TrimSpace(sc.Cipher))
	}

	userList := make([]api.UserInfo, 0, len(userResp.Users))
	for _, u := range userResp.Users {
		userInfo := api.UserInfo{
			UID:  u.Id,
			UUID: u.Uuid,
		}
		// Local SpeedLimit (Mbps) overrides the per-user panel value.
		if c.SpeedLimit > 0 {
			userInfo.SpeedLimit = uint64(c.SpeedLimit * 1000000 / 8)
		} else if u.SpeedLimit > 0 {
			userInfo.SpeedLimit = uint64(u.SpeedLimit * 1000000 / 8)
		}
		// Local DeviceLimit overrides the per-user device_limit from Xboard.
		if c.DeviceLimit > 0 {
			userInfo.DeviceLimit = c.DeviceLimit
		} else {
			userInfo.DeviceLimit = u.DeviceLimit
		}
		userInfo.Email = u.Uuid + "@xboard.user"
		if isShadowsocks {
			// Xboard/V2board share the same SS2022 key derivation as well as
			// the traditional-cipher password mapping.
			userInfo.Passwd = u.Uuid
			userInfo.Method = shadowsocksCipher
		}
		userList = append(userList, userInfo)
	}

	return &userList, nil
}

// ReportUserTraffic reports the user traffic
func (c *APIClient) ReportUserTraffic(userTraffic *[]api.UserTraffic) error {
	path := "/api/v1/server/UniProxy/push"

	// json structure: {uid1: [u, d], uid2: [u, d], uid1: [u, d], uid3: [u, d]}
	data := make(map[int][]int64, len(*userTraffic))
	for _, traffic := range *userTraffic {
		data[traffic.UID] = []int64{traffic.Upload, traffic.Download}
	}

	res, err := c.client.R().SetBody(data).ForceContentType("application/json").Post(path)
	if _, err := c.parseResponse(res, path, err); err != nil {
		return err
	}

	return nil
}

// ReportNodeOnlineUsers reports the online device IPs of each user
// (POST /api/v1/server/UniProxy/alive).
func (c *APIClient) ReportNodeOnlineUsers(onlineUserList *[]api.OnlineUser) error {
	path := "/api/v1/server/UniProxy/alive"

	ipSets := make(map[int]map[string]struct{}, len(*onlineUserList))
	for _, onlineUser := range *onlineUserList {
		ips, ok := ipSets[onlineUser.UID]
		if !ok {
			ips = make(map[string]struct{})
			ipSets[onlineUser.UID] = ips
		}
		ips[onlineUser.IP] = struct{}{}
	}
	if len(ipSets) == 0 {
		return nil
	}

	// json structure: {uid1: [ip1, ip2], uid2: [ip1]}
	data := make(map[int][]string, len(ipSets))
	for uid, ips := range ipSets {
		list := make([]string, 0, len(ips))
		for ip := range ips {
			list = append(list, ip)
		}
		data[uid] = list
	}

	res, err := c.client.R().SetBody(data).ForceContentType("application/json").Post(path)
	if _, err := c.parseResponse(res, path, err); err != nil {
		return err
	}

	return nil
}

// ReportNodeStatus reports the node system status
// (POST /api/v1/server/UniProxy/status).
func (c *APIClient) ReportNodeStatus(nodeStatus *api.NodeStatus) error {
	path := "/api/v1/server/UniProxy/status"

	cpu := nodeStatus.CPU
	if cpu < 0 {
		cpu = 0
	} else if cpu > 100 {
		cpu = 100
	}

	data := map[string]interface{}{
		"cpu":  cpu,
		"mem":  map[string]uint64{"total": nodeStatus.MemTotal, "used": nodeStatus.MemUsed},
		"swap": map[string]uint64{"total": nodeStatus.SwapTotal, "used": nodeStatus.SwapUsed},
		"disk": map[string]uint64{"total": nodeStatus.DiskTotal, "used": nodeStatus.DiskUsed},
	}

	res, err := c.client.R().SetBody(data).ForceContentType("application/json").Post(path)
	if _, err := c.parseResponse(res, path, err); err != nil {
		return err
	}

	return nil
}

// ReportIllegal implements the API interface
func (c *APIClient) ReportIllegal(detectResultList *[]api.DetectResult) error {
	return nil
}

// GetNodeRule implements the API interface
func (c *APIClient) GetNodeRule() (*[]api.DetectRule, error) {
	ruleList := make([]api.DetectRule, 0, len(c.LocalRuleList))
	ruleList = append(ruleList, c.LocalRuleList...)

	sc := c.currentConfig()
	if sc == nil {
		return &ruleList, nil
	}
	for i := range sc.Routes {
		r := &sc.Routes[i]
		if r.Action != "block" || len(r.Match) == 0 {
			continue
		}
		pattern, err := regexp.Compile(strings.Join(r.Match, "|"))
		if err != nil {
			log.Printf("Skipping invalid block rule %d: %s", r.Id, err)
			continue
		}
		id := r.Id
		if id == 0 {
			id = i
		}
		ruleList = append(ruleList, api.DetectRule{
			ID:      id,
			Pattern: pattern,
		})
	}

	return &ruleList, nil
}

func (s *serverConfig) parseDNSConfig() (nameServerList []*conf.NameServerConfig) {
	for i := range s.Routes {
		if s.Routes[i].Action == "dns" {
			nameServerList = append(nameServerList, &conf.NameServerConfig{
				Address: &conf.Address{Address: net.ParseAddress(s.Routes[i].ActionValue)},
				Domains: s.Routes[i].Match,
			})
		}
	}

	return
}
