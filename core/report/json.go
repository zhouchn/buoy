package report

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"sort"
	"unicode/utf8"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/message"
)

// ---------------------------------------------------------------------------
// JSON wire types (stable, sorted output)
// ---------------------------------------------------------------------------

type jsonReport struct {
	StartedAt   string           `json:"started_at"`
	ElapsedMs   int64            `json:"elapsed_ms"`
	Cases       []jsonCaseRun    `json:"cases"`
	Summary     jsonSummary      `json:"summary"`
	Divergences []jsonDivergence `json:"divergences"`
}

type jsonCaseRun struct {
	EnvID      string            `json:"env_id"`
	EnvName    string            `json:"env_name,omitempty"`
	Labels     map[string]string `json:"labels,omitempty"`
	CaseID     string            `json:"case_id"`
	Client     string            `json:"client"`
	ClientName string            `json:"client_name,omitempty"`
	Role       string            `json:"role,omitempty"`
	Connection jsonConnResult    `json:"connection"`
	Steps      []jsonStepRun     `json:"steps"`
	Status     string            `json:"status"`
	ElapsedMs  int64             `json:"elapsed_ms"`
	Note       string            `json:"note,omitempty"`
}

type jsonConnResult struct {
	// dialed 不许带 omitempty：持久化格式里「字段缺席」和「字段为 false」
	// 不是同一件事。缺席意味着这份存档根本不知道拨没拨号（本字段之前写的
	// 旧档），false 意味着它知道而且确实没拨——历史报告重建泳道时，前者只能
	// 承认不知道，后者可以放心铺满整条轴。param_set_id 同一裁决。
	Dialed     bool   `json:"dialed"`
	Connected  bool   `json:"connected"`
	Subscribed bool   `json:"subscribed"`
	ElapsedMs  int64  `json:"elapsed_ms"`
	Status     string `json:"status"`
	Error      string `json:"error,omitempty"`
	Detail     string `json:"detail,omitempty"`
}

type jsonStepRun struct {
	Name               string             `json:"name"`
	Sent               *jsonMessage       `json:"sent,omitempty"`
	Received           *jsonMessage       `json:"received,omitempty"`
	Assertions         []jsonAssertResult `json:"assertions"`
	ElapsedMs          int64              `json:"elapsed_ms"`
	Status             string             `json:"status"`
	Error              string             `json:"error,omitempty"`
	Detail             string             `json:"detail,omitempty"`
	SkippedUndecodable int                `json:"skipped_undecodable,omitempty"`
}

type jsonMessage struct {
	Topic string `json:"topic"`
	Body  any    `json:"body,omitempty"`
	// Raw 是响应原文。规范 §5.4 要求失败时呈现响应原文，§5.5 要求原始字节
	// 视图始终可看。解不开的消息会被验证器跳过、Body 为空，那一刻恰恰是最
	// 需要原始字节的时候。
	Raw         string            `json:"raw,omitempty"`
	RawEncoding string            `json:"raw_encoding,omitempty"` // "text" | "base64"
	Properties  map[string]string `json:"properties,omitempty"`
}

type jsonAssertResult struct {
	Path     string `json:"path,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Passed   bool   `json:"passed"`
	Expected string `json:"expected,omitempty"`
	Actual   string `json:"actual,omitempty"`
	Message  string `json:"message"`
}

type jsonSummary struct {
	Total    int `json:"total"`
	Passed   int `json:"passed"`
	Failed   int `json:"failed"`
	TimedOut int `json:"timed_out"`
	Errored  int `json:"errored"`
	Blocked  int `json:"blocked"`
}

type jsonDivergence struct {
	CaseID string `json:"case_id"`
	// Client 在按角色得出的差异里是空串：各环境用的客户端不同，去 cases 里查。
	Client        string   `json:"client"`
	Role          string   `json:"role,omitempty"`
	StepIndex     int      `json:"step_index"`
	StepName      string   `json:"step_name,omitempty"`
	FailedTargets []string `json:"failed_targets"`
	PassedTargets []string `json:"passed_targets"`
	Summary       string   `json:"summary"`
}

// WriteJSON writes a structured JSON report to w. The output is
// deterministic: cases are sorted by (target_id, case_id, param_set_id) and
// the JSON is indented for readability. 客户端必须进排序键——同一
// (target_id, case_id) 现在有 N 行，少一维排序就不稳定。
func WriteJSON(w io.Writer, rep engine.RunReport, div []Divergence) error {
	// Sort cases for stable output.
	cases := make([]engine.CaseRun, len(rep.Cases))
	copy(cases, rep.Cases)
	sort.Slice(cases, func(i, j int) bool {
		if cases[i].EnvID != cases[j].EnvID {
			return cases[i].EnvID < cases[j].EnvID
		}
		if cases[i].CaseID != cases[j].CaseID {
			return cases[i].CaseID < cases[j].CaseID
		}
		return cases[i].Client < cases[j].Client
	})

	jr := jsonReport{
		StartedAt:   rep.StartedAt.UTC().Format("2006-01-02T15:04:05Z"),
		ElapsedMs:   rep.Elapsed.Milliseconds(),
		Cases:       make([]jsonCaseRun, len(cases)),
		Summary:     toJSONSummary(rep.Summary),
		Divergences: toJSONDivergences(div),
	}

	for i, c := range cases {
		jr.Cases[i] = toJSONCaseRun(c)
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(jr)
}

func toJSONCaseRun(c engine.CaseRun) jsonCaseRun {
	steps := make([]jsonStepRun, len(c.Steps))
	for i, s := range c.Steps {
		steps[i] = toJSONStepRun(s)
	}
	return jsonCaseRun{
		EnvID:      c.EnvID,
		EnvName:    c.EnvName,
		Labels:     c.EnvLabels,
		CaseID:     c.CaseID,
		Client:     c.Client,
		ClientName: c.ClientName,
		Role:       c.ClientRole,
		Connection: jsonConnResult{
			Dialed:     c.Connection.Dialed,
			Connected:  c.Connection.Connected,
			Subscribed: c.Connection.Subscribed,
			ElapsedMs:  c.Connection.Elapsed.Milliseconds(),
			Status:     string(c.Connection.Status),
			Error:      c.Connection.Error,
			Detail:     c.Connection.Detail,
		},
		Steps:     steps,
		Status:    string(c.Status),
		ElapsedMs: c.Elapsed.Milliseconds(),
		Note:      c.Note,
	}
}

func toJSONStepRun(s engine.StepRun) jsonStepRun {
	assertions := make([]jsonAssertResult, len(s.Assertions))
	for i, a := range s.Assertions {
		assertions[i] = jsonAssertResult{
			Path:     a.Assertion.Path,
			Kind:     string(a.Assertion.Kind),
			Passed:   a.Passed,
			Expected: a.Expected,
			Actual:   a.Actual,
			Message:  a.Message,
		}
	}
	return jsonStepRun{
		Name:               s.Name,
		Sent:               toJSONMessage(s.Sent),
		Received:           toJSONMessage(s.Received),
		Assertions:         assertions,
		ElapsedMs:          s.Elapsed.Milliseconds(),
		Status:             string(s.Status),
		Error:              s.Error,
		Detail:             s.Detail,
		SkippedUndecodable: s.SkippedUndecodable,
	}
}

func toJSONMessage(m *message.Message) *jsonMessage {
	if m == nil {
		return nil
	}
	jm := &jsonMessage{
		Topic:      m.Topic,
		Body:       m.Body,
		Properties: m.Properties,
	}
	if len(m.Raw) > 0 {
		// 能当文本看就当文本看；否则 base64，并在字段里写明是哪一种，
		// 读的人不用猜。
		if utf8.Valid(m.Raw) {
			jm.Raw = string(m.Raw)
			jm.RawEncoding = "text"
		} else {
			jm.Raw = base64.StdEncoding.EncodeToString(m.Raw)
			jm.RawEncoding = "base64"
		}
	}
	return jm
}

func toJSONSummary(s engine.Summary) jsonSummary {
	return jsonSummary{
		Total:    s.Total,
		Passed:   s.Passed,
		Failed:   s.Failed,
		TimedOut: s.TimedOut,
		Errored:  s.Errored,
		Blocked:  s.Blocked,
	}
}

func toJSONDivergences(divs []Divergence) []jsonDivergence {
	out := make([]jsonDivergence, len(divs))
	for i, d := range divs {
		out[i] = jsonDivergence{
			CaseID:        d.CaseID,
			Client:        d.Client,
			Role:          d.Role,
			StepIndex:     d.StepIndex,
			StepName:      d.StepName,
			FailedTargets: ids(d.Failed),
			PassedTargets: ids(d.Passed),
			Summary:       d.Summary,
		}
	}
	return out
}
