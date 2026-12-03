//go:build windows

package store

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestPanelIdentityClearsCredentials(t *testing.T) {
	for _, field := range []string{"host", "scheme", "port", "entrance", "name"} {
		t.Run(field, func(t *testing.T) {
			dir := t.TempDir()
			st := Load(dir)
			sv, err := st.Upsert(SavePayload{Host: "https://old.invalid:443", Entrance: "entry", Username: "test", Password: "synthetic-password", BindKey: "synthetic-bind"})
			if err != nil {
				t.Fatal(err)
			}
			p := SavePayload{ID: sv.ID, Host: sv.Host, Entrance: sv.Entrance, Name: "renamed", Username: "test"}
			switch field {
			case "host":
				p.Host = "https://new.invalid:443"
			case "scheme":
				p.Host = "http://old.invalid:443"
			case "port":
				p.Host = "https://old.invalid:8443"
			case "entrance":
				p.Entrance = "other"
			}
			if _, err := st.Upsert(p); err != nil {
				t.Fatal(err)
			}
			got := Load(dir).Get(sv.ID)
			if field == "name" {
				key, err := got.BindCredentials()
				if err != nil || key != "synthetic-bind" || got.Password == "" {
					t.Fatal("rename lost credentials")
				}
			} else if got.BindKey != "" || got.Password != "" {
				t.Fatal("new identity retained credentials")
			}
			if sv.Host != "https://old.invalid:443" || sv.BindKey == "" {
				t.Fatal("returned snapshot was mutated")
			}
		})
	}
}

func TestExplicitNewBindingAndSnapshot(t *testing.T) {
	st := Load(t.TempDir())
	sv, err := st.Upsert(SavePayload{Host: "https://old.invalid", Entrance: "entry", BindKey: "old-synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.Upsert(SavePayload{ID: sv.ID, Host: "https://new.invalid", Entrance: "new", BindKey: "new-synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	if key, err := got.BindCredentials(); err != nil || key != "new-synthetic" {
		t.Fatal("explicit new binding not saved")
	}
	snapshot := st.Get(sv.ID)
	snapshot.Host, snapshot.BindKey = "https://attacker.invalid", ""
	if st.Get(sv.ID).Host != "https://new.invalid" {
		t.Fatal("Get returned mutable stored object")
	}
}

func TestSSHTrustBoundToTarget(t *testing.T) {
	pin := "SHA256:" + base64.RawStdEncoding.EncodeToString(make([]byte, 32))
	for _, change := range []string{"panel-host", "ssh-host", "ssh-port", "rename"} {
		t.Run(change, func(t *testing.T) {
			dir := t.TempDir()
			st := Load(dir)
			p := SavePayload{Host: "https://old.invalid", Entrance: "entry", SSH: SSHConfig{User: "test", Password: "synthetic", HostKey: pin}}
			sv, err := st.Upsert(p)
			if err != nil {
				t.Fatal(err)
			}
			p.ID, p.SSH.Password = sv.ID, ""
			// 未确认的回填指纹不得信任新目标；确认路径在下方单独覆盖。
			switch change {
			case "panel-host":
				p.Host = "https://new.invalid"
			case "ssh-host":
				p.SSH.Host = "ssh.invalid"
			case "ssh-port":
				p.SSH.Port = 2222
			case "rename":
				p.Name = "renamed"
			}
			if _, err := st.Upsert(p); err != nil {
				t.Fatal(err)
			}
			got := Load(dir).Get(sv.ID)
			if change == "rename" {
				if got.SSH.HostKey != pin || got.SSH.Password == "" {
					t.Fatal("same target lost trust")
				}
			} else if got.SSH.HostKey != "" || got.SSH.Password != "" {
				t.Fatal("new SSH target inherited trust/credentials")
			}
		})
	}
	// 确认过的指纹允许跟随新目标；SSH 凭据仍须重新提供。
	t.Run("confirmed hostkey follows new target", func(t *testing.T) {
		dir := t.TempDir()
		st := Load(dir)
		p := SavePayload{Host: "https://old.invalid", Entrance: "entry", SSH: SSHConfig{User: "test", Password: "synthetic", HostKey: pin}}
		sv, err := st.Upsert(p)
		if err != nil {
			t.Fatal(err)
		}
		p.ID, p.SSH.Port, p.SSH.Password = sv.ID, 2222, ""
		p.HostKeyConfirmed = true
		if _, err := st.Upsert(p); err != nil {
			t.Fatal(err)
		}
		got := Load(dir).Get(sv.ID)
		if got.SSH.HostKey != pin {
			t.Fatal("confirmed hostkey dropped")
		}
		if got.SSH.Password != "" {
			t.Fatal("ssh credential must not follow new target")
		}
	})
	for _, invalid := range []string{"md5:aa", "SHA256:bad", strings.Repeat("0", 64)} {
		if ValidateSSHHostKey(invalid) == nil {
			t.Fatal("invalid fingerprint accepted")
		}
	}
}
