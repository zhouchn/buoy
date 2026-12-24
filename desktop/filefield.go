package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/desktop/widget"
)

// 选文件的一行：证书、私钥、CA 用它。原来是输入框，长得和用户名一样，看不出
// 要的是一个文件〔2026-12-24 使用者指出〕。空着时是虚线框加「选择文件…」，点
// 或拖都行；选了就写文件名，选错当场说。

func msgChooseFile() string               { return "选择文件…" }
func msgChooseFileFor(what string) string { return "选择" + what + "文件" }
func msgReplaceFile(what string) string   { return "更换" + what }
func msgRemoveFile(what string) string    { return "移除" + what }
func msgOrDropHere() string               { return "或拖到这里" }
func msgLetGo() string                    { return "松手就用这个文件" }
func msgClientCert() string               { return "客户端证书" }
func msgClientKey() string                { return "客户端私钥" }
func msgCACert() string                   { return "CA 证书" }
func msgCAEmpty() string                  { return "不选就用系统信任的证书" }
func msgCertWhen() string {
	return "broker 要求用证书验证设备时才需要，两个文件要一起选"
}

// filePicking is the system's open dialog while it shows, and what was
// chosen in it for the one frame that takes it.
type filePicking struct {
	// key is the field it was opened from; ch, nil when no dialog is open,
	// brings the path chosen, "" when cancelled.
	key  string
	ch   chan string
	path string
}

// openFileDialog asks for one file; tests replace it. It blocks until the
// dialog is gone, so never on the UI thread.
//
// 挂在窗口上（macOS 的 sheet）：开着时点不了后面的表单，选的不会落到换过的
// 客户端上。不按扩展名过滤：证书的扩展名五花八门，滤掉的就选不了；选错由
// mqttx.CheckTLSFiles 说。
var openFileDialog = func(title string) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: mygo.FocusedWindow(), Title: title, Message: title, ShowHiddenFiles: true})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// chooseFile opens the dialog for the field key.
func (a *app) chooseFile(key, title string) {
	if a.filePick.ch != nil {
		return
	}
	ch, svc := make(chan string, 1), a.services
	a.filePick = filePicking{key: key, ch: ch}
	go func() {
		path, _ := openFileDialog(title) // 打不开就当没选：只在应用退出时会这样
		ch <- path
		svc.Invalidate()
	}()
}

// drainFilePick brings in what the dialog chose, once a frame before the
// form is drawn. 没有哪一项取走的，下一帧就作废。
func (a *app) drainFilePick() {
	p := &a.filePick
	p.path = ""
	select {
	case p.path = <-p.ch:
		p.ch = nil
	default:
	}
}

// takeFilePick is the path just chosen for the field key.
func (a *app) takeFilePick(key string) (string, bool) {
	p := &a.filePick
	if p.path == "" || p.key != key {
		return "", false
	}
	path := p.path
	p.path = ""
	return path, true
}

// tlsCheck is a CheckTLSFiles answer and the state of the files it is about.
type tlsCheck struct {
	stamp string
	mqttx.TLSFileProblems
}

// checkTLSFiles is mqttx.CheckTLSFiles, read again only when a file changed:
// 每帧都画，不能每帧都读文件、解析证书。
func (a *app) checkTLSFiles(p config.TLSParams) mqttx.TLSFileProblems {
	stamp := ""
	for _, f := range []string{p.CAFile, p.CertFile, p.KeyFile} {
		if f == "" {
			continue
		}
		if fi, err := os.Stat(mqttx.ExpandHome(f)); err != nil {
			stamp += err.Error() + "\n"
		} else {
			stamp += fmt.Sprintln(fi.ModTime().UnixNano(), fi.Size(), fi.Mode())
		}
	}
	if was, ok := a.tlsChecks[p]; ok && was.stamp == stamp {
		return was.TLSFileProblems
	}
	if a.tlsChecks == nil {
		a.tlsChecks = map[config.TLSParams]tlsCheck{}
	}
	got := mqttx.CheckTLSFiles(p)
	a.tlsChecks[p] = tlsCheck{stamp, got}
	return got
}

// file is a row for the path *v of a file, chosen or dropped, never typed.
// key names it among the form's inputs, hint says something about it while
// none is chosen, problem what is wrong with it.
func (f connectForm) file(key, label string, v *string, hint, problem, field string) {
	a, c, t := f.a, f.c, f.c.Theme()
	id := f.key + "-" + key
	if path, ok := a.takeFilePick(id); ok && !f.disabled {
		*v = homeRelative(path)
	}
	a.connRow(c, label, func() {
		box := ui.Row(f.k(key)).Grow(1).MinWidth(0).MaxWidth(connFieldW).MinHeight(32).Gap(8).AlignItems(ui.Center).
			PaddingX(4).Radius(a.t().Radius.Field).Border(1, t.Border).Disabled(f.disabled)
		if files := box.DroppedFiles(); len(files) > 0 && !f.disabled {
			*v = homeRelative(files[0])
		}
		over := box.FileDragOver() && !f.disabled
		if *v == "" {
			box.BorderStyle(ui.BorderDashed)
		}
		if problem != "" && *v != "" {
			box.Border(1, t.Danger)
		}
		f.outline(box, field)
		if over {
			box.Border(1, t.Accent).Background(a.t().Fill.Accent)
		}
		meta := func(s string) ui.Element {
			return ui.Text(c, s).FontSize(a.t().Text.Meta).TextColor(t.TextMuted).SingleLine()
		}
		box.Children(func() {
			if *v == "" {
				if widget.TextButton(f.k(key+"-choose"), a.t(), msgChooseFile()).Label(msgChooseFileFor(label)).
					Border(1, t.Border).Background(t.Background).Disabled(f.disabled).Clicked() {
					a.chooseFile(id, msgChooseFileFor(label))
				}
				if over {
					meta(msgLetGo()).Shrink(1).MinWidth(0)
					return
				}
				meta(msgOrDropHere()).Shrink(0)
				ui.Spacer(c)
				meta(hint).Shrink(1).MinWidth(0).PaddingX(4)
				return
			}
			ui.Text(c, filepath.Base(*v)).FontSize(a.t().Text.Body).SingleLine().Shrink(1).MinWidth(0).PaddingX(4).Tooltip(*v)
			// 目录只占剩下的宽：认文件靠的是名字，名字要写全。
			note := filepath.Dir(*v)
			if over {
				note = msgLetGo()
			}
			meta(note).Width(0).Grow(1).MinWidth(0).Tooltip(*v)
			if widget.TextButton(f.k(key+"-replace"), a.t(), "更换").Label(msgReplaceFile(label)).Disabled(f.disabled).Clicked() {
				a.chooseFile(id, msgChooseFileFor(label))
			}
			if widget.TextButton(f.k(key+"-remove"), a.t(), "移除").Label(msgRemoveFile(label)).Disabled(f.disabled).Clicked() {
				*v = ""
			}
		})
	})
	if problem != "" {
		col := t.Danger
		if *v == "" {
			col = t.TextMuted // 还没选完，不是选错
		}
		a.connRow(c, "", func() {
			ui.Text(c, problem).FontSize(a.t().Text.Meta).TextColor(col).Wrap().Grow(1).MinWidth(0)
		})
	}
}

// homeRelative is path with the home directory written ~/, which connecting
// expands again: 数据目录拿到别的机器上，路径还有机会对得上。
func homeRelative(path string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	if rest, ok := strings.CutPrefix(path, home+"/"); ok {
		return "~/" + rest
	}
	return path
}
