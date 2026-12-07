package paidcert

import (
	"encoding/hex"
	"strings"
	"testing"
)

func testKey(t *testing.T) []byte {
	t.Helper()
	key, err := hex.DecodeString(testInviteKeyHex)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func otherKey(t *testing.T) []byte {
	t.Helper()
	key, err := hex.DecodeString("ff0102ff0102ff0102ff0102ff0102ff0102ff0102ff0102ff0102ff0102ff01")
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// TestGenerateDecodeRoundTrip 编解码往返 + 窗口解析（7 天 / 0 永久）。
func TestGenerateDecodeRoundTrip(t *testing.T) {
	key := testKey(t)
	for _, days := range []int{7, 0, 1, 255} {
		code, err := generateCode(key, days)
		if err != nil {
			t.Fatalf("generateCode(%d): %v", days, err)
		}
		if len(code) != inviteCodeLen {
			t.Fatalf("code len = %d, want %d", len(code), inviteCodeLen)
		}
		got, err := decodeCode(key, code)
		if err != nil || got != days {
			t.Fatalf("decodeCode(%d) = (%d, %v)", days, got, err)
		}
	}
}

// TestCodeUniqueRandom 两次生成的码必须不同（12 字节随机 ID）。
func TestCodeUniqueRandom(t *testing.T) {
	key := testKey(t)
	a, _ := generateCode(key, 7)
	b, _ := generateCode(key, 7)
	if a == b {
		t.Fatal("two generated codes are identical")
	}
}

// TestDecodeTampered 任意一位被篡改（含签名区 / 载荷区）都必须拒绝。
func TestDecodeTampered(t *testing.T) {
	key := testKey(t)
	code, _ := generateCode(key, 7)
	mutate := func(pos int, to byte) string {
		b := []byte(code)
		// 原位恰好已是目标字符（随机 ID/签名命中，概率 1/32）时换一个不同的合法字符，
		// 保证确实发生篡改；否则"篡改"等于原码，验签通过属正常行为（曾致 CI 概率性红灯）。
		if b[pos] == to {
			if to == 'B' {
				to = 'C'
			} else {
				to = 'B'
			}
		}
		b[pos] = to
		return string(b)
	}
	for _, tc := range []struct{ name, mutated string }{
		{"payload-first-char", mutate(0, 'B')},   // 版本字节区
		{"payload-days-char", mutate(8, 'B')},    // 天数 / 随机区
		{"signature-first-char", mutate(30, 'B')}, // 签名区
		{"signature-last-char", mutate(47, 'B')},  // 签名区末位
	} {
		if _, err := decodeCode(key, tc.mutated); err == nil {
			t.Fatalf("%s should be rejected", tc.name)
		}
	}
}

// TestDecodeWrongKey 他钥生成的码必须拒绝。
func TestDecodeWrongKey(t *testing.T) {
	wrong, _ := generateCode(otherKey(t), 7)
	if _, err := decodeCode(testKey(t), wrong); err == nil {
		t.Fatal("code signed by another key should be rejected")
	}
}

// TestDecodeRejectClasses 从语法本身推导的全部拒绝类：长度 / 字符集 / 版本。
func TestDecodeRejectClasses(t *testing.T) {
	key := testKey(t)
	cases := []struct {
		code string
		want string
	}{
		{strings.Repeat("A", inviteCodeLen-1), "格式不正确"},  // 47 位：缺一位
		{strings.Repeat("A", inviteCodeLen+1), "格式不正确"},  // 49 位：多一位
		{strings.Repeat("0", inviteCodeLen), "字符无效"},      // base32 无数字 0
		{strings.Repeat("8", inviteCodeLen), "字符无效"},      // base32 无数字 8
		{strings.Repeat("A", 44), "格式不正确"},                // 旧 16 位码长度也不接受（44 同样无效）
	}
	for _, tc := range cases {
		if _, err := decodeCode(key, tc.code); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("decode %d chars: err=%v, want contains %q", len(tc.code), err, tc.want)
		}
	}
}

// TestFormatGroups 48 字符展示为 12 组，历史 16 字符码展示为 4 组；归一化可还原。
func TestFormatGroups(t *testing.T) {
	key := testKey(t)
	code, _ := generateCode(key, 7)
	formatted := formatInviteCode(code)
	if groups := strings.Count(formatted, "-"); groups != 11 {
		t.Fatalf("groups = %d, want 11", groups)
	}
	if back := normalizeInviteCode(formatted); back != code {
		t.Fatalf("normalize(format(code)) mismatch: %q vs %q", back, code)
	}
	// 历史码兼容展示
	if old := formatInviteCode("ABCD1234EFGH5678"); old != "ABCD-1234-EFGH-5678" {
		t.Fatalf("legacy format: %q", old)
	}
}

// TestGenerateRejects 密钥长度与窗口天数边界。
func TestGenerateRejects(t *testing.T) {
	key := testKey(t)
	if _, err := generateCode(key[:16], 7); err == nil {
		t.Fatal("short key should be rejected")
	}
	if _, err := generateCode(key, 256); err == nil {
		t.Fatal("valid_days > 255 should be rejected")
	}
	if _, err := generateCode(key, -1); err == nil {
		t.Fatal("negative valid_days should be rejected")
	}
}