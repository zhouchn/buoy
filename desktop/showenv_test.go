package main

import "testing"

// 从客户端页跳到环境，和在矩阵里点开它一样：没保存的修改先问，正在新建的
// 表单不能冒充已有的环境。
func TestShowEnvAsksBeforeDroppingEdits(t *testing.T) {
	a, tt := matrixApp(t)
	envs := a.lib.Cfg.Environments
	first, second := envs[0].ID, envs[1].ID
	a.requestDrawer(first)
	tt.Frame()
	a.envEdit.draft.timeout = "1234"
	a.section = "catalog"
	a.showEnv(second)
	if !a.delAsk.open || a.drawerEnv != first || a.section != "catalog" {
		t.Fatalf("没问就换了: asked %v drawer %q section %q", a.delAsk.open, a.drawerEnv, a.section)
	}
	tt.Frame()
	clickText(t, tt, msgDiscard())
	tt.Frame()
	if a.drawerEnv != second || a.section != "reports" || a.envEdit.draft.timeout == "1234" {
		t.Errorf("放弃后: drawer %q section %q draft %+v", a.drawerEnv, a.section, a.envEdit.draft)
	}
}

func TestShowEnvReplacesNewEnvForm(t *testing.T) {
	a, tt := matrixApp(t)
	id := a.lib.Cfg.Environments[0].ID
	a.requestNewEnv("")
	tt.Frame()
	a.showEnv(id)
	tt.Frame()
	if a.envEdit.isNew || a.drawerEnv != id {
		t.Errorf("isNew %v drawer %q", a.envEdit.isNew, a.drawerEnv)
	}
}

// 正看着的就是它：回到矩阵接着改，不问也不丢。
func TestShowEnvSameKeepsEdits(t *testing.T) {
	a, tt := matrixApp(t)
	id := a.lib.Cfg.Environments[0].ID
	a.requestDrawer(id)
	tt.Frame()
	a.envEdit.draft.timeout = "1234"
	a.section = "catalog"
	a.showEnv(id)
	if a.delAsk.open || a.section != "reports" || a.envEdit.draft.timeout != "1234" {
		t.Errorf("asked %v section %q draft %+v", a.delAsk.open, a.section, a.envEdit.draft)
	}
}

// 环境是现在的：不盖在一份存档上。
func TestShowEnvLeavesArchive(t *testing.T) {
	a, tt := matrixApp(t)
	a.archive = &archivedRun{lib: a.lib}
	a.section = "catalog"
	a.showEnv(a.lib.Cfg.Environments[0].ID)
	tt.Frame()
	if a.archive != nil {
		t.Error("抽屉开在了存档上")
	}
}
