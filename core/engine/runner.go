package engine

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/codec"
	"github.com/morn/buoy/core/config"
	"github.com/morn/buoy/core/creds"
	"github.com/morn/buoy/core/message"
	"github.com/morn/buoy/core/mqttx"
	"github.com/morn/buoy/core/paramset"
	"github.com/morn/buoy/core/suite"
	"github.com/morn/buoy/core/vars"
	"github.com/morn/buoy/core/verify"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
//
// 这些字符串会原样出现在桌面端的详情面板和泳道上，受众是 QA，不是开发者。
// 因此它们分两层：msgXxx 给的是一句读得懂的结论，detailXxx 给的是技术细节，
// 后者只出现在界面的「详细信息」折叠里（以及面向开发者的 CLI 输出）。
//
// 协议名词（地址模板、payload、订阅、correlation-data）和 CLI 参数只允许出现在
// detailXxx 里，绝不进入 Error。msgCancelled 就是按这个标准写的。
// ---------------------------------------------------------------------------

func msgProtocolPrecheck(caseID, stepName, targetID string) string {
	return fmt.Sprintf(
		"用例 %s 步骤 %q 需要的应答方式，目标 %s 不支持",
		caseID, stepName, targetID,
	)
}

func detailProtocolPrecheck(protocol string) string {
	return fmt.Sprintf("目标协议为 %s，该协议没有 correlation-data", protocol)
}

func msgCredResolve(targetID, alias string) string {
	return fmt.Sprintf("目标 %s 的凭证 %q 读取失败", targetID, alias)
}

func msgDial(targetID string) string {
	return fmt.Sprintf("目标 %s 连接失败", targetID)
}

func msgSubscribe(targetID string) string {
	return fmt.Sprintf("目标 %s 已连接，但无法开始接收回应", targetID)
}

func detailSubscribe(topic string) string {
	return fmt.Sprintf("订阅 %s 失败", topic)
}

func msgRenderTopic(caseID, stepName string) string {
	return fmt.Sprintf("用例 %s 步骤 %q 的发送地址填写有误", caseID, stepName)
}

func msgRenderPayload(caseID, stepName string) string {
	return fmt.Sprintf("用例 %s 步骤 %q 的发送内容填写有误", caseID, stepName)
}

func msgEncode(caseID, stepName string) string {
	return fmt.Sprintf("用例 %s 步骤 %q 的发送内容无法编码", caseID, stepName)
}

func msgPublish(caseID, stepName string) string {
	return fmt.Sprintf("用例 %s 步骤 %q 发送失败", caseID, stepName)
}

func msgVerify(caseID, stepName string) string {
	return fmt.Sprintf("用例 %s 步骤 %q 等待回应时出错", caseID, stepName)
}

func msgGetVerifier(caseID, stepName string) string {
	return fmt.Sprintf("用例 %s 步骤 %q 的等待方式不可用", caseID, stepName)
}

func msgGetCodec(caseID, stepName string) string {
	return fmt.Sprintf("用例 %s 步骤 %q 的编码方式不可用", caseID, stepName)
}

func msgRenderWaitTopic(caseID, stepName string) string {
	return fmt.Sprintf("用例 %s 步骤 %q 的接收地址填写有误", caseID, stepName)
}

func msgAssert(caseID, stepName, targetID string) string {
	return fmt.Sprintf("用例 %s 步骤 %q 在目标 %s 上断言求值失败", caseID, stepName, targetID)
}

func msgTimeout(caseID, stepName, targetID string, timeout time.Duration) string {
	return fmt.Sprintf(
		"用例 %s 步骤 %q 在目标 %s 上等待回应超时（%v 内没有收到响应）",
		caseID, stepName, targetID, timeout,
	)
}

// detailWaitAddress 是超时那条结论的技术细节：具体在等哪个地址。
func detailWaitAddress(topic string) string {
	return fmt.Sprintf("等待地址：%s", topic)
}

func msgInputResolve(caseID string, err error) string {
	return fmt.Sprintf("用例 %s 参数校验失败: %v", caseID, err)
}

func msgTargetNotFound(id string) string {
	return fmt.Sprintf("目标 %s 未在配置中找到", id)
}

func msgTargetBlocked(targetID, caseID string) string {
	return fmt.Sprintf("目标 %s 受保护，用例 %s 未执行（需先解锁该目标）", targetID, caseID)
}

func msgCheckDial(targetID string, err error) string {
	return fmt.Sprintf("目标 %s 健康检查连接失败: %v", targetID, err)
}

func msgCheckCredResolve(targetID, alias string, err error) string {
	return fmt.Sprintf("目标 %s 健康检查解析凭证 %q 失败: %v", targetID, alias, err)
}

func msgCancelled(caseID, stepName string) string {
	return fmt.Sprintf("用例 %s 步骤 %q 被用户取消", caseID, stepName)
}

func msgTargetPanic(targetID string, rv any) string {
	return fmt.Sprintf("目标 %s 执行时发生内部错误: %v", targetID, rv)
}

// Runner executes test cases against MQTT targets.
type Runner struct {
	Cfg   *config.Config
	Creds creds.Store
}

// resolveTimeout returns the effective timeout for a wait step, applying
// the three-level override chain: step > target > config default.
func resolveTimeout(w suite.Wait, t config.Target, def time.Duration) time.Duration {
	if w.TimeoutMS != nil {
		return time.Duration(*w.TimeoutMS) * time.Millisecond
	}
	return t.Timeout(def)
}

// targetEnv builds the {{env.*}} map for one target: the process environment
// as a base, overlaid with that target's own vars.
//
// 目标自己的 vars 优先于进程环境变量：用例作者在配置文件里按格写下的期望值
// 是显式意图，不该被 CI 机器上碰巧同名的环境变量悄悄改写；同时保留进程环境
// 作为兜底，CI 仍然可以注入没有写死在配置里的值。
func targetEnv(t config.Target) map[string]string {
	env := envMap()
	for k, v := range t.Vars {
		env[k] = v
	}
	return env
}

// connError builds a CaseRun with a connection-layer error and empty Steps.
// errMsg is the conclusion the user reads; detail is the technical text that
// only the "详细信息" fold (and the CLI) shows.
func connError(t config.Target, caseID string, start time.Time, errMsg, detail string) CaseRun {
	targetID := t.ID
	return CaseRun{
		TargetID:     targetID,
		TargetLabels: t.Labels,
		CaseID:       caseID,
		Connection: ConnResult{
			TargetID: targetID,
			Status:   Error,
			Elapsed:  time.Since(start),
			Error:    errMsg,
			Detail:   detail,
		},
		Status:  Error,
		Elapsed: time.Since(start),
	}
}

// RunCase executes a single case against a target and returns the structured
// result. It runs exactly one cell, so it takes a plain input map rather than
// a parameter set — the 用例 × 目标 × 参数集 三维展开归 Run。
func (r *Runner) RunCase(ctx context.Context, t config.Target, c suite.Case, inputs map[string]string) CaseRun {
	return r.runCase(ctx, t, c, paramset.Set{Values: inputs}, nil)
}

// runCase is RunCase plus the progress event stream. The exported signature is
// kept emitter-free: a caller that only wants the result should not have to
// know the stream exists. A nil emitter emits nothing.
//
// set 是这一格的参数集：实际输入取 set.For(c.ID)（参数集全局值 + 用例级覆盖），
// 默认值填充与必填检查仍由 suite 的 ResolveInputs 完成。
func (r *Runner) runCase(ctx context.Context, t config.Target, c suite.Case, set paramset.Set, em *emitter) CaseRun {
	start := time.Now()
	defaultTimeout := time.Duration(r.Cfg.DefaultTimeoutMS) * time.Millisecond

	// --- Protocol pre-check (cheapest, earliest fail) ---
	if err := ProtocolPrecheck(c, t); err != nil {
		msg, detail := splitDetail(err)
		return connError(t, c.ID, start, msg, detail)
	}

	// --- Resolve inputs (pre-dial check: fail fast with user-facing message) ---
	//
	// 缺必填参数记为 Blocked 而不是 Error：这一格确实没跑，但它不是故障，
	// 整轮其余格子照常跑完。Error 会让 summarize 和归因把它算成「被测系统
	// 出问题」，而真实原因只是这个参数集没给这个值。
	resolvedInputs, err := c.ResolveInputs(set.For(c.ID))
	if err != nil {
		return blockedRun(t, c.ID, msgInputResolve(c.ID, err))
	}

	// --- Build scope (needed before pre-subscribe for wait topic rendering) ---
	scope := vars.Scope{
		Inputs: resolvedInputs,
		Env:    targetEnv(t),
	}

	// --- Resolve credentials ---
	var username, password string
	if t.Broker.CredentialRef != "" {
		cred, err := r.Creds.Resolve(t.Broker.CredentialRef)
		if err != nil {
			return connError(t, c.ID, start, msgCredResolve(t.ID, t.Broker.CredentialRef), err.Error())
		}
		username = cred.Username
		password = cred.Password
	}

	// --- Render and collect all wait topics that need pre-subscription ---
	subTopics, err := renderSubscribeTopics(c, scope)
	if err != nil {
		msg, detail := splitDetail(err)
		return connError(t, c.ID, start, msg, detail)
	}

	// --- Dial ---
	connStart := time.Now()
	client, err := mqttx.Dial(ctx, mqttx.Options{
		Host:           t.Broker.Host,
		Port:           t.Broker.Port,
		TLS:            t.Broker.TLS,
		Protocol:       t.Broker.Protocol,
		ClientID:       mqttx.NewClientID(r.Cfg.ClientIDPrefix),
		Username:       username,
		Password:       password,
		ConnectTimeout: r.Cfg.ConnectTimeout(),
	})
	if err != nil {
		cr := connError(t, c.ID, start, msgDial(t.ID), err.Error())
		// 拨号确实发生了，只是失败了：Elapsed 是真花掉的时间，Dialed 是
		// 「这段时间花在哪」的那半句话。它和下面这条 Connected 事件是同一个
		// 判断——发事件的地方就是置位的地方。
		cr.Connection.Dialed = true
		cr.Connection.Elapsed = time.Since(connStart)
		em.emit(Event{
			Kind: Connected, TargetID: t.ID, CaseID: c.ID,
			ParamSetID: set.ID, Conn: &cr.Connection,
		})
		return cr
	}
	defer client.Close()

	// 拨号成功。Dialed 在这里置位，和下面两条 Connected 事件（订阅失败、
	// 连接层定稿）共用这一个值。
	conn := ConnResult{
		TargetID:  t.ID,
		Dialed:    true,
		Connected: true,
	}

	// --- Pre-subscribe all rendered topics ---
	for _, topic := range subTopics {
		if err := client.Subscribe(ctx, topic, 0); err != nil {
			conn.Subscribed = false
			conn.Status = Error
			conn.Elapsed = time.Since(connStart)
			conn.Error = msgSubscribe(t.ID)
			conn.Detail = fmt.Sprintf("%s: %v", detailSubscribe(topic), err)
			cr := CaseRun{
				TargetID:     t.ID,
				TargetLabels: t.Labels,
				CaseID:       c.ID,
				Connection:   conn,
				Status:       Error,
				Elapsed:      time.Since(start),
			}
			em.emit(Event{
				Kind: Connected, TargetID: t.ID, CaseID: c.ID,
				ParamSetID: set.ID, Conn: &cr.Connection,
			})
			return cr
		}
	}

	conn.Subscribed = true
	conn.Status = Pass
	conn.Elapsed = time.Since(connStart)

	// 连接层已经定稿，先把它发出去：泳道可以立刻画出「连上了」，
	// 而不必等第一步跑完。这正是下面 result.Connection 里的那个值。
	em.emit(Event{
		Kind: Connected, TargetID: t.ID, CaseID: c.ID,
		ParamSetID: set.ID, Conn: &conn,
	})

	// --- Execute steps ---
	steps := make([]StepRun, len(c.Steps))
	failed := false
	for i, step := range c.Steps {
		if failed {
			steps[i] = StepRun{Name: step.Name, Status: Skipped}
		} else {
			sr := r.executeStep(ctx, client, step, c, t, defaultTimeout, &scope)
			steps[i] = sr
			if sr.Status != Pass {
				failed = true
			}
		}
		// Skipped steps are emitted too: the lane must show every step of the
		// case, not stop at the one that broke.
		em.emit(Event{
			Kind: StepFinished, TargetID: t.ID, CaseID: c.ID,
			ParamSetID: set.ID, StepIndex: i, Step: &steps[i],
		})
	}

	result := CaseRun{
		TargetID:     t.ID,
		TargetLabels: t.Labels,
		CaseID:       c.ID,
		ParamSetID:   set.ID,
		Connection:   conn,
		Steps:        steps,
	}
	result.Status = deriveCaseStatus(result)
	result.Elapsed = time.Since(start)
	return result
}

// ProtocolPrecheck checks that no step uses correlation mode on a 3.1.1 target.
//
// 这是用例写法问题，不是连接层故障。CLI 在装载 suite 和 config 之后就会
// 调用它并以用法错误退出；引擎这里保留同一道检查作为兜底（库的使用者不一定
// 经过 CLI）。
func ProtocolPrecheck(c suite.Case, t config.Target) error {
	if t.Broker.Protocol != "3.1.1" {
		return nil
	}
	for _, step := range c.Steps {
		if step.Wait.Mode == "correlation" {
			return &DetailedError{
				Msg:    msgProtocolPrecheck(c.ID, step.Name, t.ID),
				Detail: detailProtocolPrecheck(t.Broker.Protocol),
			}
		}
	}
	return nil
}

// renderSubscribeTopics renders all wait topics through the template engine
// and returns a deduplicated list. Both subscribe and correlation mode steps
// need their wait topic subscribed.
func renderSubscribeTopics(c suite.Case, scope vars.Scope) ([]string, error) {
	seen := map[string]bool{}
	var topics []string
	for _, step := range c.Steps {
		if step.Wait.Topic == "" {
			continue
		}
		rendered, err := vars.Render(step.Wait.Topic, scope)
		if err != nil {
			return nil, &DetailedError{
				Msg:    msgRenderWaitTopic(c.ID, step.Name),
				Detail: err.Error(),
			}
		}
		if !seen[rendered] {
			seen[rendered] = true
			topics = append(topics, rendered)
		}
	}
	return topics, nil
}

// generateCorrelation creates 8 random bytes for correlation-data.
func generateCorrelation() ([]byte, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("生成 correlation-data 失败: %w", err)
	}
	return b, nil
}

// executeStep runs one publish-wait-assert cycle.
func (r *Runner) executeStep(
	ctx context.Context,
	client mqttx.Client,
	step suite.Step,
	c suite.Case,
	t config.Target,
	defaultTimeout time.Duration,
	scope *vars.Scope,
) StepRun {
	stepStart := time.Now()
	sr := StepRun{Name: step.Name}

	// --- Render publish topic ---
	topic, err := vars.Render(step.Publish.Topic, *scope)
	if err != nil {
		sr.Status = Error
		sr.Error = msgRenderTopic(c.ID, step.Name)
		sr.Detail = err.Error()
		sr.Elapsed = time.Since(stepStart)
		return sr
	}

	// --- Render wait topic ---
	// 渲染后的 topic 必须替换回 Wait 里再交给验证器：验证器要用它把本步骤的
	// 响应和同一条连接上其它步骤的响应分开（见 verify.topicMatch）。
	// 只传模板原文等于让验证器 topic 盲。
	waitTopic, err := vars.Render(step.Wait.Topic, *scope)
	if err != nil {
		sr.Status = Error
		sr.Error = msgRenderWaitTopic(c.ID, step.Name)
		sr.Detail = err.Error()
		sr.Elapsed = time.Since(stepStart)
		return sr
	}
	wait := step.Wait
	wait.Topic = waitTopic

	// --- Render and encode payload ---
	payloadStr, err := vars.Render(step.Publish.Payload, *scope)
	if err != nil {
		sr.Status = Error
		sr.Error = msgRenderPayload(c.ID, step.Name)
		sr.Detail = err.Error()
		sr.Elapsed = time.Since(stepStart)
		return sr
	}

	enc, err := codec.Get(step.Publish.Codec)
	if err != nil {
		sr.Status = Error
		sr.Error = msgGetCodec(c.ID, step.Name)
		sr.Detail = err.Error()
		sr.Elapsed = time.Since(stepStart)
		return sr
	}

	// Parse the rendered payload as JSON to get a structured value, then
	// re-encode through the configured codec to produce canonical wire bytes.
	// NOTE: non-JSON payloads with a json codec will be JSON-encoded as a
	// string scalar (e.g. "hello" becomes `"hello"`). This is intentional —
	// the codec contract is "encode this Go value", and a plain string is a
	// valid Go value. Use a non-json codec for binary/text payloads.
	var structured any
	if jsonErr := json.Unmarshal([]byte(payloadStr), &structured); jsonErr != nil {
		structured = payloadStr
	}
	payloadBytes, err := enc.Encode(structured)
	if err != nil {
		sr.Status = Error
		sr.Error = msgEncode(c.ID, step.Name)
		sr.Detail = err.Error()
		sr.Elapsed = time.Since(stepStart)
		return sr
	}

	// Record sent message.
	sentMsg := &message.Message{
		Topic: topic,
		Raw:   payloadBytes,
		Body:  structured,
		At:    time.Now(),
	}
	sr.Sent = sentMsg

	// --- Build PublishMsg ---
	pubMsg := mqttx.PublishMsg{
		Topic:   topic,
		Payload: payloadBytes,
		QoS:     step.Publish.QoS,
		Retain:  step.Publish.Retain,
	}

	// --- Correlation mode: generate correlation-data, set ResponseTopic ---
	var correlation []byte
	if wait.Mode == "correlation" {
		correlation, err = generateCorrelation()
		if err != nil {
			sr.Status = Error
			sr.Error = err.Error()
			sr.Elapsed = time.Since(stepStart)
			return sr
		}
		pubMsg.ResponseTopic = waitTopic
		pubMsg.CorrelationData = correlation
		sentMsg.CorrelationData = correlation
	}

	// --- Publish ---
	if err := client.Publish(ctx, pubMsg); err != nil {
		sr.Status = Error
		sr.Error = msgPublish(c.ID, step.Name)
		sr.Detail = err.Error()
		sr.Elapsed = time.Since(stepStart)
		return sr
	}

	// --- Verify (wait for response) ---
	v, err := verify.Get(wait.Verifier)
	if err != nil {
		sr.Status = Error
		sr.Error = msgGetVerifier(c.ID, step.Name)
		sr.Detail = err.Error()
		sr.Elapsed = time.Since(stepStart)
		return sr
	}

	timeout := resolveTimeout(wait, t, defaultTimeout)
	outcome, err := v.Verify(ctx, verify.Request{
		Client:      client,
		Wait:        wait,
		Correlation: correlation,
		Scope:       *scope,
		Timeout:     timeout,
	})
	if err != nil {
		sr.Status = Error
		sr.Error = msgVerify(c.ID, step.Name)
		sr.Detail = err.Error()
		sr.Elapsed = time.Since(stepStart)
		return sr
	}

	sr.Received = outcome.Message
	sr.SkippedUndecodable = outcome.SkippedUndecodable

	// --- Handle expectNone (R1: engine auto-generates no_message assertion) ---
	if wait.ExpectNone {
		// If ctx was explicitly cancelled, do not report a false Pass.
		// DeadlineExceeded from a parent context is a timeout, not a user action.
		if outcome.TimedOut && errors.Is(ctx.Err(), context.Canceled) {
			sr.Status = Error
			sr.Error = msgCancelled(c.ID, step.Name)
			scope.Steps = append(scope.Steps, vars.StepData{Request: sentMsg})
			sr.Elapsed = time.Since(stepStart)
			return sr
		}
		noMsgAssertion := assert.Assertion{Kind: assert.NoMessage}
		res, aErr := assert.Evaluate(noMsgAssertion, outcome.Message, *scope)
		if aErr != nil {
			sr.Status = Error
			sr.Error = msgAssert(c.ID, step.Name, t.ID)
			sr.Detail = aErr.Error()
		} else {
			sr.Assertions = []assert.Result{res}
			if res.Passed {
				sr.Status = Pass
			} else {
				sr.Status = Fail
			}
		}
		scope.Steps = append(scope.Steps, vars.StepData{
			Request:  sentMsg,
			Response: outcome.Message,
		})
		sr.Elapsed = time.Since(stepStart)
		return sr
	}

	// --- Timeout or cancellation ---
	if outcome.TimedOut {
		if errors.Is(ctx.Err(), context.Canceled) {
			sr.Status = Error
			sr.Error = msgCancelled(c.ID, step.Name)
		} else {
			sr.Status = Timeout
			sr.Error = msgTimeout(c.ID, step.Name, t.ID, timeout)
			sr.Detail = detailWaitAddress(waitTopic)
		}
		scope.Steps = append(scope.Steps, vars.StepData{Request: sentMsg})
		sr.Elapsed = time.Since(stepStart)
		return sr
	}

	// --- Assertions ---
	allPassed := true
	for _, a := range step.Assertions {
		res, aErr := assert.Evaluate(a, outcome.Message, *scope)
		if aErr != nil {
			sr.Status = Error
			sr.Error = msgAssert(c.ID, step.Name, t.ID)
			sr.Detail = aErr.Error()
			scope.Steps = append(scope.Steps, vars.StepData{
				Request:  sentMsg,
				Response: outcome.Message,
			})
			sr.Elapsed = time.Since(stepStart)
			return sr
		}
		sr.Assertions = append(sr.Assertions, res)
		if !res.Passed {
			allPassed = false
		}
	}

	if allPassed {
		sr.Status = Pass
	} else {
		sr.Status = Fail
	}

	// Map into scope for subsequent steps (R3: StepData uses Request/Response).
	scope.Steps = append(scope.Steps, vars.StepData{
		Request:  sentMsg,
		Response: outcome.Message,
	})

	sr.Elapsed = time.Since(stepStart)
	return sr
}

// deriveCaseStatus computes the overall case status from the step results.
// Connection failures are handled before this is called.
func deriveCaseStatus(cr CaseRun) Status {
	for _, s := range cr.Steps {
		if s.Status == Timeout {
			return Timeout
		}
	}
	for _, s := range cr.Steps {
		if s.Status == Fail {
			return Fail
		}
	}
	for _, s := range cr.Steps {
		if s.Status == Error {
			return Error
		}
	}
	return Pass
}

// envMap returns current environment variables as a string map.
func envMap() map[string]string {
	env := os.Environ()
	m := make(map[string]string, len(env))
	for _, e := range env {
		if k, v, ok := strings.Cut(e, "="); ok {
			m[k] = v
		}
	}
	return m
}
