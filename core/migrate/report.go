package migrate

import (
	"fmt"
	"strings"
)

// Report is what the conversion did, for the person whose data it was.
type Report struct {
	Endpoints, Clients int
	// Merged names each endpoint several environments or connections share.
	Merged []string
	// TagConflicts names environments that shared an endpoint with labels
	// different from the ones it kept.
	TagConflicts []string
	// MissingPasswords names clients with a user name whose password was
	// nowhere to be found: they need one entered.
	MissingPasswords []string
	// SplitProtected names addresses that became two endpoints, one
	// protected and one not.
	SplitProtected []string
	// EnvVars pairs each old password variable with the one that gives the
	// same password now: {old, new}.
	EnvVars [][2]string
}

// Text is r for a person to read.
func (r Report) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "连接配置已转换：%d 个接入点，%d 个客户端。\n", r.Endpoints, r.Clients)
	section := func(title string, lines []string) {
		if len(lines) == 0 {
			return
		}
		fmt.Fprintf(&b, "\n%s\n", title)
		for _, l := range lines {
			fmt.Fprintf(&b, "  - %s\n", l)
		}
	}
	section("合并到同一个接入点的：", r.Merged)
	section("拆开的地址：", r.SplitProtected)
	section("标签冲突：", r.TagConflicts)
	section("需要重新输入密码的：", r.MissingPasswords)
	var vars []string
	for _, p := range r.EnvVars {
		vars = append(vars, p[0]+" → "+p[1])
	}
	section("CI 里的密码环境变量改名为：", vars)
	return b.String()
}
