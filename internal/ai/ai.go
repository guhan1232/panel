// Package ai OpenAI 兼容大模型客户端（面板各模块共用，如漏洞扫描的 AI 分析）。
// 配置持久化在 Setting 键 ai_config_json；对外仅 HTTPS JSON 出站调用，无 SDK 依赖。
// 密钥落库明文（与 SSH 主机凭据同等敏感级），API 回显一律掩码。
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// Config AI 接入配置（OpenAI 兼容 /chat/completions 协议）。
type Config struct {
	Enabled    bool   `json:"enabled"`
	Preset     string `json:"preset"`      // deepseek | glm | kimi | qwen | openai | custom
	BaseURL    string `json:"base_url"`    // 形如 https://api.deepseek.com（不含 /chat/completions）
	APIKey     string `json:"api_key"`     // 保存时空串 = 不变更旧值（掩码回显所致）
	Model      string `json:"model"`
	TimeoutSec int    `json:"timeout_sec"` // 单次请求超时秒数（默认 120）
}

// Preset 厂商预置（前端一键填充官方地址）。
type Preset struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	BaseURL string `json:"base_url"`
	Model   string `json:"model"`
}

var Presets = []Preset{
	{Key: "deepseek", Name: "DeepSeek", BaseURL: "https://api.deepseek.com", Model: "deepseek-chat"},
	{Key: "glm", Name: "智谱 GLM", BaseURL: "https://open.bigmodel.cn/api/paas/v4", Model: "glm-4-flash"},
	{Key: "kimi", Name: "Kimi (Moonshot)", BaseURL: "https://api.moonshot.cn/v1", Model: "moonshot-v1-8k"},
	{Key: "qwen", Name: "通义千问", BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1", Model: "qwen-plus"},
	{Key: "sensenova", Name: "商汤 SenseNova", BaseURL: "https://api.sensenova.cn/compatible-mode/v1", Model: "sensenova-6.8-flash-lite"},
	{Key: "openai", Name: "OpenAI", BaseURL: "https://api.openai.com/v1", Model: "gpt-4o-mini"},
	{Key: "custom", Name: "自定义", BaseURL: "", Model: ""},
}

// Load 读取 AI 配置（含默认值兜底）。
func Load(db *gorm.DB) Config {
	cfg := Config{Preset: "custom", TimeoutSec: 240}
	if raw := core.GetSetting(db, core.KAIConfig); raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	if cfg.TimeoutSec <= 0 || cfg.TimeoutSec > 900 {
		cfg.TimeoutSec = 240
	}
	return cfg
}

// Save 写回 AI 配置。
func Save(db *gorm.DB, cfg Config) error {
	if cfg.TimeoutSec <= 0 || cfg.TimeoutSec > 900 {
		cfg.TimeoutSec = 240
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return core.SetSetting(db, core.KAIConfig, string(b))
}

// Masked 对外回显视图：密钥掩码 + 是否已配置标记。
func Masked(cfg Config) map[string]any {
	key := ""
	if cfg.APIKey != "" {
		if len(cfg.APIKey) > 8 {
			key = cfg.APIKey[:4] + "****" + cfg.APIKey[len(cfg.APIKey)-4:]
		} else {
			key = "****"
		}
	}
	return map[string]any{
		"enabled": cfg.Enabled, "preset": cfg.Preset, "base_url": cfg.BaseURL,
		"api_key_masked": key, "has_key": cfg.APIKey != "",
		"model": cfg.Model, "timeout_sec": cfg.TimeoutSec,
	}
}

// Ready 配置是否可用（启用 + 地址/密钥/模型齐全）。
func (c Config) Ready() bool {
	return c.Enabled && c.BaseURL != "" && c.APIKey != "" && c.Model != ""
}

// Chat 单轮对话（system+user），返回首条回复文本。
// jsonMode 请求 JSON 输出；部分厂商不支持 response_format 时自动降级重试一次。
func (c Config) Chat(ctx context.Context, system, user string, jsonMode bool) (string, error) {
	if !c.Ready() {
		return "", fmt.Errorf("AI 未启用或配置不完整（地址/密钥/模型）")
	}
	timeout := time.Duration(c.TimeoutSec) * time.Second
	url := strings.TrimRight(c.BaseURL, "/") + "/chat/completions"
	call := func(useJSON, useReasoning bool) ([]byte, int, error) {
		payload := map[string]any{
			"model": c.Model,
			"messages": []map[string]string{
				{"role": "system", "content": system},
				{"role": "user", "content": user},
			},
			"temperature": 0.2,
			"stream":      false,
		}
		if useJSON {
			payload["response_format"] = map[string]string{"type": "json_object"}
		}
		if useReasoning {
			// 抑制思维链：带 reasoning 的模型对长分析 prompt 思考 token 爆炸（实测商汤 19s→6.6s）；
			// 不支持的厂商返回 4xx 时自动降级去掉。
			payload["reasoning_effort"] = "low"
		}
		body, _ := json.Marshal(payload)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
		client := &http.Client{Timeout: timeout}
		resp, err := client.Do(req)
		if err != nil {
			return nil, 0, err
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		return data, resp.StatusCode, err
	}

	hasErr := func(data []byte) bool {
		var probe struct {
			Error *struct{ Message string `json:"message"` } `json:"error"`
		}
		return json.Unmarshal(data, &probe) == nil && probe.Error != nil
	}

	data, status, err := call(jsonMode, true)
	// OBS-09：401/403 认证失败与 429 限流不触发参数兼容降级——参数调整不会改变
	// 认证/限流结果，降级重试只会叠加无效请求；仅参数不支持类错误逐级降级。
	notDegradable := func(s int) bool {
		return s == http.StatusUnauthorized || s == http.StatusForbidden || s == http.StatusTooManyRequests
	}
	if err == nil && status >= 400 && hasErr(data) && !notDegradable(status) {
		// 逐级降级：reasoning_effort 不被支持 → 去掉；response_format 不被支持 → 去掉
		data, status, err = call(jsonMode, false)
		if err == nil && status >= 400 && hasErr(data) && jsonMode && !notDegradable(status) {
			data, status, err = call(false, false)
		}
	}
	if err != nil {
		// 超时/网络类错误给出可操作的中文提示：非流式调用要等模型完整生成才返回响应头，
		// 长分析 prompt 下短超时必挂；端点填错（如把 OAuth 域名当 API 域名）也表现为超时。
		var ne net.Error
		if (errors.As(err, &ne) && ne.Timeout()) || errors.Is(err, context.DeadlineExceeded) {
			return "", fmt.Errorf("AI 请求超时（等待响应超过 %d 秒无响应头）。请确认：① 接口地址是厂商的 OpenAI 兼容端点（而非 OAuth/控制台域名，如商汤应为 https://api.sensenova.cn/compatible-mode/v1）；② 网络可访问该域名；③ 大模型分析较慢时在设置中调大「请求超时」（建议 300 秒以上）", c.TimeoutSec)
		}
		return "", fmt.Errorf("AI 请求失败: %w", err)
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("AI 接口返回 %d: %s", status, truncateStr(string(data), 200))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", fmt.Errorf("AI 响应解析失败: %w", err)
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("AI 返回空回复")
	}
	content := out.Choices[0].Message.Content
	slog.Info("AI 调用完成", "caller", "ai", "model", c.Model, "bytes", len(content))
	return content, nil
}

// Test 连通性测试（发送一条极短消息）。
func (c Config) Test(ctx context.Context) error {
	out, err := c.Chat(ctx, "你是连通性测试助手。", "收到请回复 ok", false)
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) == "" {
		return fmt.Errorf("模型返回空内容")
	}
	return nil
}

// IsRateLimited 判断错误是否为厂商限流（429/rate limit），供调用方做退避重试。
func IsRateLimited(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "429") || strings.Contains(strings.ToLower(s), "rate limit") ||
		strings.Contains(strings.ToLower(s), "rate_limit") || strings.Contains(s, "过于频繁")
}

// ExtractJSON 从模型输出中提取第一个 JSON 对象文本（优先 ```json 围栏，退回首尾大括号）。
func ExtractJSON(s string) string {
	if m := jsonFenceRe.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start >= 0 && end > start {
		return s[start : end+1]
	}
	return s
}

var jsonFenceRe = regexp.MustCompile("(?s)```(?:json)?\\s*(\\{.*\\})\\s*```")

func truncateStr(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
