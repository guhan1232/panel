// images_test.go —— 内置云镜像清单合法性：
// 源区分（官方 + 国内镜像站）是用户可直接点选下载的入口，URL 域名与收录 ID 错了会直接 404，
// 用域名单锁死，防止手滑写错镜像站路径（收录情况 2026-12-12 实测：Debian→中科大、
// Ubuntu→清华+中科大、Rocky→中科大+阿里、Alma→仅官方）。
package virt

import (
	"net/url"
	"strings"
	"testing"
)

func TestBuiltinCloudImagesValid(t *testing.T) {
	if len(builtinCloudImages) == 0 {
		t.Fatal("内置云镜像清单为空")
	}
	names := map[string]bool{}
	for _, img := range builtinCloudImages {
		if img.Name == "" || img.URL == "" {
			t.Fatalf("%s: 官方 URL 不能为空", img.Name)
		}
		if names[img.Name] {
			t.Fatalf("镜像名重复: %s", img.Name)
		}
		names[img.Name] = true
		u, err := url.Parse(img.URL)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			t.Fatalf("%s: 官方 URL 非法: %s", img.Name, img.URL)
		}
		if strings.Contains(img.URL, "tuna.tsinghua") || strings.Contains(img.URL, "ustc.edu.cn") || strings.Contains(img.URL, "aliyun.com") {
			t.Fatalf("%s: 官方 URL 不应是镜像站地址", img.Name)
		}
		seen := map[string]bool{}
		for _, m := range img.Mirrors {
			if seen[m.ID] {
				t.Fatalf("%s: 镜像源 ID 重复: %s", img.Name, m.ID)
			}
			seen[m.ID] = true
			if m.Name == "" || m.URL == "" {
				t.Fatalf("%s: 镜像源 %s 缺名称或 URL", img.Name, m.ID)
			}
			mu, err := url.Parse(m.URL)
			if err != nil || mu.Scheme != "https" || mu.Host == "" {
				t.Fatalf("%s: 镜像源 URL 非法: %s", img.Name, m.URL)
			}
			switch m.ID {
			case "tuna":
				if !strings.HasSuffix(mu.Host, "tuna.tsinghua.edu.cn") {
					t.Fatalf("%s: tuna 源域名不符: %s", img.Name, mu.Host)
				}
			case "ustc":
				if !strings.HasSuffix(mu.Host, "ustc.edu.cn") {
					t.Fatalf("%s: ustc 源域名不符: %s", img.Name, mu.Host)
				}
			case "aliyun":
				if !strings.HasSuffix(mu.Host, "aliyun.com") {
					t.Fatalf("%s: aliyun 源域名不符: %s", img.Name, mu.Host)
				}
			default:
				t.Fatalf("%s: 未知的镜像源 ID: %s", img.Name, m.ID)
			}
		}
	}
}

func TestBuiltinCloudImagesDeepCopy(t *testing.T) {
	out := BuiltinCloudImages()
	if len(out) != len(builtinCloudImages) {
		t.Fatalf("副本数量不一致: %d != %d", len(out), len(builtinCloudImages))
	}
	// 改副本不得影响清单本体（handler 每次响应都走这里）
	for i := range out {
		out[i].URL = "https://example.com/changed"
		if len(out[i].Mirrors) > 0 {
			out[i].Mirrors[0].URL = "https://example.com/changed"
		}
	}
	for _, img := range builtinCloudImages {
		if img.URL == "https://example.com/changed" {
			t.Fatalf("清单本体被副本修改: %s", img.Name)
		}
		for _, m := range img.Mirrors {
			if m.URL == "https://example.com/changed" {
				t.Fatalf("清单本体镜像源被副本修改: %s", img.Name)
			}
		}
	}
}
