package main

// 本地生成全部 compose 模板 YAML 并落盘（供 go-yaml 逐个校验，防 ports 引号等坑复发）
import (
	"fmt"
	"os"
	"path/filepath"

	"cnb.cool/hanyuxin/panel/internal/modules/appstore"
)

func main() {
	out := os.Args[1]
	_ = os.MkdirAll(out, 0o755)
	p := map[string]string{
		"port": "8080", "web_port": "3000", "amqp_port": "5672", "mgmt_port": "15672",
		"root_pass": "Xtest@2026", "postgres_pass": "Xtest@2026", "redis_pass": "Xtest@2026",
		"password": "", "memory": "64", "user": "admin", "pass": "Xtest@2026",
		"wp_user": "admin", "wp_pass": "Xtest@2026", "db_pass": "Xtest@2026",
		"admin_user": "admin", "admin_pass": "Xtest@2026", "admin_mail": "a@b.c",
		"admin_email": "a@b.c", "session_secret": "s3cr3t", "jwt_secret": "jwts3cr3t",
		"db_root_pass": "Xtest@2026", "interval": "300", "pma_host": "127.0.0.1",
		"__name": "gtest",
	}
	n := 0
	for _, t := range appstore.AllTemplates() {
		if t.Gen == nil {
			continue
		}
		c, err := t.Gen(p)
		if err != nil {
			fmt.Println("GEN-ERR", t.Key, err)
			continue
		}
		_ = os.WriteFile(filepath.Join(out, t.Key+".yml"), []byte(c), 0o644)
		n++
	}
	fmt.Println("generated:", n)
}
