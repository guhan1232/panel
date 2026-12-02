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

// StoreJavaRoot 软件商店「Java 运行环境」脚本（java-env.sh）的安装根目录，
// 目录布局 jdk-<大版本>；该链路不写运行时库，MC 联动按此约定直接复用。
const StoreJavaRoot = "/opt/java"

// StoreJavaDir 软件商店脚本安装的 JDK 目录（/opt/java/jdk-<major>）。
func StoreJavaDir(major int) string {
	return fmt.Sprintf("%s/jdk-%d", StoreJavaRoot, major)
}

// EnsureJava 确保已安装指定大版本（8/11/17/21...）的 OpenJDK，返回 java 可执行文件路径。
// 优先复用软件商店脚本安装（/opt/java/jdk-<major>）与「运行时管理」已装实例；
// 未安装时经清华 Temurin 源（无对应版本回退华为云源）下载该大版本最新构建。
// 安装链路与软件商店完全一致（目录/软链/入库）。
func EnsureJava(db *gorm.DB, dataDir string, major int) (string, error) {
	if major <= 0 {
		return "", fmt.Errorf("Java 大版本非法")
	}
	// 软件商店脚本安装的 Java 不入运行时库，按目录约定直接复用
	if p := javaBinaryInDir(StoreJavaDir(major)); p != "" {
		return p, nil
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
	listSrc := "tuna-adoptium"
	if lerr != nil || listOpenJDKMissing(vers, major) {
		if hv, herr := listOpenJDK("huawei-openjdk", goruntime.GOARCH, vendor); herr == nil && len(hv) > 0 {
			vers = hv
			listSrc = "huawei-openjdk"
		}
	}
	for _, v := range vers {
		if !strings.HasPrefix(v.Version, strconv.Itoa(major)+".") {
			continue
		}
		slog.Info("MC 联动安装 OpenJDK", "version", v.Version, "source", listSrc)
		ver := v.Version
		if _, err := m.installRuntime("openjdk", ver, listSrc); err != nil {
			// 华为云构建版本体系与清华不同（目录无 "+"），不能复用清华版本号重试；
			// 改取华为云清单中该大版本最新构建重试一次
			if listSrc != "tuna-adoptium" {
				continue
			}
			slog.Warn("OpenJDK 清华源安装失败，回退华为云源", "version", ver, "err", err)
			alt := latestHuaweiJDK(major, vendor)
			if alt == "" {
				continue
			}
			if _, err2 := m.installRuntime("openjdk", alt, "huawei-openjdk"); err2 != nil {
				continue
			}
			ver = alt
		}
		var fresh RuntimeInst
		if err := db.Where("lang = ? AND version = ?", "openjdk", ver).First(&fresh).Error; err == nil {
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

// latestHuaweiJDK 华为云清单中该大版本的最新构建（无则空串）。
func latestHuaweiJDK(major int, vendor string) string {
	hv, err := listOpenJDK("huawei-openjdk", goruntime.GOARCH, vendor)
	if err != nil {
		return ""
	}
	best := ""
	for _, v := range hv {
		if !strings.HasPrefix(v.Version, strconv.Itoa(major)+".") {
			continue
		}
		if best == "" || versionNumsGreater(v.Version, best) {
			best = v.Version
		}
	}
	return best
}

// versionNumsGreater 按前三段版本号数值比较 a 是否大于 b。
func versionNumsGreater(a, b string) bool {
	av, bv := versionNums(a), versionNums(b)
	for k := 0; k < 3; k++ {
		if av[k] != bv[k] {
			return av[k] > bv[k]
		}
	}
	return false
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
