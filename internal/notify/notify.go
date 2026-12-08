// Package notify 通知渠道：邮件 SMTP + IM Webhook（钉钉/企业微信/飞书/通用）。
package notify

import (
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"cnb.cool/hanyuxin/panel/internal/core"
)

// EmailConfig 邮件通知配置。
type EmailConfig struct {
	Enabled bool     `json:"enabled"`
	Host    string   `json:"host"`
	Port    int      `json:"port"`
	User    string   `json:"user"`
	Pass    string   `json:"pass"`
	From    string   `json:"from"`
	To      []string `json:"to"`
	SSL     bool     `json:"ssl"` // 465 隐式 TLS；否则 STARTTLS/明文
}

// WebhookConfig IM Webhook 配置。
type WebhookConfig struct {
	Enabled bool   `json:"enabled"`
	Type    string `json:"type"`              // generic | dingtalk | wecom | feishu | serverchan | bark | telegram
	ChatID  string `json:"chat_id,omitempty"` // telegram 用
	URL     string `json:"url"`
}

func GetEmail(db *gorm.DB) EmailConfig {
	var c EmailConfig
	_ = json.Unmarshal([]byte(core.GetSetting(db, core.KNotifyEmail)), &c)
	if c.Port == 0 {
		c.Port = 465
	}
	return c
}

func SaveEmail(db *gorm.DB, c EmailConfig) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return core.SetSetting(db, core.KNotifyEmail, string(data))
}

func GetWebhook(db *gorm.DB) WebhookConfig {
	var c WebhookConfig
	_ = json.Unmarshal([]byte(core.GetSetting(db, core.KNotifyWebhook)), &c)
	return c
}

func SaveWebhook(db *gorm.DB, c WebhookConfig) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return core.SetSetting(db, core.KNotifyWebhook, string(data))
}

// maskPlaceholder 只读配置中秘密字段的占位符（与前端约定：回传该值表示未修改）。
const maskPlaceholder = "******"

// redactErr 从错误文本中打码秘密（SMTP 口令、含 bot token/push key 的 URL），
// 避免凭据经日志或测试通知的 API 响应泄露（SEC-12）。
func redactErr(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	for _, s := range secrets {
		if s != "" {
			msg = strings.ReplaceAll(msg, s, maskPlaceholder)
		}
	}
	return errors.New(msg)
}

// Send 向所有启用渠道推送通知（失败仅记日志，不阻塞调用方）。
func Send(db *gorm.DB, title, content string) {
	if e := GetEmail(db); e.Enabled {
		if err := sendMail(e, title, content); err != nil {
			slog.Warn("邮件通知发送失败", "err", redactErr(err, e.Pass))
		} else {
			slog.Info("邮件通知已发送", "to", strings.Join(e.To, ","))
		}
	}
	if w := GetWebhook(db); w.Enabled {
		if err := sendWebhook(w, title, content); err != nil {
			slog.Warn("Webhook 通知发送失败", "err", redactErr(err, w.URL))
		} else {
			slog.Info("Webhook 通知已发送", "type", w.Type)
		}
	}
}

func sendMail(c EmailConfig, subject, body string) error {
	addr := net.JoinHostPort(c.Host, strconv.Itoa(c.Port)) // IPv6 host 兼容
	from := c.From
	if from == "" {
		from = c.User
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "From: %s\r\n", from)
	fmt.Fprintf(&buf, "To: %s\r\n", strings.Join(c.To, ","))
	fmt.Fprintf(&buf, "Subject: =?UTF-8?B?%s?=\r\n", base64.StdEncoding.EncodeToString([]byte(subject)))
	buf.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n")
	buf.WriteString(body)

	// OBS-12：整条 SMTP 会话有界（拨号 15s + 会话统一 deadline 60s）——卡住的
	// greeting/认证/DATA 不再无限阻塞唯一告警评估循环。
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	var conn net.Conn
	var err error
	if c.SSL {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{ServerName: c.Host})
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))
	cl, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		return err
	}
	defer cl.Close()
	if !c.SSL {
		// 明文路径：服务器支持时显式升级 STARTTLS（与 smtp.SendMail 行为一致且更明确）
		if ok, _ := cl.Extension("STARTTLS"); ok {
			if err := cl.StartTLS(&tls.Config{ServerName: c.Host}); err != nil {
				return err
			}
		}
	}
	auth := smtp.PlainAuth("", c.User, c.Pass, c.Host)
	if err := cl.Auth(auth); err != nil {
		return err
	}
	if err := cl.Mail(from); err != nil {
		return err
	}
	for _, to := range c.To {
		if err := cl.Rcpt(to); err != nil {
			return err
		}
	}
	w, err := cl.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(buf.Bytes()); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return cl.Quit()
}

// sharedHTTPClient 通知外呼共享客户端（带超时；D8：避免无超时的默认客户端悬挂 goroutine）。
var sharedHTTPClient = &http.Client{Timeout: 15 * time.Second}

// sendWebhook 对外出口统一脱敏：url.Error 会回显完整 URL（含 bot token/push key），
// 必须在返回前打码，保证日志与测试通知响应不含凭据（SEC-12）。
func sendWebhook(c WebhookConfig, title, content string) error {
	return redactErr(sendWebhookRaw(c, title, content), c.URL)
}

func sendWebhookRaw(c WebhookConfig, title, content string) error {
	text := title + "\n" + content
	var payload any
	switch c.Type {
	case "dingtalk", "wecom":
		payload = map[string]any{"msgtype": "text", "text": map[string]string{"content": text}}
	case "feishu":
		payload = map[string]any{"msg_type": "text", "content": map[string]string{"text": text}}
	case "serverchan":
		data2, _ := json.Marshal(map[string]string{"title": title, "desp": content})
		req2, _ := http.NewRequest(http.MethodPost, c.URL, bytes.NewReader(data2))
		req2.Header.Set("Content-Type", "application/json")
		resp2, err2 := sharedHTTPClient.Do(req2)
		if err2 != nil {
			return err2
		}
		defer resp2.Body.Close()
		if resp2.StatusCode >= 300 {
			return fmt.Errorf("Server酱 HTTP %d", resp2.StatusCode)
		}
		return nil
	case "telegram":
		if c.URL == "" || c.ChatID == "" {
			return fmt.Errorf("Telegram 需 Bot Token 与 Chat ID")
		}
		apiURL := "https://api.telegram.org/bot" + c.URL + "/sendMessage"
		data4, _ := json.Marshal(map[string]any{"chat_id": c.ChatID, "text": text})
		resp4, err4 := sharedHTTPClient.Post(apiURL, "application/json", bytes.NewReader(data4))
		if err4 != nil {
			return err4
		}
		defer resp4.Body.Close()
		if resp4.StatusCode >= 300 {
			return fmt.Errorf("Telegram HTTP %d", resp4.StatusCode)
		}
		return nil
	case "bark":
		barkURL := strings.TrimRight(c.URL, "/") + "/" + url.PathEscape(title) + "/" + url.PathEscape(content)
		resp3, err3 := sharedHTTPClient.Get(barkURL)
		if err3 != nil {
			return err3
		}
		defer resp3.Body.Close()
		if resp3.StatusCode >= 300 {
			return fmt.Errorf("Bark HTTP %d", resp3.StatusCode)
		}
		return nil
	default:
		payload = map[string]string{"title": title, "content": text}
	}
	data, _ := json.Marshal(payload)
	resp, err := sharedHTTPClient.Post(c.URL, "application/json", bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b := make([]byte, 256)
		n, _ := resp.Body.Read(b)
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(b[:n]))
	}
	return nil
}

// ---- 路由 ----

type Module struct{ db *gorm.DB }

func New(db *gorm.DB) *Module { return &Module{db: db} }

func (m *Module) Register(api gin.IRouter) {
	g := api.Group("/notify")
	g.GET("/config", m.getConfig)
	g.POST("/email", m.saveEmail)
	g.POST("/webhook", m.saveWebhook)
	g.POST("/test", m.test)
}

func (m *Module) getConfig(c *gin.Context) {
	e := GetEmail(m.db)
	if e.Pass != "" {
		e.Pass = maskPlaceholder
	}
	w := GetWebhook(m.db)
	if w.URL != "" {
		// SEC-12：Webhook URL（Telegram bot token / Server酱 push key / Bark key 等）
		// 属于凭据，只读配置不下发原文，仅返回「已设置」掩码。
		w.URL = maskPlaceholder
	}
	core.OK(c, gin.H{"email": e, "webhook": w})
}

func (m *Module) saveEmail(c *gin.Context) {
	var req EmailConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if req.Pass == "******" { // 未修改密码则保留原值
		req.Pass = GetEmail(m.db).Pass
	}
	if err := SaveEmail(m.db, req); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, nil)
}

func (m *Module) saveWebhook(c *gin.Context) {
	var req WebhookConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	if req.URL == maskPlaceholder { // 掩码占位 = 未修改，保留已存凭据
		req.URL = GetWebhook(m.db).URL
	}
	if err := SaveWebhook(m.db, req); err != nil {
		core.Err(c, 500, err.Error())
		return
	}
	core.OK(c, nil)
}

func (m *Module) test(c *gin.Context) {
	var req struct {
		Channel string `binding:"required,oneof=email webhook"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.BindErr(c, err)
		return
	}
	title := "寒语馨面板测试通知"
	content := "这是一条测试通知，发送时间 " + time.Now().Format("2006-01-02 15:04:05")
	var err error
	if req.Channel == "email" {
		e := GetEmail(m.db)
		err = sendMail(e, title, content)
	} else {
		w := GetWebhook(m.db)
		err = sendWebhook(w, title, content)
	}
	if err != nil {
		// 错误文本可能回显完整 URL（含 token/key）或 SMTP 拒绝详情，统一打码后再返回
		if req.Channel == "email" {
			err = redactErr(err, GetEmail(m.db).Pass)
		} else {
			err = redactErr(err, GetWebhook(m.db).URL)
		}
		core.Err(c, 500, "发送失败: "+err.Error())
		return
	}
	core.OK(c, nil)
}
