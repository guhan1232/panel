// captcha.go —— 登录图形验证码（仅 web 端登录强制；APP 走 client=app 免验证码，保持已发布客户端兼容）。
//
// 服务端生成 4 位随机码渲染为 SVG（随机字号/字体/颜色/旋转 + 干扰曲线与噪点），
// 内存存储：5 分钟过期、单次有效（无论对错，校验即消费）；need_2fa 路径回存一次
// 以供二次提交复用。比对恒定时间、不区分大小写。
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"cnb.cool/hanyuxin/panel/internal/core"
)

const (
	captchaTTL     = 5 * time.Minute
	captchaLen     = 4
	captchaCharset = "23456789abcdefghjkmnpqrstuvwxyz" // 去掉易混淆的 0/o/1/l/i
)

type captchaEntry struct {
	code      string
	expiresAt time.Time
}

type captchaStore struct {
	mu   sync.Mutex
	m    map[string]captchaEntry
	once sync.Once
}

func newCaptchaStore() *captchaStore {
	return &captchaStore{m: map[string]captchaEntry{}}
}

// startJanitor 过期清扫（幂等，Register 时调用）。
func (s *Service) captchaStartJanitor() {
	s.captcha.once.Do(func() {
		go func() {
			t := time.NewTicker(time.Minute)
			defer t.Stop()
			for range t.C {
				s.captcha.sweep()
			}
		}()
	})
}

func (q *captchaStore) sweep() {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := time.Now()
	for k, e := range q.m {
		if now.After(e.expiresAt) {
			delete(q.m, k)
		}
	}
}

// captchaRandInt [0,n) 随机数（与登录模块其余随机源一致用 crypto/rand）。
func captchaRandInt(n int) int {
	if n <= 1 {
		return 0
	}
	var b [1]byte
	_, _ = rand.Read(b[:])
	return int(b[0]) % n
}

func (q *captchaStore) issue() (string, string) {
	chars := make([]byte, captchaLen)
	for i := range chars {
		chars[i] = captchaCharset[captchaRandInt(len(captchaCharset))]
	}
	id := randomToken(16)
	q.mu.Lock()
	q.m[id] = captchaEntry{code: string(chars), expiresAt: time.Now().Add(captchaTTL)}
	q.mu.Unlock()
	return id, captchaSVG(string(chars))
}

// verify 校验并消费验证码：无论对错立即删除（单次有效），比对恒定时间、不区分大小写。
func (q *captchaStore) verify(id, code string) bool {
	code = strings.ToLower(strings.TrimSpace(code))
	if id == "" || code == "" {
		return false
	}
	q.mu.Lock()
	entry, ok := q.m[id]
	delete(q.m, id)
	q.mu.Unlock()
	if !ok || time.Now().After(entry.expiresAt) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(entry.code), []byte(code)) == 1
}

// restore need_2fa 场景：首次提交已消费验证码但因缺 2FA 码未完成登录，回存以复用一次。
func (q *captchaStore) restore(id, code string) {
	code = strings.ToLower(strings.TrimSpace(code))
	if id == "" || code == "" {
		return
	}
	q.mu.Lock()
	q.m[id] = captchaEntry{code: code, expiresAt: time.Now().Add(captchaTTL)}
	q.mu.Unlock()
}

var (
	captchaBg    = []string{"#f8fafc", "#f1f5f9", "#eff6ff", "#f0fdf4", "#fefce8"}
	captchaInk   = []string{"#1f2937", "#334155", "#4338ca", "#7c2d12", "#065f46", "#5b21b6", "#7f1d1d", "#0e7490"}
	captchaNoise = []string{"#94a3b8", "#a5b4fc", "#fca5a5", "#86efac", "#fcd34d"}
	captchaFont  = []string{"sans-serif", "serif", "monospace"}
)

// captchaSVG 渲染验证码 SVG：字符随机字号/字体/颜色/旋转，叠加干扰曲线与噪点。
func captchaSVG(code string) string {
	const width, height = 128, 40
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">`, width, height, width, height)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" rx="4" fill="%s"/>`, width, height, captchaBg[captchaRandInt(len(captchaBg))])
	for i := 0; i < 3; i++ {
		fmt.Fprintf(&b, `<path d="M 0 %d Q %d %d %d %d" fill="none" stroke="%s" stroke-width="%d" opacity="%.2f"/>`,
			6+captchaRandInt(height-12),
			width/2+captchaRandInt(21)-10,
			captchaRandInt(height),
			width,
			6+captchaRandInt(height-12),
			captchaNoise[captchaRandInt(len(captchaNoise))],
			1+captchaRandInt(2),
			0.45+0.15*float64(captchaRandInt(3)))
	}
	for i := 0; i < 42; i++ {
		fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="%d" fill="%s" opacity="0.5"/>`,
			captchaRandInt(width), captchaRandInt(height), 1+captchaRandInt(2),
			captchaNoise[captchaRandInt(len(captchaNoise))])
	}
	charW := width / captchaLen
	for i, ch := range code {
		fs := 20 + captchaRandInt(7)
		cx := charW*i + charW/2 + captchaRandInt(13) - 6
		y := height/2 + fs*3/10 + captchaRandInt(7) - 3
		fmt.Fprintf(&b, `<text x="%d" y="%d" transform="rotate(%d %d %d)" fill="%s" font-family="%s" font-size="%d" font-weight="700" text-anchor="middle">%c</text>`,
			cx, y, captchaRandInt(61)-30, cx, y,
			captchaInk[captchaRandInt(len(captchaInk))],
			captchaFont[captchaRandInt(len(captchaFont))],
			fs, ch)
	}
	b.WriteString(`</svg>`)
	return b.String()
}

// captchaHTTP GET /auth/captcha：发一张新验证码（匿名，安全入口之后）。
func (s *Service) captchaHTTP(c *gin.Context) {
	id, svg := s.captcha.issue()
	core.OK(c, gin.H{"id": id, "svg": svg})
}
