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

// IsRunning systemd 探测 nginx 服务是否在运行。返回 (running, known)：
//   - known=false：systemctl 本身执行失败（容器/非 systemd 环境、超时），
//     状态未知——调用方必须维持原行为（真实执行 reload，失败按原错误处理），
//     不得据此跳过 reload；
//   - known=true 且 running=false：服务明确 inactive/未注册——nginx -s reload
//     必败；Debian 打包的 nginx 还有个怪癖：nginx -t 会顺手创建空的
//     /run/nginx.pid，随后 -s reload 报难懂的 invalid PID number ""。
//     2026-12-09 现场：证书续期让位后 nginx 停摆，每次站点操作 -t+reload
//     双双失败触发"补偿失败需人工核验"，根因即此。
//
// CLOUD-05 口径：is-active 活跃时退出码 0 且无 stdout，必须按退出码判断
// （exit 0 → active；exit 3 → inactive）。execx.Run 的约定：进程存在且退出
// 非零 → err=ExitError 且 code=退出码；命令不存在/超时 → err≠nil 且 code=0。
func IsRunning() (running, known bool) {
	_, code, err := execx.Run("nginxcoord", 10*time.Second, "systemctl", "is-active", "nginx")
	if err != nil && code == 0 {
		// systemctl 不可用或执行失败（非退出码路径）：环境非 systemd，状态未知
		return false, false
	}
	return code == 0, true
}

// Reload 校验并平滑重载 Nginx（自取生命周期锁）：先探测服务状态——明确
// 未运行时不执行 reload，返回明确错误（调用方如需恢复服务应自行启动；
// 启动即加载磁盘配置，等效 reload）；再 nginx -t 校验，失败不执行
// reload——候选配置窗口或异常配置不会打断运行中的 worker，旧配置继续
// 服务；nginx 未安装/状态未知时按原行为执行 reload（失败按原错误处理）。
// 注意：已持有 LifecycleMu 的调用方不得调用本函数（会自死锁），应直接
// 执行 nginx -s reload。
func Reload() (string, error) {
	lifecycleMu.Lock()
	defer lifecycleMu.Unlock()
	if running, known := IsRunning(); known && !running {
		return "", fmt.Errorf("nginx 未运行，跳过 reload（配置在 nginx 启动后生效）")
	}
	if out, code, err := execx.Run("nginxcoord", 30*time.Second, "nginx", "-t"); err != nil {
		return out, fmt.Errorf("nginx -t 校验失败(exit %d)，不执行 reload: %s", code, strings.TrimSpace(out))
	}
	out, code, err := execx.Run("nginxcoord", 30*time.Second, "nginx", "-s", "reload")
	if err != nil {
		return out, fmt.Errorf("reload 失败(exit %d): %s", code, strings.TrimSpace(out))
	}
	return "", nil
}