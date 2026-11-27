package main

import (
	"strings"
	"testing"
)

// 删受保护的环境不是同一种确认：标题说它受保护，说明先讲这一点。
func TestDeleteProtectedEnvSaysSo(t *testing.T) {
	a, _ := drawerApp(t) // gamma 受保护
	a.askDeleteEnv("gamma")
	if !a.delAsk.open || a.delAsk.title != msgDeleteProtectedEnvAsk("gamma") {
		t.Fatalf("受保护环境的确认标题 = %q", a.delAsk.title)
	}
	if !strings.HasPrefix(a.delAsk.detail, msgProtectedDeleteDetail()) {
		t.Errorf("说明应先讲它受保护: %q", a.delAsk.detail)
	}
	a.delAsk = deleteAsk{}
	a.askDeleteEnv("alpha")
	if a.delAsk.title == msgDeleteProtectedEnvAsk("alpha") || strings.Contains(a.delAsk.detail, msgProtectedDeleteDetail()) {
		t.Errorf("普通环境的确认不该说受保护: %q / %q", a.delAsk.title, a.delAsk.detail)
	}
}

// 运行中不能删环境：菜单里没有删除，直接调也不弹确认、说明原因。
func TestDeleteEnvDisabledWhileRunning(t *testing.T) {
	a, tt := drawerApp(t)
	a.running = true
	tt.Frame()
	if err := tt.RightClick(msgEnvHeaderLabel("alpha", false)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText(msgDeleteEnvButton()) {
		t.Error("运行中列头菜单不该有删除")
	}
	a.askDeleteEnv("alpha")
	if a.delAsk.open {
		t.Error("运行中不该弹删除确认")
	}
	if a.envEdit.err != msgNoDeleteWhileRunning() {
		t.Errorf("应说明运行中不能删: %q", a.envEdit.err)
	}
}

// ⌘R 不丢矩阵的视图（结果 / 参数）。
func TestReloadKeepsMatrixMode(t *testing.T) {
	a, _ := drawerApp(t)
	t.Setenv("BUOY_DATA_DIR", a.lib.Dir)
	a.matrixMode = modeParams
	a.reload()
	if a.matrixMode != modeParams {
		t.Errorf("重新载入后 matrixMode = %d", a.matrixMode)
	}
}

// 抽屉里有没存的改动时 ⌘R 先问；取消什么都不丢，放弃才载入。
func TestReloadAsksBeforeDroppingDrawerEdits(t *testing.T) {
	a, tt := drawerApp(t)
	t.Setenv("BUOY_DATA_DIR", a.lib.Dir)
	a.requestDrawer("alpha")
	tt.Frame()
	a.envEdit.draft.host = "half-typed"
	a.requestReload()
	if !a.delAsk.open || a.delAsk.verb != msgDiscard() {
		t.Fatalf("应先问: %+v", a.delAsk)
	}
	a.delAsk = deleteAsk{} // 取消
	if a.envEdit.draft.host != "half-typed" || a.drawerEnv != "alpha" {
		t.Fatalf("取消后改动应还在: %q %q", a.envEdit.draft.host, a.drawerEnv)
	}
	a.requestReload()
	a.delAsk.yes()
	if a.envEdit.draft.host == "half-typed" {
		t.Error("放弃后应已重新载入")
	}

	// 没有改动：直接载入，不问。
	lib := a.lib
	a.requestReload()
	if a.delAsk.open || a.lib == lib {
		t.Errorf("没改动应直接载入: ask %v", a.delAsk.open)
	}
}

// 参数视图里正在输入的一格也是没存的改动。
func TestReloadAsksBeforeDroppingParamTyping(t *testing.T) {
	a, _ := drawerApp(t)
	t.Setenv("BUOY_DATA_DIR", a.lib.Dir)
	a.paramSets.cell = &cellRef{key: "sn"}
	a.paramSets.cellDraft = "SN-half"
	a.requestReload()
	if !a.delAsk.open {
		t.Error("参数视图在输入时应先问")
	}
}
