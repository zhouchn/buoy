package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	goyaml "github.com/goccy/go-yaml"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/mqttx"
)

// fullConnect is the connect params of connect_full.yaml, every group and
// field set. The file keeps the old inline shape (connect under an
// environment); only its connect block is read. Its client ID and will
// topic read a parameter, which a form no longer takes: they are made
// plain values here.
func fullConnect(t *testing.T) config.ConnectParams {
	t.Helper()
	data, err := os.ReadFile("../core/config/testdata/connect_full.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Environments []struct {
			Connect config.ConnectParams `yaml:"connect"`
		} `yaml:"environments"`
	}
	if err := goyaml.Unmarshal(data, &f); err != nil || len(f.Environments) == 0 {
		t.Fatalf("connect_full.yaml: %v", err)
	}
	p := f.Environments[0].Connect
	p.ClientID = strings.ReplaceAll(p.ClientID, "{{params.sn}}", "SN1")
	if p.Will != nil {
		p.Will.Topic = strings.ReplaceAll(p.Will.Topic, "{{params.sn}}", "SN1")
	}
	return p
}

// transIndex is transport's index in connTransports, what connDraft holds.
func transIndex(transport string) int { return slices.Index(connTransports, transport) }

func TestConnDraftRoundTrip(t *testing.T) {
	in := fullConnect(t)
	out, cleared, err := draftOfConnect(in).apply()
	if err != nil || cleared != 0 {
		t.Fatalf("apply: cleared %d err %v", cleared, err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Errorf("往返后不等:\n%+v\n%+v", in, out)
	}
	minimal := config.ConnectParams{Host: "h", Port: 1883, Protocol: "5"}
	if out, _, _ := draftOfConnect(minimal).apply(); !reflect.DeepEqual(minimal, out) {
		t.Errorf("最简连接往返后多出了东西: %+v", out)
	}
}

func TestConnDraftApplyClearsV5On311(t *testing.T) {
	d := draftOfConnect(config.ConnectParams{Host: "h", Port: 1, Protocol: "5",
		Session: &config.SessionParams{ExpirySec: 60},
		V5:      &config.V5Params{UserProperties: []config.KV{{Key: "a", Value: "1"}}}})
	d.protocol = 0 // 3.1.1
	out, cleared, err := d.apply()
	if err != nil || cleared != 2 {
		t.Fatalf("cleared %d err %v", cleared, err)
	}
	if out.Session != nil || out.V5 != nil || out.Protocol != "3.1.1" {
		t.Errorf("仅 v5 的值没清干净: %+v", out)
	}
}

func TestConnDraftBadNumbers(t *testing.T) {
	for field, mod := range map[string]func(*connDraft){
		"port":                 func(d *connDraft) { d.port = "0" },
		"session.keepAliveSec": func(d *connDraft) { d.keepAlive = "abc" },
		"host":                 func(d *connDraft) { d.host = " " },
	} {
		d := draftOfConnect(config.ConnectParams{Host: "h", Port: 1, Protocol: "5"})
		mod(&d)
		_, _, err := d.apply()
		var fe fieldError
		if !errors.As(err, &fe) || fe.field != field {
			t.Errorf("%s: 想要 fieldError{%s}，得到 %v", field, field, err)
		}
	}
}

func TestConnectFormShowsTLSOnlyWhenSecure(t *testing.T) {
	for _, tc := range []struct {
		transport string
		want      bool
	}{{config.TransportMQTT, false}, {config.TransportMQTTS, true}} {
		a := &app{}
		d := draftOfConnect(config.ConnectParams{Transport: tc.transport, Host: "h", Port: 1, Protocol: "5"})
		var open connGroup
		tt := ui.NewTester(func(c *ui.Context) {
			cf := a.connectForm(c, "t", &d, &open, false, "")
			cf.address()
			cf.identity()
			cf.advanced()
		}, 900, 1400)
		tt.Frame()
		if got := tt.HasText("CA 证书"); got != tc.want {
			t.Errorf("%s: 显示 CA 证书 = %v", tc.transport, got)
		}
	}
}

// 「留空 = 不设遗嘱」：什么都没填，QoS、retain 这些选择器上的值不算（review #8；
// v5 的附加项填了就算，见 TestWillWithoutTopicIsAnError）。
func TestEmptyWillTopicMeansNoWill(t *testing.T) {
	d := draftOfConnect(config.ConnectParams{Host: "h", Port: 1, Protocol: "5"})
	d.willQoS, d.willRetain, d.willUTF8 = 1, true, true
	p, _, err := d.apply()
	if err != nil || p.Will != nil {
		t.Errorf("什么都没填应没有遗嘱: will %+v err %v", p.Will, err)
	}
	d.protocol = 0
	if p, _, err := d.apply(); err != nil || p.Will != nil {
		t.Errorf("3.1.1 下同样: will %+v err %v", p.Will, err)
	}
	d.willPayload = "bye"
	if _, _, err := d.apply(); err == nil {
		t.Error("写了内容没写主题应报错，不能悄悄丢掉内容")
	}
}

// core 校验出的错（TLS、模板……）带着字段到表单，那一格才能描红——原先一律
// 是 fieldError{""}，什么都不红。
func TestConnDraftValidateErrorNamesField(t *testing.T) {
	d := draftOfConnect(config.ConnectParams{Host: "h", Port: 8883, Protocol: "5", Transport: config.TransportMQTTS})
	d.caFile = "{{params.ca}}"
	_, _, err := d.apply()
	var fe fieldError
	if !errors.As(err, &fe) || fe.field != "tlsOptions.caFile" {
		t.Errorf("想要 fieldError{tlsOptions.caFile}，得到 %#v", err)
	}
}

// 表单当场查模板：客户端和接入点里只写值，{{…}} 当场描红那一格，不等存盘。
func TestConnDraftRejectsTemplates(t *testing.T) {
	d := draftOfConnect(config.ConnectParams{Host: "h", Port: 1883, Protocol: "5"})
	d.clientID = "{{params.sn}}"
	_, _, err := d.apply()
	var fe fieldError
	if !errors.As(err, &fe) || fe.field != "clientId" {
		t.Errorf("clientId 写参数应报 clientId，得到 %#v", err)
	}
}

// 从 mqtts / ws 切到不需要那些设置的传输：值还在表单里，但保存时会丢——当场
// 说一声；切回去提示消失、值还在。
func TestSwitchingAwayFromTLSWarns(t *testing.T) {
	a := &app{}
	d := draftOfConnect(config.ConnectParams{Transport: config.TransportMQTTS, Host: "h", Port: 8883, Protocol: "5",
		TLS: &config.TLSParams{CAFile: "/ca.pem"}})
	var open connGroup
	tt := ui.NewTester(func(c *ui.Context) {
		cf := a.connectForm(c, "t", &d, &open, false, "")
		cf.address()
		cf.identity()
		cf.advanced()
	}, 900, 1400)
	if tt.HasText(msgTLSDroppedOnSave()) {
		t.Fatal("还在 mqtts 上就提示了")
	}
	d.transport = transIndex(config.TransportMQTT)
	tt.Frame()
	if !tt.HasText(msgTLSDroppedOnSave()) {
		t.Errorf("切到 mqtt 应提示 TLS 设置会丢; texts %q", tt.Texts())
	}
	d.transport = transIndex(config.TransportMQTTS)
	tt.Frame()
	if tt.HasText(msgTLSDroppedOnSave()) || d.caFile != "/ca.pem" {
		t.Errorf("切回去应不再提示、值还在: %q", d.caFile)
	}

	d = draftOfConnect(config.ConnectParams{Transport: config.TransportWS, Host: "h", Port: 8083, Protocol: "5", Path: "/ws"})
	d.transport = transIndex(config.TransportMQTT)
	tt.Frame()
	if !tt.HasText(msgPathDroppedOnSave()) {
		t.Errorf("ws 切到 mqtt 应提示路径会丢; texts %q", tt.Texts())
	}
}

// 默认值提示一律在框里、一律「默认 …」，框后只有单位：原来一半写在框里一半
// 写在框后，说法有「留空为」「留空 =」「留空自动」好几种。
func TestConnectFormDefaultsSitInTheirInputs(t *testing.T) {
	d := draftOfConnect(config.ConnectParams{Host: "h", Port: 8883, Protocol: "5"})
	d.transport = 1 // mqtts：TLS 一组出来
	a := &app{}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).Fill().Children(func() {
			for g := groupTLS; g <= groupProps; g++ {
				open := g
				cf := a.connectForm(c, "f"+itoa(int(g)), &d, &open, false, "")
				cf.address()
				cf.identity()
				cf.advanced()
			}
		})
	}, 900, 3000)
	// 框里的淡字测不到（Tester 只给画出来的字），测的是框外：说明在，单位后面
	// 不再跟着默认值。淡字的写法由 TestMsgDefault 守。
	if !tt.HasText(msgCertWhen()) {
		t.Errorf("证书路径的说明不见了; texts %q", tt.Texts())
	}
	for _, unit := range []string{"s", "byte"} {
		if !slices.Contains(tt.Texts(), unit) {
			t.Errorf("框后没有单位 %q", unit)
		}
	}
	for _, s := range tt.Texts() {
		if strings.Contains(s, "留空") {
			t.Errorf("还有旧说法 %q", s)
		}
		if strings.Contains(s, "·") && (strings.HasPrefix(s, "s ·") || strings.HasPrefix(s, "byte ·")) {
			t.Errorf("框后除了单位还有别的: %q", s)
		}
	}
}

// 是数就空一格，是一种效果就连着写。
func TestMsgDefault(t *testing.T) {
	for in, want := range map[string]string{"30": "默认 30", "不过期": "默认不过期", "匿名": "默认匿名", "": "默认"} {
		if got := msgDefault(in); got != want {
			t.Errorf("msgDefault(%q) = %q, want %q", in, got, want)
		}
	}
}

// certForm is a form over *d with the certificate group open.
func certForm(a *app, d *connDraft, disabled *bool) *ui.Tester {
	open := groupTLS
	return ui.NewTester(func(c *ui.Context) {
		a.drainFilePick()
		cf := a.connectForm(c, "t", d, &open, *disabled, "")
		cf.address()
		cf.advanced()
	}, 640, 440)
}

func certDraft() connDraft {
	return draftOfConnect(config.ConnectParams{Transport: config.TransportMQTTS, Host: "h", Port: 1, Protocol: "5"})
}

// dropOn drops paths on the file field labelled label.
func dropOn(t *testing.T, tt *ui.Tester, label string, paths ...string) {
	t.Helper()
	tt.Frame()
	at, ok := tt.Find(label)
	if !ok {
		t.Fatalf("没有 %q: %q", label, tt.Texts())
	}
	tt.DropFiles(at.X+connLabelW+200, at.Y+at.H/2, paths...)
	tt.Frame()
}

// 拖进来就选上，个人目录下的写成 ~/，拖给哪一项就只改哪一项。
func TestDroppedFileFillsPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a, d, disabled := &app{}, certDraft(), false
	tt := certForm(a, &d, &disabled)
	tt.Frame()
	shoot(t, tt, "cert-empty")
	d.certFile = "/old.crt"
	dropOn(t, tt, msgClientCert(), filepath.Join(home, "certs", "client.crt"))
	dropOn(t, tt, msgClientKey(), "/etc/buoy/client.key")
	dropOn(t, tt, msgCACert(), home+"-other/ca.pem")
	if d.certFile != "~/certs/client.crt" || d.keyFile != "/etc/buoy/client.key" || d.caFile != home+"-other/ca.pem" {
		t.Errorf("证书 %q 私钥 %q CA %q", d.certFile, d.keyFile, d.caFile)
	}
	if !tt.HasText("client.crt") || !tt.HasText("~/certs") {
		t.Errorf("应分开写文件名和所在目录: %q", tt.Texts())
	}
	disabled = true
	dropOn(t, tt, msgClientKey(), "/x.key")
	if d.keyFile != "/etc/buoy/client.key" {
		t.Errorf("连接中不能改，却成了 %q", d.keyFile)
	}
}

// 点「选择文件…」：系统对话框选的填进点的那一项；取消什么都不改；「移除」清空。
func TestChooseFile(t *testing.T) {
	a, d, disabled := &app{}, certDraft(), false
	answer := ""
	was := openFileDialog
	openFileDialog = func(string) (string, error) { return answer, nil }
	t.Cleanup(func() { openFileDialog = was })
	tt := certForm(a, &d, &disabled)
	choose := func(button string) {
		t.Helper()
		tt.Frame()
		if err := tt.Click(button); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, tt, func() bool { return a.filePick.ch == nil })
		tt.Frame()
	}
	choose(msgChooseFileFor(msgClientKey()))
	if d.keyFile != "" {
		t.Errorf("取消却填了 %q", d.keyFile)
	}
	answer = "/k/client.key"
	choose(msgChooseFileFor(msgClientKey()))
	if d.keyFile != answer || d.certFile != "" || d.caFile != "" {
		t.Fatalf("证书 %q 私钥 %q CA %q", d.certFile, d.keyFile, d.caFile)
	}
	answer = "/k/other.key"
	choose(msgReplaceFile(msgClientKey()))
	if d.keyFile != answer {
		t.Errorf("更换后是 %q", d.keyFile)
	}
	if err := tt.Click(msgRemoveFile(msgClientKey())); err != nil {
		t.Fatal(err)
	}
	if d.keyFile != "" {
		t.Errorf("移除后还是 %q", d.keyFile)
	}
}

// 对话框开着时那一项不见了（切了页）：选的不能留着，等它再出现时填进去。
func TestLateFilePickIsDropped(t *testing.T) {
	a := &app{}
	a.filePick.ch = make(chan string, 1)
	a.filePick.key = "t-key"
	a.filePick.ch <- "/late.key"
	a.drainFilePick() // 这一帧没有画那一项
	a.drainFilePick()
	if _, ok := a.takeFilePick("t-key"); ok {
		t.Error("过期的选择还在")
	}
}

// 选错了当场说，不等连接时才报错。
func TestFileFieldSaysWhatIsWrong(t *testing.T) {
	dir := t.TempDir()
	cert := filepath.Join(dir, "client.crt")
	if err := os.WriteFile(cert, []byte("-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	a, d, disabled := &app{}, certDraft(), false
	d.certFile = cert
	d.keyFile = filepath.Join(dir, "gone.key")
	tt := certForm(a, &d, &disabled)
	tt.Frame()
	shoot(t, tt, "cert-wrong")
	// 目录再长也先让文件名写全。
	alone := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Children(func() { ui.Text(c, "gone.key").FontSize(a.t().Text.Body).PaddingX(4) })
	}, 640, 40)
	alone.Frame()
	full, _ := alone.Find("gone.key")
	if name, _ := tt.Find("gone.key"); name.W < full.W-0.01 {
		t.Errorf("文件名被截成 %v 宽，写全要 %v", name.W, full.W)
	}
	want := mqttx.CheckTLSFiles(config.TLSParams{CertFile: d.certFile, KeyFile: d.keyFile})
	if want.Cert == "" || want.Key == "" || !tt.HasText(want.Cert) || !tt.HasText(want.Key) {
		t.Errorf("%+v 没写出来: %q", want, tt.Texts())
	}
	// 文件在外面补上了：下一帧就不再说找不到。
	if err := os.WriteFile(d.keyFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText(want.Key) {
		t.Error("文件已经在了，还说找不到")
	}
}
