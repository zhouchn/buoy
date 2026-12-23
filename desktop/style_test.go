package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// 界面文件的写法规矩，由这个测试守着，不靠人记：
//
//   - 按钮、输入框、下拉框、菜单、分段按钮用 widget 的，不直接用库的。库的那些尺寸是
//     Theme.Spacing 的倍数，在这套 5 的间距下松成一片；一处直接用，就多一种
//     样子。
//   - 状态底色（悬停、选中、强调色标记）用 theme 的 Fill，不写
//     Text.Alpha(0.06) 这种：原来同一个「被指着」有三个数。
//   - 输入框的默认值提示用 msgDefault（「默认 …」），不写「留空 …」。
//   - 圆角用 t.Radius 或 theme 的 Radius 档位，不写数字、不加减：小圆点
//     （Size(n, n).Radius(n/2)）除外，那是圆，不是圆角。
//
// 只扫 desktop 包本身；widget 和 theme 就是这些东西住的地方。
func TestUIFilesUseWidgetsAndTokens(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var bad []string
	buttonBase := map[string]int{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			at := fset.Position(call.Pos()).String()
			if msg := styleViolation(call, sel); msg != "" {
				bad = append(bad, at+": "+msg)
			}
			if isPkg(sel.X, "ui") && sel.Sel.Name == "ButtonBase" {
				buttonBase[name]++
			}
			return true
		})
	}
	// ButtonBase 是一块能点、没有样子的区域。界面文件里只许用在下面这些
	// 不是按钮的格子上；别处要的是 widget.QuietButton / IconButton。
	allowed := map[string]int{
		// 矩阵的行头、列头卡片、连接格：有自己的选中、⌘ 多选和状态色。
		"matrixgrid.go": 3,
		// 同角色对比的环境卡片：和列头卡片一样，两行内容、有自己的选中边框。
		"compare.go": 1,
	}
	for name, n := range buttonBase {
		if n > allowed[name] {
			bad = append(bad, fmt.Sprintf("%s: ui.ButtonBase 用了 %d 处，许可 %d 处——按钮用 widget.QuietButton / IconButton；真是格子就在 allowed 里写明为什么", name, n, allowed[name]))
		}
	}
	for _, b := range bad {
		t.Error(b)
	}
}

// libraryControls are the library's controls the UI files use widget's
// instead of, by function, with what to use.
var libraryControls = map[string]string{
	"Button":            "widget.Button",
	"PrimaryButton":     "widget.PrimaryButton",
	"MenuButton":        "widget.Dropdown",
	"PopoverMenuButton": "widget.Dropdown / widget.MenuButton",
	"Select":            "widget.Dropdown",
	"Segmented":         "widget.Segmented",
	"TextInput":         "widget.TextInput / DigitsInput",
	"TextArea":          "widget.TextArea",
	"NumberInput":       "widget.DigitsInput",
}

// styleViolation says what is wrong with call (sel being its function),
// "" for nothing.
func styleViolation(call *ast.CallExpr, sel *ast.SelectorExpr) string {
	name := sel.Sel.Name
	if use, ok := libraryControls[name]; ok && isPkg(sel.X, "ui") {
		return fmt.Sprintf("ui.%s：用 %s", name, use)
	}
	// 元素上的方法：库画的菜单。
	if (name == "PopoverMenu" || name == "PopoverMenuButton") && !isPkg(sel.X, "ui") {
		return fmt.Sprintf(".%s：用 widget.MenuButton / MenuPopover", name)
	}
	if name == "Alpha" {
		if x, ok := sel.X.(*ast.SelectorExpr); ok && (x.Sel.Name == "Text" || x.Sel.Name == "Accent") {
			return fmt.Sprintf("%s.Alpha(…)：状态底色用 theme 的 Fill（Hover / Chosen / Well / Accent）", x.Sel.Name)
		}
	}
	// 默认值提示一个写法（msgDefault）：不再各写各的「留空为」「留空 =」。
	if name == "Placeholder" && len(call.Args) == 1 {
		if lit, ok := call.Args[0].(*ast.BasicLit); ok && strings.Contains(lit.Value, "留空") {
			return "Placeholder(" + lit.Value + ")：默认值用 msgDefault，写成「默认 …」"
		}
	}
	if name == "Radius" && len(call.Args) == 1 {
		switch arg := call.Args[0].(type) {
		case *ast.BasicLit:
			if !isDot(sel.X, arg) {
				return "Radius(" + arg.Value + ")：用 t.Radius 或 theme 的 Radius 档位"
			}
		case *ast.BinaryExpr, *ast.CallExpr:
			return "Radius(算式)：用 theme 的 Radius 档位（Inner / Panel / Dialog）"
		}
	}
	return ""
}

// isPkg reports whether x is the package name pkg.
func isPkg(x ast.Expr, pkg string) bool {
	id, ok := x.(*ast.Ident)
	return ok && id.Name == pkg
}

// isDot reports whether radius r is half the side of the square recv was
// just sized to (….Size(n, n).Radius(n/2)): a dot, not a rounded corner.
func isDot(recv ast.Expr, r *ast.BasicLit) bool {
	size, ok := recv.(*ast.CallExpr)
	if !ok || len(size.Args) != 2 {
		return false
	}
	if sel, ok := size.Fun.(*ast.SelectorExpr); !ok || sel.Sel.Name != "Size" {
		return false
	}
	w, h := litNum(size.Args[0]), litNum(size.Args[1])
	return w > 0 && w == h && litNum(r) == w/2
}

// litNum is the value of a number literal, 0 for anything else.
func litNum(e ast.Expr) float64 {
	lit, ok := e.(*ast.BasicLit)
	if !ok {
		return 0
	}
	v, _ := strconv.ParseFloat(lit.Value, 64)
	return v
}
