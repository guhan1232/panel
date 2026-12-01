// Java 环境联动入口：供 MC 开服等模块确保指定大版本的 JDK 就绪。
package rtm

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

// EnsureJava 确保已安装指定大版本（8/11/17/21...）的 OpenJDK，返回 java 可执行文件路径。
// 优先复用「运行时管理」已装实例；未安装时经清华 Temurin 源（无对应版本回退华为云源）
// 下载该大版本最新构建。安装链路与软件商店完全一致（目录/软链/入库）。
func EnsureJava(db *gorm.DB, dataDir string, major int) (string, error) {
	if major <= 0 {
		return "", fmt.Errorf("Java 大版本非法")
	}
	m := New(db, dataDir)
	// 已装实例复用
	var inst RuntimeInst
	err := db.Where("lang = ? AND version LIKE ?", "openjdk", strconv.Itoa(major)+".%").
		Order("is_default DESC, created_at DESC").First(&inst).Error
	if err == nil {
		if p := javaBinaryInDir(inst.Dir); p != "" {
			return p, nil
		}
	}
	// 版本清单：清华 → 华为回退
	vendor := vendorArchOf("openjdk", goruntime.GOARCH)
	vers, lerr := listOpenJDK("tuna-adoptium", goruntime.GOARCH, vendor)
	if lerr != nil || listOpenJDKMissing(vers, major) {
		if hv, herr := listOpenJDK("huawei-openjdk", goruntime.GOARCH, vendor); herr == nil && len(hv) > 0 {
			vers = hv
		}
	}
	for _, v := range vers {
		if !strings.HasPrefix(v.Version, strconv.Itoa(major)+".") {
			continue
		}
		source := "tuna-adoptium"
		slog.Info("MC 联动安装 OpenJDK", "version", v.Version, "source", source)
		if _, err := m.installRuntime("openjdk", v.Version, source); err != nil {
			// 清华源该版本安装失败则经华为源重试一次
			slog.Warn("OpenJDK 清华源安装失败，回退华为云源", "version", v.Version, "err", err)
			if _, err2 := m.installRuntime("openjdk", v.Version, "huawei-openjdk"); err2 != nil {
				continue
			}
		}
		var fresh RuntimeInst
		if err := db.Where("lang = ? AND version = ?", "openjdk", v.Version).First(&fresh).Error; err == nil {
			if p := javaBinaryInDir(fresh.Dir); p != "" {
				return p, nil
			}
		}
		if _, err := os.Stat("/usr/local/bin/java"); err == nil {
			return "/usr/local/bin/java", nil
		}
	}
	return "", fmt.Errorf("OpenJDK %d 无可用构建", major)
}

// listOpenJDKMissing 判断清单中是否存在目标大版本。
func listOpenJDKMissing(vers []runtimeVersion, major int) bool {
	prefix := strconv.Itoa(major) + "."
	for _, v := range vers {
		if strings.HasPrefix(v.Version, prefix) {
			return false
		}
	}
	return true
}

// javaBinaryInDir 在安装目录定位 bin/java（兼容 tar 顶层目录与平铺布局）。
func javaBinaryInDir(dir string) string {
	direct := filepath.Join(dir, "bin", "java")
	if _, err := os.Stat(direct); err == nil {
		return direct
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() {
			p := filepath.Join(dir, e.Name(), "bin", "java")
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return ""
}
