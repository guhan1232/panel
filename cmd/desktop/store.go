//go:build windows

// store.go —— 面板（服务器）列表持久化。
//
// 存储位置：%AppData%\HanyuxinPanel\desktop\servers.json
// 密码字段以 Windows DPAPI（CurrentUser 作用域）加密后落盘（dpapi: 前缀），
// 仅当前 Windows 账户可解密，换机器/换用户不可读，明文永不落盘。
package main

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// server 一个面板接入配置（对应 Android APP 的服务器列表）。
type server struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Host       string    `json:"host"`     // https://1.2.3.4:8080（不含路径）
	Entrance   string    `json:"entrance"` // 安全入口（/s/<entrance>）
	Username   string    `json:"username"`
	Password   string    `json:"password"` // dpapi: 密文；空=未保存
	BindKey    string    `json:"bind_key"` // dpapi: 密文；绑定二维码 key，用于免密自动登录
	CreatedAt  time.Time `json:"created_at"`
	LastOpenAt time.Time `json:"last_open_at"`
}

// serverView 列表视图：密码/密钥不出进程，只回 has_* 布尔。
type serverView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Host        string `json:"host"`
	Entrance    string `json:"entrance"`
	Username    string `json:"username"`
	HasPassword bool   `json:"has_password"`
	HasBindKey  bool   `json:"has_bind_key"`
	LastOpenAt  string `json:"last_open_at"`
}

type store struct {
	mu      sync.Mutex
	path    string
	Servers []*server `json:"servers"`
}

func dataDir() string {
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		base = "."
	}
	return filepath.Join(base, "HanyuxinPanel", "desktop")
}

func profileDir(dataDir string) string { return filepath.Join(dataDir, "webview-profile") }

func mustMkdir(dir string) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		panic(err)
	}
}

func loadStore(dataDir string) *store {
	mustMkdir(dataDir)
	s := &store{path: filepath.Join(dataDir, "servers.json")}
	if b, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(b, s)
	}
	return s
}

func (s *store) save() {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return
	}
	tmp := s.path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, s.path)
	}
}

func (s *store) get(id string) *server {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sv := range s.Servers {
		if sv.ID == id {
			return sv
		}
	}
	return nil
}

// upsert 新增或更新基础字段（密码另由 setPassword 处理）。
func (s *store) upsert(id, name, host, entrance, username string) *server {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sv := range s.Servers {
		if sv.ID == id {
			sv.Name, sv.Host, sv.Entrance, sv.Username = name, host, entrance, username
			return sv
		}
	}
	sv := &server{
		ID: newID(), Name: name, Host: host, Entrance: entrance,
		Username: username, CreatedAt: time.Now(),
	}
	s.Servers = append(s.Servers, sv)
	return sv
}

func (s *store) remove(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, sv := range s.Servers {
		if sv.ID == id {
			s.Servers = append(s.Servers[:i], s.Servers[i+1:]...)
			return true
		}
	}
	return false
}

func (s *store) touchOpen(id string) {
	s.mu.Lock()
	for _, sv := range s.Servers {
		if sv.ID == id {
			sv.LastOpenAt = time.Now()
		}
	}
	s.mu.Unlock()
	s.save()
}

func (s *store) listRedacted() []*serverView {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*serverView, 0, len(s.Servers))
	for _, sv := range s.Servers {
		out = append(out, &serverView{
			ID: sv.ID, Name: sv.Name, Host: sv.Host, Entrance: sv.Entrance,
			Username: sv.Username, HasPassword: sv.Password != "",
			HasBindKey: sv.BindKey != "",
			LastOpenAt: formatTime(sv.LastOpenAt),
		})
	}
	return out
}

// credentials 解密账密（DPAPI 失败视为未保存）。
func (sv *server) credentials() (string, string, error) {
	if sv.Password == "" {
		return "", "", nil
	}
	p, err := dpapiUnprotect(sv.Password)
	if err != nil {
		return "", "", err
	}
	return sv.Username, p, nil
}

func (sv *server) setPassword(plain string) error {
	if plain == "" {
		sv.Password = ""
		return nil
	}
	enc, err := dpapiProtect(plain)
	if err != nil {
		return err
	}
	sv.Password = enc
	return nil
}

// bindCredentials 解密绑定密钥（DPAPI 失败视为未保存）。
func (sv *server) bindCredentials() (string, error) {
	if sv.BindKey == "" {
		return "", nil
	}
	return dpapiUnprotect(sv.BindKey)
}

func (sv *server) setBindKey(plain string) error {
	if plain == "" {
		sv.BindKey = ""
		return nil
	}
	enc, err := dpapiProtect(plain)
	if err != nil {
		return err
	}
	sv.BindKey = enc
	return nil
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04")
}

// ---- 地址解析与拼接 ----

// parseBindText 解析绑定/登录二维码内容或完整面板地址。
// 支持：
//  1. hanyuxin://bind?v=1&host=<url-encoded>&entrance=<code>&key=<绑定密钥>...
//     （Web 端「绑定 APP」二维码原样粘贴，key 用于免密自动登录）
//  2. hanyuxin://login?...（扫码登录码：key 一次性，忽略）
//  3. https://1.2.3.4:8080/s/<code>（完整访问地址）
//  4. https://1.2.3.4:8080 （不带入口，entrance 返回空）
func parseBindText(text string) (host, entrance, key string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", "", ""
	}
	if strings.HasPrefix(text, "hanyuxin://") {
		if u, err := url.Parse(text); err == nil {
			q := u.Query()
			// 仅「绑定 APP」码（hanyuxin://bind）的 key 可复用；登录码 key 一次性
			if strings.HasPrefix(strings.TrimPrefix(text, "hanyuxin://"), "bind") {
				key = strings.TrimSpace(q.Get("key"))
			}
			return strings.TrimRight(q.Get("host"), "/"), strings.TrimSpace(q.Get("entrance")), key
		}
		return "", "", ""
	}
	if u, err := url.Parse(text); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		host, entrance = splitPanelURL(u)
		return host, entrance, ""
	}
	return "", "", ""
}

// bindName 解析二维码文本中的 name 参数（「绑定 APP」码承载面板名称）。
func bindName(text string) string {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "hanyuxin://") {
		return ""
	}
	if u, err := url.Parse(text); err == nil {
		return strings.TrimSpace(u.Query().Get("name"))
	}
	return ""
}

// normalizePanelInput 归一化面板地址与安全入口（兼容直接粘贴完整地址）。
func normalizePanelInput(host, entrance string) (string, string) {
	if strings.HasPrefix(host, "hanyuxin://") {
		h, e, _ := parseBindText(host)
		if e != "" {
			if entrance == "" {
				entrance = e
			}
			return h, entrance
		}
	}
	if u, err := url.Parse(host); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		h, e := splitPanelURL(u)
		if e != "" && entrance == "" {
			entrance = e
		}
		host = h
	}
	host = strings.TrimRight(host, "/")
	entrance = strings.Trim(strings.TrimSpace(entrance), "/")
	return host, entrance
}

// splitPanelURL 从完整 URL 拆出 base 地址与 /s/ 入口码。
func splitPanelURL(u *url.URL) (host, entrance string) {
	path := u.Path
	host = u.Scheme + "://" + u.Host
	path = strings.Trim(path, "/")
	if strings.HasPrefix(path, "s/") {
		entrance = strings.TrimPrefix(path, "s/")
	}
	entrance = strings.Trim(strings.TrimSpace(entrance), "/")
	return host, entrance
}

func panelURL(host, entrance string) string {
	return strings.TrimRight(host, "/") + "/s/" + strings.Trim(entrance, "/")
}

func hostDisplay(host string) string {
	return strings.TrimPrefix(strings.TrimPrefix(host, "https://"), "http://")
}
