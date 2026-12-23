package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// loadRoles loads a config of clients a（甲） and b（乙） with the roles as
// written, and the environments given in YAML.
func loadRoles(t *testing.T, roleA, roleB, envs string) (*Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), ConfigFile)
	text := `
endpoints:
  - {id: ep, host: h, port: 1883}
clients:
  - {id: a, name: 甲, protocol: "5", endpoints: [ep], role: "` + roleA + `"}
  - {id: b, name: 乙, protocol: "5", endpoints: [ep], role: "` + roleB + `"}
environments:
` + envs
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(path)
}

const oneEnv = "  - {id: e1, name: 中国, endpoint: ep, clients: [a, b]}\n"

func TestClientRoleRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cl := Client{ID: "a", Protocol: "5", Endpoints: []string{"ep-us"}, Role: "设备"}
	if err := saveParts(dir, testEndpoints(), []Client{cl}); err != nil {
		t.Fatal(err)
	}
	got, err := loadClients(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Role != "设备" {
		t.Errorf("Role = %q, want 设备", got[0].Role)
	}
	cl.Role = ""
	if err := saveParts(dir, testEndpoints(), []Client{cl}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "role:") {
		t.Errorf("没设角色不该写进文件:\n%s", data)
	}
}

func TestLoadTrimsClientRole(t *testing.T) {
	cfg, err := loadRoles(t, " 设备 ", "  ", oneEnv)
	if err != nil {
		t.Fatal(err)
	}
	if a, b := cfg.Clients[0].Role, cfg.Clients[1].Role; a != "设备" || b != "" {
		t.Errorf("roles = %q, %q, want 设备 and empty", a, b)
	}
}

func TestRejectsDuplicateRoleInEnv(t *testing.T) {
	_, err := loadRoles(t, "设备", " 设备 ", oneEnv)
	want := "环境 中国 里客户端 甲 和 乙 的角色都是「设备」，同一环境里角色不能重复"
	if err == nil || err.Error() != want {
		t.Errorf("err = %v, want %s", err, want)
	}
}

func TestSameRoleAcrossEnvsAllowed(t *testing.T) {
	_, err := loadRoles(t, "设备", "设备",
		"  - {id: e1, endpoint: ep, clients: [a]}\n  - {id: e2, endpoint: ep, clients: [b]}\n")
	if err != nil {
		t.Error(err)
	}
}

func TestTwoClientsWithoutRoleAllowed(t *testing.T) {
	if _, err := loadRoles(t, "", "", oneEnv); err != nil {
		t.Error(err)
	}
}

func TestRoles(t *testing.T) {
	c := &Config{Clients: []Client{{Role: "运维"}, {Role: "设备"}, {Role: "运维"}, {}}}
	want := []string{"设备", "运维"}
	slices.Sort(want)
	if got := c.Roles(); !slices.Equal(got, want) {
		t.Errorf("Roles = %v, want %v", got, want)
	}
}
