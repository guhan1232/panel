// Package config 面板配置：默认自动生成 config.yaml（含随机安全入口）。
package config

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync"

	"gopkg.in/yaml.v3"
)

// 端口随机化范围：面板默认监听端口在此区间内随机挑选。
const (
	PortMin = 10000
	PortMax = 30000
)

// randomFreePort 在 [PortMin, PortMax] 中随机挑选一个当前空闲的 TCP 端口。
func randomFreePort() (int, error) {
	span := big.NewInt(int64(PortMax - PortMin + 1))
	for i := 0; i < 50; i++ {
		n, err := rand.Int(rand.Reader, span)
		if err != nil {
			return 0, err
		}
		port := PortMin + int(n.Int64())
		l, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
		if err == nil {
			_ = l.Close()
			return port, nil
		}
	}
	return 0, fmt.Errorf("%d-%d 范围内未找到空闲端口", PortMin, PortMax)
}

// TLSConfig TLS 配置；cert/key 为空时自动使用内置中间 CA 签发。
type TLSConfig struct {
	Enabled bool   `yaml:"enabled"`
	Cert    string `yaml:"cert"`
	Key     string `yaml:"key"`
	// AcmeFirstBoot 首启尝试 Let's Encrypt 免费签发 IP 证书（install.sh 预检通过时写入）：
	// 面板首启先用内置 CA/自签兜底保证立即可用，后台再签 LE 短期证书换新；签发失败保留
	// 兜底证书继续运行。一次性标记：进入签发流程后自动清除，不重复尝试。
	AcmeFirstBoot bool `yaml:"acme_first_boot,omitempty"`
}

type ServerConfig struct {
	Listen   string    `yaml:"listen"`
	Entrance string    `yaml:"entrance"`
	Secret   string    `yaml:"secret"` // 32 字节 hex；终端凭据等本地加密用途（缺省自动生成 .term.key）
	TLS      TLSConfig `yaml:"tls"`
	// TrustedProxies 可信反向代理网段（如 ["10.0.0.0/8","127.0.0.1"]）。
	// 缺省为空 = 不信任任何代理头，ClientIP 一律取 TCP 对端地址，伪造 X-Forwarded-For 无法绕过登录锁定。
	// 仅当面板确实部署在可信反向代理之后时才配置。
	TrustedProxies []string `yaml:"trusted_proxies"`
}

type Config struct {
	Path     string       `yaml:"-"` // 配置文件路径（Load 时记录，面板备份用）
	Server   ServerConfig `yaml:"server"`
	DataDir  string       `yaml:"data_dir"`
	LogDir   string       `yaml:"log_dir"`
	LogLevel string       `yaml:"log_level"`
}

func randomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Load 读取配置；文件不存在时生成默认配置并保存，返回的 cfg 同时带兜底默认值。
func Load(path string) (*Config, error) {
	cfg := &Config{}
	if data, err := os.ReadFile(path); err == nil {
		// SEC-09：空/全空白配置文件会被 yaml 解析成空结构，默认补齐逻辑不会恢复
		// 入口与 TLS——拒绝静默降级启动，保留原文件便于从备份恢复。
		if len(bytes.TrimSpace(data)) == 0 {
			return nil, fmt.Errorf("配置文件 %s 为空，拒绝静默降级启动（请从备份恢复 config.yaml）", path)
		}
		if err := yaml.Unmarshal(data, cfg); err != nil {
			return nil, fmt.Errorf("解析配置 %s: %w", path, err)
		}
		// 缺少安全入口的配置不属于有效配置（无入口面板不可访问）；报错而非无声生成。
		if cfg.Server.Entrance == "" {
			return nil, fmt.Errorf("配置文件 %s 缺少安全入口（server.entrance），拒绝静默降级启动（请从备份恢复）", path)
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	} else {
		cfg = defaultConfig()
		if err := cfg.Save(path); err != nil {
			return nil, err
		}
	}
	listenWasEmpty := cfg.Server.Listen == ""
	applyDefaults(cfg)
	// listen 原为空时把生成的随机端口持久化，避免每次重启端口漂移
	if listenWasEmpty && cfg.Server.Listen != "" {
		if err := cfg.Save(path); err != nil {
			return nil, err
		}
	}
	cfg.Path = path
	return cfg, nil
}

func defaultConfig() *Config {
	// 面板端口在 [10000, 30000] 中随机开放；探测失败兜底 24443
	port, err := randomFreePort()
	if err != nil {
		port = 24443
	}
	return &Config{
		Server: ServerConfig{
			Listen:   fmt.Sprintf(":%d", port),
			Entrance: randomToken(4),           // 8 位随机安全入口
			TLS:      TLSConfig{Enabled: true}, // 新装默认 HTTPS（首次启动使用内置中间 CA 签发，含公网 IP SAN）
		},
		DataDir:  "data",
		LogDir:   "logs",
		LogLevel: "info",
	}
}

func applyDefaults(cfg *Config) {
	if cfg.Server.Listen == "" {
		// 未指定端口时在随机区间内挑选（每次生成可能不同，建议固定端口时显式配置）
		if port, err := randomFreePort(); err == nil {
			cfg.Server.Listen = fmt.Sprintf(":%d", port)
		} else {
			cfg.Server.Listen = ":24443"
		}
	}
	if cfg.DataDir == "" {
		cfg.DataDir = "data"
	}
	if cfg.LogDir == "" {
		cfg.LogDir = "logs"
	}
	if cfg.LogLevel == "" {
		cfg.LogLevel = "info"
	}
}

// saveMu 保存串行化（SEC-09）：临时文件名固定，并发保存不能交错写出。
var saveMu sync.Mutex

// Save 原子化写入配置（SEC-09）：同目录临时文件 + fsync + rename 替换，
// 避免写一半/磁盘满/中断在 config.yaml 留下空内容导致重启后入口与 TLS 丢失。
func (c *Config) Save(path string) error {
	saveMu.Lock()
	defer saveMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	// Go 的 os.Rename 在 Windows/Linux 上均覆盖已存在目标（MoveFileEx REPLACE_EXISTING / rename(2)）
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
