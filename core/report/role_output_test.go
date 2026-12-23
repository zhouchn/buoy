package report

import (
	"bytes"
	"strings"
	"testing"

	"github.com/morn/buoy/core/engine"
)

// euFails is 中国 passing and 欧洲 failing the same step, as euClient.
func euFails(euClient, euName, role string) (engine.RunReport, string) {
	cn := roleCase("cn", "c1", "dev-cn", role, psPassStep("verify"))
	cn.EnvName, cn.ClientName = "中国", "设备 CN-01"
	eu := roleCase("eu", "c1", euClient, role, psFailStep("verify", "x"))
	eu.EnvName, eu.ClientName = "欧洲", euName
	rep := psReport(cn, eu)
	md, _ := Markdown(rep, Attribute(rep), Selection{EnvID: "eu", CaseID: "c1", Client: euClient})
	return rep, md
}

func TestMarkdownNamesClientsWhenTheyDiffer(t *testing.T) {
	_, md := euFails("dev-eu", "设备 EU-01", "设备")
	if !strings.Contains(md, "**同一时刻其他环境**:") {
		t.Errorf("缺结论行:\n%s", md)
	}
	want := "**各环境的客户端**:欧洲 设备 EU-01 · 中国 设备 CN-01\n各环境用的客户端不同，差异也可能来自账号权限或客户端配置。\n"
	if !strings.HasSuffix(md, want) {
		t.Errorf("结尾应为\n%s\n实际:\n%s", want, md)
	}
}

func TestMarkdownSameClientUnchanged(t *testing.T) {
	_, md := euFails("dev-cn", "设备 CN-01", "设备")
	if !strings.Contains(md, "**同一时刻其他环境**:") || strings.Contains(md, "各环境的客户端") {
		t.Errorf("客户端相同时只要结论行:\n%s", md)
	}
}

func TestJSONRole(t *testing.T) {
	rep, _ := euFails("dev-eu", "设备 EU-01", "设备")
	var buf bytes.Buffer
	if err := WriteJSON(&buf, rep, Attribute(rep)); err != nil {
		t.Fatal(err)
	}
	// 两条用例、一条差异
	if n := strings.Count(buf.String(), `"role": "设备"`); n != 3 {
		t.Errorf("role 出现 %d 次, want 3:\n%s", n, buf.String())
	}
	if !strings.Contains(buf.String(), `"client": ""`) {
		t.Errorf("按角色得出的差异 client 应为空串:\n%s", buf.String())
	}

	rep, _ = euFails("dev-cn", "设备 CN-01", "")
	buf.Reset()
	if err := WriteJSON(&buf, rep, Attribute(rep)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), `"role"`) {
		t.Errorf("没角色时不该有 role:\n%s", buf.String())
	}
}

// 连接正常的格子也能选中连接段来复制：不能写成「连接失败」贴进缺陷单。
func TestMarkdownPassedConnectionIsNotAFailure(t *testing.T) {
	rep, _ := euFails("dev-eu", "设备 EU-01", "设备")
	md, ok := Markdown(rep, Attribute(rep), Selection{EnvID: "eu", CaseID: "c1", Client: "dev-eu", StepIndex: ConnStep})
	if !ok || strings.Contains(md, "失败") || !strings.Contains(md, "**连接**:正常\n") {
		t.Errorf("ok = %v, md:\n%s", ok, md)
	}
}
