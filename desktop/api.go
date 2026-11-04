package main

import (
	"fmt"
	"path/filepath"
	"sync"

	"github.com/morn/buoy/core/creds"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgNoWorkspace() string {
	return "请先打开一个工作区"
}

func msgCaseNotFound(id string) string {
	return fmt.Sprintf("用例 %q 不存在", id)
}

func msgTargetNotFoundRun(id string) string {
	return fmt.Sprintf("目标 %q 不存在", id)
}

func msgRequiredInputMissing(label string) string {
	return fmt.Sprintf("必填参数 %q 未填写", label)
}

func msgProtectedNotUnlocked() string {
	return "选中的目标包含受保护环境，请先解锁再运行"
}

func msgCredAliasMissing() string {
	return "凭证别名不能为空"
}

func msgCredUserMissing() string {
	return "用户名不能为空"
}

func msgCredPassMissing() string {
	return "密码不能为空"
}

func msgNoCredWriter() string {
	return "当前不支持写入凭证"
}

func msgCredSetFailed(alias string) string {
	return fmt.Sprintf("保存凭证 %q 失败", alias)
}

// ---------------------------------------------------------------------------
// View types — all fields carry json tags for mygo generate.
// ---------------------------------------------------------------------------

// TargetView is the frontend-facing snapshot of a single target.
type TargetView struct {
	ID        string            `json:"id"`
	Labels    map[string]string `json:"labels"`
	Protected bool              `json:"protected"`
	CredAlias string            `json:"credAlias"`
	CredReady bool              `json:"credReady"`
}

// InputView is the frontend-facing snapshot of a single case input.
type InputView struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Default     string `json:"default"`
	Required    bool   `json:"required"`
}

// CaseView is the frontend-facing snapshot of a single test case.
type CaseView struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	SuiteName   string      `json:"suiteName"`
	Inputs      []InputView `json:"inputs"`
}

// SuiteView is the frontend-facing snapshot of a single suite.
type SuiteView struct {
	Name      string `json:"name"`
	CaseCount int    `json:"caseCount"`
}

// WorkspaceView is the frontend-facing snapshot returned by API.Open.
type WorkspaceView struct {
	Name     string       `json:"name"`
	Dir      string       `json:"dir"`
	Targets  []TargetView `json:"targets"`
	Suites   []SuiteView  `json:"suites"`
	Cases    []CaseView   `json:"cases"`
	Warnings []string     `json:"warnings"`
}

// API is the binding surface exposed to the frontend via mygo.Bind.
type API struct {
	mu         sync.Mutex
	ws         *Workspace
	recent     []string
	creds      creds.Store
	credWriter creds.Writer
}

// Open loads a workspace directory and returns a view for the frontend.
func (a *API) Open(dir string) WorkspaceView {
	ws, warnings, err := OpenWorkspace(dir)
	if err != nil {
		return WorkspaceView{
			Name:     filepath.Base(dir),
			Dir:      dir,
			Warnings: []string{err.Error()},
		}
	}

	a.mu.Lock()
	a.ws = ws
	a.addRecent(dir)
	a.mu.Unlock()

	return a.buildView(ws, warnings)
}

// Run validates the run parameters. It does NOT execute anything — actual
// execution and progress streaming belong to the next task.
func (a *API) Run(caseIDs []string, targetIDs []string, inputs map[string]string, unlock bool) error {
	a.mu.Lock()
	ws := a.ws
	a.mu.Unlock()

	if ws == nil {
		return fmt.Errorf("%s", msgNoWorkspace())
	}

	// Validate case IDs.
	for _, cid := range caseIDs {
		if !ws.HasCase(cid) {
			return fmt.Errorf("%s", msgCaseNotFound(cid))
		}
	}

	// Validate target IDs.
	for _, tid := range targetIDs {
		t, ok := ws.Cfg.Target(tid)
		if !ok {
			return fmt.Errorf("%s", msgTargetNotFoundRun(tid))
		}
		// Check protected targets require unlock.
		if t.Protected && !unlock {
			return fmt.Errorf("%s", msgProtectedNotUnlocked())
		}
	}

	// Validate required inputs for selected cases.
	for _, cid := range caseIDs {
		c, _ := ws.FindCase(cid)
		for _, inp := range c.Inputs {
			if inp.Required {
				v, ok := inputs[inp.Name]
				if !ok || v == "" {
					if inp.Default == "" {
						return fmt.Errorf("%s", msgRequiredInputMissing(inp.Label))
					}
				}
			}
		}
	}

	return nil
}

// SetCredential stores a credential in the writable backend.
func (a *API) SetCredential(alias string, username string, password string) error {
	if alias == "" {
		return fmt.Errorf("%s", msgCredAliasMissing())
	}
	if username == "" {
		return fmt.Errorf("%s", msgCredUserMissing())
	}
	if password == "" {
		return fmt.Errorf("%s", msgCredPassMissing())
	}

	a.mu.Lock()
	w := a.credWriter
	a.mu.Unlock()

	if w == nil {
		return fmt.Errorf("%s", msgNoCredWriter())
	}

	if err := w.Set(alias, creds.Credential{Username: username, Password: password}); err != nil {
		return fmt.Errorf("%s", msgCredSetFailed(alias))
	}
	return nil
}

// CheckCredential returns true if the given alias can be resolved.
func (a *API) CheckCredential(alias string) bool {
	a.mu.Lock()
	s := a.creds
	a.mu.Unlock()

	if s == nil || alias == "" {
		return false
	}
	_, err := s.Resolve(alias)
	return err == nil
}

// Recent returns the list of recently opened workspace directories.
func (a *API) Recent() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]string, len(a.recent))
	copy(out, a.recent)
	return out
}

// addRecent adds dir to the front of the recent list, deduplicating.
// Caller must hold a.mu.
func (a *API) addRecent(dir string) {
	filtered := make([]string, 0, len(a.recent)+1)
	filtered = append(filtered, dir)
	for _, d := range a.recent {
		if d != dir {
			filtered = append(filtered, d)
		}
	}
	const maxRecent = 10
	if len(filtered) > maxRecent {
		filtered = filtered[:maxRecent]
	}
	a.recent = filtered
}

func (a *API) buildView(ws *Workspace, warnings []string) WorkspaceView {
	targets := make([]TargetView, len(ws.Cfg.Targets))
	for i, t := range ws.Cfg.Targets {
		credReady := true
		if t.Broker.CredentialRef != "" {
			credReady = a.CheckCredential(t.Broker.CredentialRef)
		}
		targets[i] = TargetView{
			ID:        t.ID,
			Labels:    t.Labels,
			Protected: t.Protected,
			CredAlias: t.Broker.CredentialRef,
			CredReady: credReady,
		}
	}

	suites := make([]SuiteView, len(ws.Suites))
	for i, s := range ws.Suites {
		suites[i] = SuiteView{Name: s.Name, CaseCount: len(s.Cases)}
	}

	var cases []CaseView
	for _, s := range ws.Suites {
		for _, c := range s.Cases {
			inputs := make([]InputView, len(c.Inputs))
			for j, inp := range c.Inputs {
				inputs[j] = InputView{
					Name:        inp.Name,
					Label:       inp.Label,
					Description: inp.Description,
					Default:     inp.Default,
					Required:    inp.Required,
				}
			}
			if inputs == nil {
				inputs = []InputView{}
			}
			cases = append(cases, CaseView{
				ID:          c.ID,
				Name:        c.Name,
				Description: c.Description,
				SuiteName:   s.Name,
				Inputs:      inputs,
			})
		}
	}
	if cases == nil {
		cases = []CaseView{}
	}

	if warnings == nil {
		warnings = []string{}
	}

	return WorkspaceView{
		Name:     filepath.Base(ws.Dir),
		Dir:      ws.Dir,
		Targets:  targets,
		Suites:   suites,
		Cases:    cases,
		Warnings: warnings,
	}
}
