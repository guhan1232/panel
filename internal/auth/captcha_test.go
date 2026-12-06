package auth

import (
	"strings"
	"testing"
	"time"
)

// 图形验证码：单次有效、不区分大小写、过期失效、need_2fa 回存复用。
func TestCaptchaVerify(t *testing.T) {
	q := newCaptchaStore()

	id, svg := q.issue()
	if id == "" || !strings.HasPrefix(svg, "<svg") || !strings.HasSuffix(svg, "</svg>") {
		t.Fatalf("issue 返回异常：id=%q", id)
	}
	q.mu.Lock()
	code := q.m[id].code
	q.mu.Unlock()
	if len(code) != captchaLen {
		t.Fatalf("验证码长度应为 %d，实际 %d", captchaLen, len(code))
	}
	for _, ch := range code {
		if !strings.ContainsRune(captchaCharset, ch) {
			t.Fatalf("验证码字符 %c 不在字符集内", ch)
		}
		if !strings.ContainsRune(svg, ch) {
			t.Fatalf("SVG 未渲染字符 %c", ch)
		}
	}

	if !q.verify(id, code) {
		t.Fatal("正确验证码应通过")
	}
	if q.verify(id, code) {
		t.Fatal("验证码应单次有效，二次校验需失败")
	}

	// 错误验证码同样被消费（防同一 ID 反复爆破）
	id2, _ := q.issue()
	if q.verify(id2, "zzzz") {
		t.Fatal("错误验证码不应通过")
	}
	if q.verify(id2, "zzzz") {
		t.Fatal("错误验证码校验后应被消费")
	}

	// 不区分大小写
	id3, _ := q.issue()
	q.mu.Lock()
	code3 := q.m[id3].code
	q.mu.Unlock()
	if !q.verify(id3, strings.ToUpper(code3)) {
		t.Fatal("验证码应不区分大小写")
	}

	// 过期失效
	id4, _ := q.issue()
	q.mu.Lock()
	e := q.m[id4]
	e.expiresAt = time.Now().Add(-time.Minute)
	q.m[id4] = e
	q.mu.Unlock()
	q.mu.Lock()
	code4 := q.m[id4].code
	q.mu.Unlock()
	if q.verify(id4, code4) {
		t.Fatal("过期验证码不应通过")
	}

	// need_2fa 回存：消费后 restore 可再通过一次
	id5, _ := q.issue()
	q.mu.Lock()
	code5 := q.m[id5].code
	q.mu.Unlock()
	if !q.verify(id5, code5) {
		t.Fatal("回存前校验应通过")
	}
	q.restore(id5, code5)
	if !q.verify(id5, code5) {
		t.Fatal("回存后应再次通过")
	}
	if q.verify(id5, code5) {
		t.Fatal("回存仅一次，第三次校验应失败")
	}
}
