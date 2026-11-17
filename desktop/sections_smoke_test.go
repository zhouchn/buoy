package main

// 侧栏每一项在「有工作区」与「没有工作区」两种状态下都必须渲染出内容。
//
// 这条守的是最便宜也最容易塌的一类问题：某一项点进去是空白，或者直接 panic。
// 它在写界面骨架时就抓到过一次——测试直接构造 app{}，mock 里的 map 是 nil，
// 视图写入即 panic。视图不得依赖构造函数。
import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestEverySectionRenders(t *testing.T) {
	for _, withWS := range []bool{false, true} {
		for _, it := range sidebarItems {
			a := &app{section: it.id}
			if withWS {
				a.ws = testWorkspace(t)
			}
			tt := ui.NewTester(a.view, 1100, 700)
			texts := tt.Texts()
			if len(texts) < 5 {
				t.Errorf("[ws=%v] %s 渲染内容过少: %q", withWS, it.id, texts)
				continue
			}
			t.Logf("[ws=%v] %-10s %d 个文本, 前 8: %q", withWS, it.id, len(texts), texts[:min(8, len(texts))])
		}
	}
}
