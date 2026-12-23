package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/session"
)

func formatsApp(t *testing.T, fs ...config.TopicFormat) *app {
	t.Helper()
	return &app{lib: &Library{Dir: t.TempDir(), Cfg: &config.Config{TopicFormats: fs}}}
}

// 发送框的格式：手选的只对选它时的主题算数，换了主题回到规则；没有规则就是 text。
func TestPubFormatFollowsRuleUnlessChosenForThisTopic(t *testing.T) {
	a := formatsApp(t, config.TopicFormat{Topic: "dev/+/cmd", Codec: "hex"})
	s := &connSession{pubTopic: "dev/SN1/cmd", pubBody: "70 6f"}

	if f := a.pubFormat(s); f.codec != "hex" || f.rule.Topic != "dev/+/cmd" || f.chosen {
		t.Errorf("by rule: %+v", f)
	}
	if raw, err := a.encodePub(s); err != nil || string(raw) != "po" {
		t.Errorf("encodePub = %q, %v; want the hex decoded", raw, err)
	}

	s.choosePubFormat("text")
	if f := a.pubFormat(s); f.codec != "text" || !f.chosen {
		t.Errorf("chosen: %+v", f)
	}
	s.pubTopic = "dev/SN2/cmd"
	if f := a.pubFormat(s); f.codec != "hex" || f.chosen {
		t.Errorf("another topic goes back to the rule: %+v", f)
	}

	s.pubTopic, s.pubBody = "other", "hello"
	if f := a.pubFormat(s); f.codec != "text" || f.chosen {
		t.Errorf("no rule: %+v", f)
	}
	if raw, err := a.encodePub(s); err != nil || string(raw) != "hello" {
		t.Errorf("no rule sends as written: %q, %v", raw, err)
	}

	s.pubTopic, s.pubBody = "dev/SN1/cmd", "zz"
	if f := a.pubFormat(s); f.codec != "text" || !f.chosen {
		t.Errorf("back on the topic it was chosen for, the choice holds: %+v", f)
	}
	s.choosePubFormat("")
	if _, err := a.encodePub(s); err == nil {
		t.Error("bad hex must not encode")
	}
}

// 「设为默认」：匹配到规则就改那一条；没有就为这个主题新建一条，放最前面，
// 免得被后面更宽的规则抢先。
func TestWithTopicDefault(t *testing.T) {
	fs := []config.TopicFormat{{Topic: "dev/+/cmd", Codec: "hex"}, {Topic: "#", Codec: "json"}}

	got := withTopicDefault(fs, "dev/SN1/cmd", "base64")
	if len(got) != 2 || got[0] != (config.TopicFormat{Topic: "dev/+/cmd", Codec: "base64"}) {
		t.Errorf("changes the matching rule: %+v", got)
	}
	if fs[0].Codec != "hex" {
		t.Error("must not change the slice it was given")
	}

	got = withTopicDefault(fs[:1], "x/y", "text")
	if len(got) != 2 || got[0] != (config.TopicFormat{Topic: "x/y", Codec: "text"}) {
		t.Errorf("adds the exact topic in front: %+v", got)
	}

	got = withoutTopicFormat(fs, "dev/+/cmd")
	if len(got) != 1 || got[0].Topic != "#" {
		t.Errorf("withoutTopicFormat: %+v", got)
	}
}

// 规则存下来，已经收到的消息按新规则重新显示。
func TestSaveTopicFormatsRedecodesStreams(t *testing.T) {
	a := formatsApp(t)
	a.conn.ensure()
	s := &connSession{stream: session.NewStream(10)}
	a.conn.sessions["c1"] = s
	a.attachDecoder(s.stream)
	s.stream.Apply(session.Event{Kind: session.EvReceived, Msg: &message.Message{Topic: "dev/1/raw", Raw: []byte("po"), At: time.Now()}})
	if got := s.stream.Records()[0].View.As; got != "text" {
		t.Fatalf("before any rule: As = %q, want text", got)
	}

	if err := a.saveTopicFormats([]config.TopicFormat{{Topic: "dev/+/raw", Codec: "hex"}}); err != nil {
		t.Fatalf("save: %v", err)
	}
	if r := s.stream.Records()[0].View; r.As != "hex" || r.Line != "70 6f" {
		t.Errorf("after the rule: %+v", r)
	}
	reread, err := config.LoadDir(a.lib.Dir)
	if err != nil || reread.CodecFor("dev/1/raw") != "hex" {
		t.Errorf("saved to disk: %v, %+v", err, reread)
	}
}

// shoot saves tt's frame as name.png under $BUOY_SHOTS, when it is set: for
// looking at the screen, not for asserting on it.
func shoot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("BUOY_SHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

// 工作台整条路：发送框按主题的规则编码，消息流按规则显示，详情说出规则
// 来源；编不出来的不让发，原因写在框里。
func TestWorkbenchFollowsTopicFormats(t *testing.T) {
	a, tt := connectApp(t, "预发 欧洲")
	a.lib.Dir = t.TempDir()
	a.lib.Cfg.TopicFormats = []config.TopicFormat{{Topic: "dev/+/cmd", Codec: "hex"}}
	a.conn.loadedDir = a.lib.Dir // 留着种子连接，不从空目录读 workbench.yaml
	connectNow(t, a, tt)
	subscribeNow(t, a, tt, "dev/#")
	m := a.conn.cur()

	m.pubBody = "70 6f 6e 67"
	seq := publishNow(t, a, tt, "dev/SN1/cmd")
	if r, _ := m.stream.Get(seq); string(r.Raw) != "pong" {
		t.Fatalf("sent %q, want the hex decoded", r.Raw)
	}
	waitUntil(t, tt, func() bool { return len(m.stream.Records()) >= 2 })
	got := m.stream.Records()[1]
	if got.Dir != session.Received || got.View.Line != "70 6f 6e 67" {
		t.Errorf("received shown as %+v, want hex by the rule", got.View)
	}
	if !tt.HasText("Hex") || !tt.HasText("规则") {
		t.Errorf("composer chip should say Hex · 规则; texts %q", tt.Texts())
	}

	m.msgSel = got.Seq
	tt.Frame()
	if !tt.HasText("来自规则 dev/+/cmd") || !tt.HasText("按规则 · Hex") {
		t.Errorf("detail should name the rule; texts %q", tt.Texts())
	}
	shoot(t, tt, "1-rule")

	m.viewAs = "text"
	tt.Frame()
	if !tt.HasText("pong") {
		t.Errorf("显示为 Text should show pong; texts %q", tt.Texts())
	}
	shoot(t, tt, "2-view-as-text")

	m.pubBody = "70 6f 6"
	tt.Frame()
	n := len(m.stream.Records())
	a.publish(time.Now())
	if len(m.stream.Records()) != n {
		t.Error("bad hex was sent")
	}
	shoot(t, tt, "3-bad-hex")

	if err := tt.Click("Hex"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	shoot(t, tt, "4-menu")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// 没有规则的主题：默认就是 Text，菜单里没有另一个「原样」。
	// 先收起详情，免得点到它的「显示为」。
	m.msgSel, m.viewAs = 0, ""
	m.pubTopic, m.pubBody = "other", "hello"
	tt.Frame()
	if err := tt.Click("Text"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Base64") || tt.HasText("原样") || tt.HasText("按规则 · Hex") {
		t.Errorf("menu without a rule; texts %q", tt.Texts())
	}
	shoot(t, tt, "5-menu-no-rule")
}
