package main

import (
	"errors"
	"testing"

	"github.com/morn/buoy/core/config"
)

// validClient is a draft client() takes, for tests to break one field of.
func validClient() connDraft { return draftOfClient(config.Client{ID: "x"}) }

func fieldOf(err error) string {
	var fe fieldError
	errors.As(err, &fe)
	return fe.field
}

// 「更多设置」每一组的输入都不宽过别的输入框。文件框没有名字，看框里最右边
// 的那句提示。
func TestAdvancedInputsAlignWithFields(t *testing.T) {
	for g, names := range map[connGroup][]string{
		groupTLS: {".crt、.pem", ".key、.pem"}, groupWill: {msgWillPayload()}, groupProps: {msgUserProps()},
	} {
		a := catalogApp(t, listCfg())
		a.openClient("us")
		a.catalog.cl.group = g
		tt := catalogTester(a)
		tt.Frame()
		field, _ := tt.Find(msgPickEndpoints()) // 同一列、同样宽的框
		for _, n := range names {
			b, ok := tt.Find(n)
			if right := b.X + b.W; !ok || right > field.X+connFieldW+0.5 {
				t.Errorf("%s · %s 到 %v 才结束，输入框到 %v", g.name(), n, right, field.X+connFieldW)
			}
		}
		shoot(t, tt, "adv-"+itoa(int(g)))
	}
}

// 0 不是「没填」：Keep Alive 填 0 曾悄悄按默认 30 连，Receive Max 的 0 协议不许。
func TestZeroIsNotSilentlyTheDefault(t *testing.T) {
	for field, set := range map[string]func(*connDraft){
		"session.keepAliveSec": func(d *connDraft) { d.keepAlive = "0" },
		"session.receiveMax":   func(d *connDraft) { d.receiveMax = "0" },
	} {
		d := validClient()
		set(&d)
		if _, _, err := d.client(config.Client{}); fieldOf(err) != field {
			t.Errorf("%s 填 0: %v", field, err)
		}
	}
	d := validClient()
	d.expiry, d.maxPacket, d.topicAliasMax = "0", "0", "0" // 这几个的 0 就是默认
	if _, _, err := d.client(config.Client{}); err != nil {
		t.Error(err)
	}
}

// 填了遗嘱的附加项却没写主题：说出来，不能存完就没了〔2026-12-24 使用者决定〕。
func TestWillWithoutTopicIsAnError(t *testing.T) {
	for name, set := range map[string]func(*connDraft){
		"Will Delay": func(d *connDraft) { d.willDelay = "5" }, "Message Expiry": func(d *connDraft) { d.willExpiry = "5" },
		"Content-Type":   func(d *connDraft) { d.willContentType = "a/b" },
		"Response Topic": func(d *connDraft) { d.willResponse = "r" }, "Correlation": func(d *connDraft) { d.willCorrel = "c" },
	} {
		d := validClient()
		set(&d)
		if !groupWill.set(d) {
			t.Errorf("填了%s，按钮上没写已设", name)
		}
		if _, _, err := d.client(config.Client{}); fieldOf(err) != "will.topic" {
			t.Errorf("只填了%s: %v", name, err)
		}
		d.protocol = 0 // 3.1.1 下这些项不显示，不能拿它们报错
		if cl, _, err := d.client(config.Client{}); err != nil || cl.Will != nil || groupWill.set(d) {
			t.Errorf("3.1.1 下 %s: %v %+v", name, err, cl.Will)
		}
	}
}

func TestUserPropertyNeedsEquals(t *testing.T) {
	for _, bad := range []string{"abc", "a=1\n=2"} {
		d := validClient()
		d.userProps = bad
		if _, _, err := d.client(config.Client{}); fieldOf(err) != "v5.userProperties" {
			t.Errorf("%q: %v", bad, err)
		}
		d.protocol = 0
		if _, _, err := d.client(config.Client{}); err != nil {
			t.Errorf("3.1.1 下不显示，不该报错: %v", err)
		}
	}
	d := validClient()
	d.userProps = "a=1\n\nb=\na=x=y"
	cl, _, err := d.client(config.Client{})
	if err != nil || len(cl.V5.UserProperties) != 3 || cl.V5.UserProperties[2].Value != "x=y" {
		t.Errorf("%v %+v", err, cl.V5)
	}
}
