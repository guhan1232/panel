//go:build windows

// Package store —— Windows 桌面客户端的本地数据层。
//
// 面板（服务器）接入配置持久化 + Windows DPAPI 凭据加密 + 地址/二维码解析。
// 存储位置：%AppData%\HanyuxinPanel\desktop\servers.json（可被
// HXY_DESKTOP_PROFILE 环境变量覆盖，供 E2E 冒烟测试隔离）。
package store

import (
	"encoding/json"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// clearPasswordMark 密码类字段的「清除」哨兵值（空串=保持不变）。
const ClearPasswordMark = "\x00clear"

// SSHConfig SSH/SFTP 直连配置。
type SSHConfig struct {
	Host     string `json:"ssh_host"`     // 空 = 取面板地址域名
	Port     int    `json:"ssh_port"`     // 0 = 22
	User     string `json:"ssh_user"`     // 空 = root
	Password string `json:"ssh_password"` // dpapi: 密文
	Key      string `json:"ssh_key"`      // dpapi: 密文（私钥 PEM，可选）
}

// FTPConfig FTP 直连配置。
type FTPConfig struct {
	Host     string `json:"ftp_host"`     // 空 = 取 SSH 地址
	Port     int    `json:"ftp_port"`     // 0 = 21
	User     string `json:"ftp_user"`     // 空 = anonymous
	Password string `json:"ftp_password"` // dpapi: 密文
}

// Server 一个面板接入配置（对应 Android APP 的服务器列表）。
type Server struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Host       string    `json:"host"`     // https://1.2.3.4:8080（不含路径）
	Entrance   string    `json:"entrance"` // 安全入口（/s/<entrance>）
	Username   string    `json:"username"`
	Password   string    `json:"password"` // dpapi: 密文；空=未保存
	BindKey    string    `json:"bind_key"` // dpapi: 密文；绑定二维码 key，用于免密自动登录
	SSH        SSHConfig `json:"ssh"`
	FTP        FTPConfig `json:"ftp"`
	CreatedAt  time.Time `json:"created_at"`
	LastOpenAt time.Time `json:"last_open_at"`
}

// View 列表/表单视图：密码/密钥不出进程，只回 has_* 布尔与默认值推导。
type View struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Host        string `json:"host"`
	Entrance    string `json:"entrance"`
	Username    string `json:"username"`
	HasPassword bool   `json:"has_password"`
	HasBindKey  bool   `json:"has_bind_key"`
	SSH         struct {
		Host        string `json:"ssh_host"`
		Port        int    `json:"ssh_port"`
		User        string `json:"ssh_user"`
		HasPassword bool   `json:"has_password"`
		HasKey      bool   `json:"has_key"`
		Ready       bool   `json:"ready"`
	} `json:"ssh"`
	FTP struct {
		Host        string `json:"ftp_host"`
		Port        int    `json:"ftp_port"`
		User        string `json:"ftp_user"`
		HasPassword bool   `json:"has_password"`
		Ready       bool   `json:"ready"`
	} `json:"ftp"`
	LastOpenAt string `json:"last_open_at"`
}

// Store 服务器列表存储（进程内互斥，写盘原子替换）。
type Store struct {
	mu      sync.Mutex
	path    string
	Servers []*Server `json:"servers"`
}

// DataDir 数据目录（%AppData%\HanyuxinPanel\desktop；测试可覆盖）。
func DataDir() string {
	if p := os.Getenv("HXY_DESKTOP_PROFILE"); p != "" {
		return p
	}
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		base = "."
	}
	return filepath.Join(base, "HanyuxinPanel", "desktop")
}

// ProfileDir WebView2 用户数据目录（登录会话持久化）。
func ProfileDir(dataDir string) string { return filepath.Join(dataDir, "webview-profile") }

// Load 加载（不存在则空表）。
func Load(dataDir string) *Store {
	_ = os.MkdirAll(dataDir, 0o700)
	s := &Store{path: filepath.Join(dataDir, "servers.json")}
	if b, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(b, s)
	}
	return s
}

// Save 原子写盘。
func (s *Store) Save() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saveLocked()
}

func (s *Store) saveLocked() {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return
	}
	tmp := s.path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, s.path)
	}
}

// Get 按 ID 取（引用只读使用）。
func (s *Store) Get(id string) *Server {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sv := range s.Servers {
		if sv.ID == id {
			return sv
		}
	}
	return nil
}

// Remove 删除。
func (s *Store) Remove(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, sv := range s.Servers {
		if sv.ID == id {
			s.Servers = append(s.Servers[:i], s.Servers[i+1:]...)
			s.saveLocked()
			return true
		}
	}
	return false
}

// TouchOpen 记录最近打开时间。
func (s *Store) TouchOpen(id string) {
	s.mu.Lock()
	for _, sv := range s.Servers {
		if sv.ID == id {
			sv.LastOpenAt = time.Now()
		}
	}
	s.mu.Unlock()
	s.Save()
}

// ListViews 脱敏视图列表。
func (s *Store) ListViews() []*View {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*View, 0, len(s.Servers))
	for _, sv := range s.Servers {
		out = append(out, sv.view())
	}
	return out
}

func (sv *Server) view() *View {
	v := &View{
		ID: sv.ID, Name: sv.Name, Host: sv.Host, Entrance: sv.Entrance,
		Username: sv.Username, HasPassword: sv.Password != "",
		HasBindKey: sv.BindKey != "",
		LastOpenAt: FormatTime(sv.LastOpenAt),
	}
	v.SSH.Host, v.SSH.Port, v.SSH.User = sv.SSHTarget()
	v.SSH.HasPassword = sv.SSH.Password != ""
	v.SSH.HasKey = sv.SSH.Key != ""
	v.SSH.Ready = sv.HasSSH()
	v.FTP.Host, v.FTP.Port, v.FTP.User = sv.FTPTarget()
	v.FTP.HasPassword = sv.FTP.Password != ""
	v.FTP.Ready = true
	return v
}

// SavePayload JSON 载荷式新增/更新（管理页表单 → srvSave 绑定）。
// 密码类字段语义：空串=保持不变，ClearPasswordMark=清除，其余=替换；
// Payload.Clear=true 时全部密文类字段清空。
type SavePayload struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Host     string    `json:"host"`
	Entrance string    `json:"entrance"`
	Username string    `json:"username"`
	Password string    `json:"password"`
	BindKey  string    `json:"bind_key"`
	Clear    bool      `json:"clear"`
	SSH      SSHConfig `json:"ssh"`
	FTP      FTPConfig `json:"ftp"`
}

var ErrInvalidPanel = &strErr{"面板地址或安全入口无效"}

type strErr struct{ msg string }

func (e *strErr) Error() string { return e.msg }

// Upsert 应用载荷（校验 + 密文语义处理 + 持久化）。
func (s *Store) Upsert(p SavePayload) (*Server, error) {
	host, entrance := NormalizePanelInput(strings.TrimSpace(p.Host), strings.TrimSpace(p.Entrance))
	s.mu.Lock()
	defer s.mu.Unlock()
	var sv *Server
	for _, cur := range s.Servers {
		if cur.ID == p.ID {
			sv = cur
			break
		}
	}
	if sv == nil {
		if host == "" || entrance == "" {
			return nil, ErrInvalidPanel
		}
		sv = &Server{ID: NewID(), CreatedAt: time.Now()}
		s.Servers = append(s.Servers, sv)
	}
	if strings.TrimSpace(p.Name) != "" {
		sv.Name = strings.TrimSpace(p.Name)
	} else if host != "" {
		sv.Name = HostDisplay(host)
	}
	if host != "" {
		sv.Host = host
	}
	if entrance != "" {
		sv.Entrance = entrance
	}
	sv.Username = strings.TrimSpace(p.Username)
	if err := ApplySecret(&sv.Password, p.Password, p.Clear); err != nil {
		return nil, err
	}
	if err := ApplySecret(&sv.BindKey, p.BindKey, p.Clear); err != nil {
		return nil, err
	}
	sv.SSH.Host = strings.TrimSpace(p.SSH.Host)
	sv.SSH.Port = p.SSH.Port
	sv.SSH.User = strings.TrimSpace(p.SSH.User)
	if err := ApplySecret(&sv.SSH.Password, p.SSH.Password, p.Clear); err != nil {
		return nil, err
	}
	if err := ApplySecret(&sv.SSH.Key, p.SSH.Key, p.Clear); err != nil {
		return nil, err
	}
	sv.FTP.Host = strings.TrimSpace(p.FTP.Host)
	sv.FTP.Port = p.FTP.Port
	sv.FTP.User = strings.TrimSpace(p.FTP.User)
	if err := ApplySecret(&sv.FTP.Password, p.FTP.Password, p.Clear); err != nil {
		return nil, err
	}
	s.saveLocked()
	return sv, nil
}

// ApplySecret 密文字段更新语义。
func ApplySecret(field *string, val string, clear bool) error {
	switch {
	case clear:
		*field = ""
	case val == ClearPasswordMark:
		*field = ""
	case val != "":
		enc, err := ProtectSecret(val)
		if err != nil {
			return err
		}
		*field = enc
	}
	return nil
}

// ---- Server 派生方法 ----

// SSHTarget 解析实际 SSH 连接参数（补默认值）。
func (sv *Server) SSHTarget() (host string, port int, user string) {
	host = sv.SSH.Host
	if host == "" {
		host = HostDisplay(sv.Host)
	}
	if h, p, err := net.SplitHostPort(host); err == nil {
		host = h
		if sv.SSH.Port == 0 {
			port, _ = strconv.Atoi(p)
		}
	}
	if port == 0 {
		port = sv.SSH.Port
	}
	if port == 0 {
		port = 22
	}
	user = sv.SSH.User
	if user == "" {
		user = "root"
	}
	return host, port, user
}

// FTPTarget 解析实际 FTP 连接参数（补默认值）。
func (sv *Server) FTPTarget() (host string, port int, user string) {
	host = sv.FTP.Host
	if host == "" {
		host, _, _ = sv.SSHTarget()
	}
	port = sv.FTP.Port
	if port == 0 {
		port = 21
	}
	user = sv.FTP.User
	if user == "" {
		user = "anonymous"
	}
	return host, port, user
}

// HasSSH 是否具备直连 SSH 的最小条件。
func (sv *Server) HasSSH() bool {
	return sv.SSH.User != "" && (sv.SSH.Password != "" || sv.SSH.Key != "")
}

// Credentials 解密面板账密。
func (sv *Server) Credentials() (string, string, error) {
	if sv.Password == "" {
		return "", "", nil
	}
	p, err := UnprotectSecret(sv.Password)
	if err != nil {
		return "", "", err
	}
	return sv.Username, p, nil
}

// BindCredentials 解密绑定密钥。
func (sv *Server) BindCredentials() (string, error) {
	if sv.BindKey == "" {
		return "", nil
	}
	return UnprotectSecret(sv.BindKey)
}

// ---- 地址解析与拼接 ----

// ParseBindText 解析绑定/登录二维码内容或完整面板地址。
// 支持：hanyuxin://bind（提取 key）、hanyuxin://login（key 一次性忽略）、
// https://host:port/s/<code>、https://host:port。
func ParseBindText(text string) (host, entrance, key string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", "", ""
	}
	if strings.HasPrefix(text, "hanyuxin://") {
		if u, err := url.Parse(text); err == nil {
			q := u.Query()
			if strings.HasPrefix(strings.TrimPrefix(text, "hanyuxin://"), "bind") {
				key = strings.TrimSpace(q.Get("key"))
			}
			return strings.TrimRight(q.Get("host"), "/"), strings.TrimSpace(q.Get("entrance")), key
		}
		return "", "", ""
	}
	if u, err := url.Parse(text); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		host, entrance = SplitPanelURL(u)
		return host, entrance, ""
	}
	return "", "", ""
}

// BindName 解析二维码 name 参数。
func BindName(text string) string {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "hanyuxin://") {
		return ""
	}
	if u, err := url.Parse(text); err == nil {
		return strings.TrimSpace(u.Query().Get("name"))
	}
	return ""
}

// NormalizePanelInput 归一化面板地址与安全入口（兼容直接粘贴完整地址）。
func NormalizePanelInput(host, entrance string) (string, string) {
	if strings.HasPrefix(host, "hanyuxin://") {
		h, e, _ := ParseBindText(host)
		if e != "" {
			if entrance == "" {
				entrance = e
			}
			return h, entrance
		}
	}
	if u, err := url.Parse(host); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		h, e := SplitPanelURL(u)
		if e != "" && entrance == "" {
			entrance = e
		}
		host = h
	}
	host = strings.TrimRight(host, "/")
	entrance = strings.Trim(strings.TrimSpace(entrance), "/")
	return host, entrance
}

// SplitPanelURL 从完整 URL 拆出 base 地址与 /s/ 入口码。
func SplitPanelURL(u *url.URL) (host, entrance string) {
	path := strings.Trim(u.Path, "/")
	host = u.Scheme + "://" + u.Host
	if strings.HasPrefix(path, "s/") {
		entrance = strings.Trim(strings.TrimPrefix(path, "s/"), "/")
	}
	return host, entrance
}

// PanelURL 拼面板入口访问地址。
func PanelURL(host, entrance string) string {
	return strings.TrimRight(host, "/") + "/s/" + strings.Trim(entrance, "/")
}

// HostDisplay 去掉 scheme 的展示形式。
func HostDisplay(host string) string {
	return strings.TrimPrefix(strings.TrimPrefix(host, "https://"), "http://")
}

// FormatTime 时间展示（零值空串）。
func FormatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04")
}

// NewID 16 字节随机 hex。
func NewID() string {
	b := make([]byte, 16)
	if _, err := randRead(b); err != nil {
		panic(err)
	}
	return hexEncode(b)
}
