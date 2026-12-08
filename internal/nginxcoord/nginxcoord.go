// Package nginxcoord Nginx 生命周期统一协调边界（CLOUD-07）。
// nginx -t / nginx -s reload 会读取全量站点配置，站点编辑（候选配置
// 校验窗口）、证书发布、日志格式升级等跨模块操作必须全局串行，避免
// reload 撞上另一操作留下的中间态。cert（证书发布后重载）与 website
// （站点生命周期）共用此锁，不再各自为政。
package nginxcoord

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"cnb.cool/hanyuxin/panel/internal/execx"
)

// lifecycleMu 全局唯一的 Nginx 生命周期锁：从「读取站点/证书状态」开始
// 覆盖到 reload 完成，而不是仅锁写文件——校验窗口内的候选配置同样被
// 保护。跨 Module 的调用方（网站编辑、证书发布、容器反代入口）都必须
// 使用它；不能阻止面板之外的配置编辑/服务操作。
var lifecycleMu sync.Mutex

// LifecycleMu 返回共享生命周期锁。已习惯 mu.Lock()/Unlock() 的调用方
// （website 包内既有代码）经此取同一把锁，调用点无需改动。
func LifecycleMu() *sync.Mutex { return &lifecycleMu }

// Reload 校验并平滑重载 Nginx（自取生命周期锁）：先 nginx -t 校验，失败
// 不执行 reload——候选配置窗口或异常配置不会打断运行中的 worker，旧配置
// 继续服务；nginx 未安装/未运行时返回错误（调用方按部署阶段决定是否告警）。
// 注意：已持有 LifecycleMu 的调用方不得调用本函数（会自死锁），应直接
// 执行 nginx -s reload。
func Reload() (string, error) {
	lifecycleMu.Lock()
	defer lifecycleMu.Unlock()
	if out, code, err := execx.Run("nginxcoord", 30*time.Second, "nginx", "-t"); err != nil {
		return out, fmt.Errorf("nginx -t 校验失败(exit %d)，不执行 reload: %s", code, strings.TrimSpace(out))
	}
	out, code, err := execx.Run("nginxcoord", 30*time.Second, "nginx", "-s", "reload")
	if err != nil {
		return out, fmt.Errorf("reload 失败(exit %d): %s", code, strings.TrimSpace(out))
	}
	return "", nil
}