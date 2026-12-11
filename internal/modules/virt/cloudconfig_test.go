// cloudconfig_test.go —— SSH 公钥校验与 cloud-config 生成：
// 公钥行会原样写进 cloud-config YAML（KVM 种子盘 / Incus user.user-data），白名单
// 校验是防 YAML 注入的唯一防线；生成结构错了 cloud-init 静默不生效，必须锁死。
package virt

import (
	"strings"
	"testing"
)

func TestNormalizeSSHKeys(t *testing.T) {
	legal := []string{
		"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGJqBqG+fk8iHhCcqzX0vPZz8m2A user@host",
		"ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABgQ= root@server",
		"ecdsa-sha2-nistp256AAAAE2VjZHNhLXNoYTItbmlzdHAyNTY=",
	}
	// 单个合法
	got, err := normalizeSSHKeys(legal[0])
	if err != nil || len(got) != 1 || got[0] != legal[0] {
		t.Fatalf("合法公钥被拒: %v %v", got, err)
	}
	// 多行 + 空行跳过
	multi := legal[0] + "\n\n" + legal[1] + "\n"
	got, err = normalizeSSHKeys(multi)
	if err != nil || len(got) != 2 || got[1] != legal[1] {
		t.Fatalf("多行解析不符: %v %v", got, err)
	}
	// 全空白 → 空
	if got, err = normalizeSSHKeys("  \n\t\n"); err != nil || len(got) != 0 {
		t.Fatalf("空白输入应为空: %v %v", got, err)
	}

	// 非法类：坏格式 / YAML 注入 / 裸注入尝试
	illegal := map[string]string{
		"任意文本":          "hello world this is not a key",
		"无类型":            "AAAAC3NzaC1lZDI1NTE5AAAAIxxx",
		"YAML 键注入":      "ssh-ed25519 AAAA foo: bar",
		"YAML 列表注入":     "ssh-ed25519 AAAAx - [1,2]",
		"注释符注入":         "ssh-ed25519 AAAA # comment",
		"花括号注入":         "ssh-ed25519 AAAA {a: 1}",
		"引号注入":          "ssh-ed25519 AAAA \"quoted\"",
		"base64 非法字符":   "ssh-ed25519 AAA<A",
		"类型后无 base64":   "ssh-ed25519",
		"sk 密钥缺 base64": "sk-ssh-ed25519@openssh.com ",
	}
	for name, line := range illegal {
		if _, err := normalizeSSHKeys(line); err == nil {
			t.Fatalf("%s 未被拒绝: %s", name, line)
		}
	}
	// 错误信息带行号（多行时定位到具体行）
	if _, err := normalizeSSHKeys(legal[0] + "\nbad line\n"); err == nil || !strings.Contains(err.Error(), "2") {
		t.Fatalf("错误信息应包含行号 2: %v", err)
	}
}

func TestCloudConfigKVM(t *testing.T) {
	out := cloudConfig("web1", "debian", "p@ss:word", "ssh-ed25519 AAAA1 a@b")
	// KVM：账号密码注入 + 公钥；密码含 YAML 特殊字符（冒号）必须被引号保护
	for _, want := range []string{
		"#cloud-config\nhostname: web1\n",
		"  - name: debian\n",
		`plain_text_passwd: "p@ss:word"`,
		"ssh_pwauth: true\n",
		"ssh_authorized_keys:\n  - ssh-ed25519 AAAA1 a@b\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("缺 %q，输出:\n%s", want, out)
		}
	}
}

func TestCloudConfigIncusOnlyKeys(t *testing.T) {
	// Incus：user/password 为空 → 不写 users 段（公钥注入镜像默认账号 debian/ubuntu）
	out := cloudConfig("c1", "", "", "ssh-ed25519 AAAA2 b@c")
	if strings.Contains(out, "users:") || strings.Contains(out, "plain_text_passwd") || strings.Contains(out, "ssh_pwauth") {
		t.Fatalf("无账号时不应注入 users/密码段:\n%s", out)
	}
	if !strings.Contains(out, "hostname: c1\n") || !strings.Contains(out, "ssh_authorized_keys:\n  - ssh-ed25519 AAAA2 b@c\n") {
		t.Fatalf("公钥结构缺失:\n%s", out)
	}
}

func TestCloudConfigNoKeys(t *testing.T) {
	// 无公钥：不产生空 ssh_authorized_keys 段（旧格式回归）
	out := cloudConfig("web1", "debian", "pw", "")
	if strings.Contains(out, "ssh_authorized_keys") {
		t.Fatalf("无公钥时不应出现 ssh_authorized_keys:\n%s", out)
	}
	if !strings.Contains(out, "plain_text_passwd: \"pw\"") {
		t.Fatalf("密码段缺失:\n%s", out)
	}
}