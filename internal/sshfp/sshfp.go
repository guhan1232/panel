// Package sshfp SSH 主机密钥指纹 TOFU（Trust On First Use）存储与校验（B3）。
// 首次连接记录指纹，之后不一致即拒绝——防止中间人冒充主机窃取口令/私钥。
// 存储于面板 SQLite（表 ssh_host_fps），按 host:port 维度；主机重装后可在
// SSH 主机管理或节点接入页重置指纹。
package sshfp

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"time"

	"golang.org/x/crypto/ssh"
	"gorm.io/gorm"
)

// HostFP 主机密钥指纹记录。
type HostFP struct {
	HostPort    string    `gorm:"primaryKey;size:255" json:"host_port"`
	Fingerprint string    `gorm:"size:64" json:"fingerprint"`
	FirstSeen   time.Time `json:"first_seen"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (HostFP) TableName() string { return "ssh_host_fps" }

// EnsureTable 自动迁移（各接入点首次使用时调用）。
func EnsureTable(db *gorm.DB) {
	_ = db.AutoMigrate(&HostFP{})
}

// keyOf 归一化 host:port（缺省端口 22）。
func keyOf(host string, port int) string {
	if port <= 0 {
		port = 22
	}
	return fmt.Sprintf("%s:%d", host, port)
}

// fingerprint 计算 hostkey 公钥的 SHA-256 指纹（hex）。
func fingerprint(pubKey []byte) string {
	sum := sha256.Sum256(pubKey)
	return hex.EncodeToString(sum[:])
}

// Callback 返回带 TOFU 校验的 HostKeyCallback（SEC-06：错误 fail-closed）：
//   - 无记录（且仅 RecordNotFound）：记录当前指纹并放行（首次信任）；
//   - 有记录且一致：放行；
//   - 有记录但不一致：拒绝（错误含两侧指纹，提示可能存在中间人或主机重装）；
//   - 查询的其他错误（缺表/数据库故障）与首次写入失败：一律拒绝连接——
//     TOFU 失去保护比拒绝连接更危险，不能把「查不到」当「首次」。
//
// db 为 nil 时退化为仅日志记录的宽松模式（桌面端等无库场景），不中断连接。
func Callback(db *gorm.DB, host string, port int) ssh.HostKeyCallback {
	key := keyOf(host, port)
	return func(hostname string, remote net.Addr, pub ssh.PublicKey) error {
		fp := fingerprint(pub.Marshal())
		if db == nil {
			slog.Info("SSH 主机指纹（未持久化）", "host", key, "sha256", fp)
			return nil
		}
		var rec HostFP
		err := db.Where("host_port = ?", key).First(&rec).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("SSH 指纹查询失败（%v），已拒绝连接：无法确认主机身份，请检查数据库后重试", err)
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// 首次连接：TOFU 记录并放行；写入失败（含并发首次信任的唯一键冲突）按已存记录重读比对
			rec = HostFP{HostPort: key, Fingerprint: fp, FirstSeen: time.Now(), UpdatedAt: time.Now()}
			if cerr := db.Create(&rec).Error; cerr != nil {
				var existing HostFP
				if qerr := db.Where("host_port = ?", key).First(&existing).Error; qerr != nil {
					return fmt.Errorf("SSH 指纹记录失败（%v），已拒绝连接：无法完成首次信任", cerr)
				}
				if subtle.ConstantTimeCompare([]byte(fp), []byte(existing.Fingerprint)) != 1 {
					return fmt.Errorf(
						"SSH 主机密钥变更：%s 此前指纹 %s，本次 %s。"+
							"若主机确已重装/换钥，请在 SSH 主机管理中重置该主机指纹后重连；否则可能存在中间人攻击，请勿继续",
						key, shortFp(existing.Fingerprint), shortFp(fp))
				}
				slog.Warn("SSH 指纹并发写入冲突，已按已存记录比对放行", "host", key, "sha256", fp)
				return nil
			}
			slog.Info("SSH 主机指纹已记录（首次连接）", "host", key, "sha256", fp)
			return nil
		}
		if subtle.ConstantTimeCompare([]byte(fp), []byte(rec.Fingerprint)) == 1 {
			return nil
		}
		return fmt.Errorf(
			"SSH 主机密钥变更：%s 此前指纹 %s，本次 %s。"+
				"若主机确已重装/换钥，请在 SSH 主机管理中重置该主机指纹后重连；否则可能存在中间人攻击，请勿继续",
			key, shortFp(rec.Fingerprint), shortFp(fp))
	}
}

// Reset 清除某主机的记录指纹（主机重装后重新信任）。
func Reset(db *gorm.DB, host string, port int) error {
	return db.Where("host_port = ?", keyOf(host, port)).Delete(&HostFP{}).Error
}

// Get 查询当前记录的指纹（无记录返回空串）。
func Get(db *gorm.DB, host string, port int) string {
	var rec HostFP
	if db.Where("host_port = ?", keyOf(host, port)).First(&rec).Error != nil {
		return ""
	}
	return rec.Fingerprint
}

// shortFp 指纹展示截断（前 16 位）。
func shortFp(fp string) string {
	if len(fp) > 16 {
		return fp[:16] + "…"
	}
	return fp
}
