package appstore

import (
	"os"
	"path/filepath"
	"testing"
)

// writeRtConfig 写临时配置文件返回路径。
func writeRtConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "server.toml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestVerifyReTunnelServer(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantErr bool
	}{
		{"合法最小配置", "data_dir = \"data\"\n\n[bridge]\ntcp_addr = \":7000\"\n\n[web]\naddr = \"127.0.0.1:7500\"\n", false},
		{"未知顶层键拒绝", "data_dir = \"data\"\nfoo = 1\n", true},
		{"段尾未知键拒绝（log.foo）", "[log]\nlevel = \"info\"\nfoo = 1\n", true},
		{"web 段未知键拒绝", "[web]\naddr = \"127.0.0.1:7500\"\nenable_2fa = true\n", true},
		{"bridge 端口非法", "[bridge]\ntcp_addr = \"7000\"\n", true},
		{"max_client_tunnels 越界", "[bridge]\ntcp_addr = \":7000\"\nmax_client_tunnels = 5000\n", true},
		{"web 非 TLS 公网监听拒绝", "[web]\naddr = \"0.0.0.0:7500\"\n", true},
		{"web TLS 公网合法", "[web]\naddr = \"0.0.0.0:7500\"\ntls = true\ncert_file = \"/x.pem\"\nkey_file = \"/y.key\"\n", false},
		{"log.level 非法", "[log]\nlevel = \"verbose\"\n", true},
		{"idle_timeout 过小", "[proxy]\nidle_timeout = \"5s\"\n", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := verifyReTunnelSyntax("retunnel-server", writeRtConfig(t, c.content))
			if (err != nil) != c.wantErr {
				t.Fatalf("wantErr=%v got=%v", c.wantErr, err)
			}
		})
	}
}

func TestVerifyReTunnelClient(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantErr bool
	}{
		{"合法最小配置", "client_id = \"c1\"\nserver_addr = \"t.example.com:7000\"\n\n[tunnels.ssh]\nmode = \"tcp\"\ntarget = \"127.0.0.1:22\"\n", false},
		{"tunnels 子键未知拒绝", "client_id = \"c1\"\nserver_addr = \"t.example.com:7000\"\n\n[tunnels.ssh]\nmode = \"tcp\"\ntarget = \"127.0.0.1:22\"\nweight = 3\n", true},
		{"缺 client_id", "server_addr = \"t.example.com:7000\"\n", true},
		{"缺 server_addr", "client_id = \"c1\"\n", true},
		{"server_addr 缺端口", "client_id = \"c1\"\nserver_addr = \"t.example.com\"\n", true},
		{"隧道 mode 非法", "client_id = \"c1\"\nserver_addr = \"t.example.com:7000\"\n\n[tunnels.x]\nmode = \"grpc\"\ntarget = \"127.0.0.1:22\"\n", true},
		{"tcp 缺 target", "client_id = \"c1\"\nserver_addr = \"t.example.com:7000\"\n\n[tunnels.x]\nmode = \"tcp\"\n", true},
		{"socks5 带 target", "client_id = \"c1\"\nserver_addr = \"t.example.com:7000\"\n\n[tunnels.x]\nmode = \"socks5\"\ntarget = \"127.0.0.1:22\"\n", true},
		{"register 缺 port", "client_id = \"c1\"\nserver_addr = \"t.example.com:7000\"\n\n[tunnels.x]\nmode = \"tcp\"\ntarget = \"127.0.0.1:22\"\nregister = true\n", true},
		{"register 合法", "client_id = \"c1\"\nserver_addr = \"t.example.com:7000\"\n\n[tunnels.x]\nmode = \"tcp\"\ntarget = \"127.0.0.1:22\"\nregister = true\nport = 13901\n", false},
		{"file 缺字段", "client_id = \"c1\"\nserver_addr = \"t.example.com:7000\"\n\n[tunnels.x]\nmode = \"file\"\nroot_dir = \"/srv\"\n", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := verifyReTunnelSyntax("retunnel-client", writeRtConfig(t, c.content))
			if (err != nil) != c.wantErr {
				t.Fatalf("wantErr=%v got=%v", c.wantErr, err)
			}
		})
	}
}

func TestRetunnelAssetURL(t *testing.T) {
	u, err := retunnelAssetURL("rtps", "1.1.0", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	want := "https://cnb.cool/hanyuxin/ReTunnel/-/releases/download/v1.1.0/rtps-linux-amd64.tar.gz"
	if u != want {
		t.Fatalf("got %s want %s", u, want)
	}
	if _, err := retunnelAssetURL("rtps", "1.1.0", "riscv64"); err == nil {
		t.Fatal("unsupported arch should error")
	}
	if _, err := retunnelAssetURL("rtps", "v1../x", "amd64"); err == nil {
		t.Fatal("bad version should error")
	}
}
