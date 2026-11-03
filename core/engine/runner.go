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
	"github.com/morn/buoy/core/suite"
	"github.com/morn/buoy/core/vars"
	"github.com/morn/buoy/core/verify"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgProtocolPrecheck(caseID, stepName, targetID string) string {
	return fmt.Sprintf(
		"用例 %s 步骤 %q 使用 correlation 模式，但目标 %s 的协议为 3.1.1，不支持 correlation-data",
		caseID, stepName, targetID,
	)
}

func msgCredResolve(targetID, alias string, err error) string {
	return fmt.Sprintf("目标 %s 解析凭证 %q 失败: %v", targetID, alias, err)
}

func msgDial(targetID string, err error) string {
	return fmt.Sprintf("目标 %s 连接失败: %v", targetID, err)
}

func msgSubscribe(targetID, topic string, err error) string {
	return fmt.Sprintf("目标 %s 订阅 %s 失败: %v", targetID, topic, err)
}

func msgRenderTopic(caseID, stepName string, err error) string {
	return fmt.Sprintf("用例 %s 步骤 %q 渲染 topic 失败: %v", caseID, stepName, err)
}

func msgRenderPayload(caseID, stepName string, err error) string {
	return fmt.Sprintf("用例 %s 步骤 %q 渲染 payload 失败: %v", caseID, stepName, err)
}

func msgEncode(caseID, stepName string, err error) string {
	return fmt.Sprintf("用例 %s 步骤 %q 编码 payload 失败: %v", caseID, stepName, err)
}

func msgPublish(caseID, stepName string, err error) string {
	return fmt.Sprintf("用例 %s 步骤 %q 发布消息失败: %v", caseID, stepName, err)
}

func msgVerify(caseID, stepName string, err error) string {
	return fmt.Sprintf("用例 %s 步骤 %q 验证失败: %v", caseID, stepName, err)
}

func msgGetVerifier(caseID, stepName string, err error) string {
	return fmt.Sprintf("用例 %s 步骤 %q 获取验证器失败: %v", caseID, stepName, err)
}

func msgGetCodec(caseID, stepName string, err error) string {
	return fmt.Sprintf("用例 %s 步骤 %q 获取编解码器失败: %v", caseID, stepName, err)
}

func msgRenderWaitTopic(caseID, stepName string, err error) string {
	return fmt.Sprintf("用例 %s 步骤 %q 渲染 wait.topic 失败: %v", caseID, stepName, err)
}

func msgAssert(caseID, stepName, targetID string, err error) string {
	return fmt.Sprintf("用例 %s 步骤 %q 在目标 %s 上断言求值失败: %v", caseID, stepName, targetID, err)
}

func msgTimeout(caseID, stepName, targetID, topic string, timeout time.Duration) string {
	return fmt.Sprintf(
		"用例 %s 步骤 %q 在目标 %s 上等待 %s 的响应超时（%v）",
		caseID, stepName, targetID, topic, timeout,
	)
}

func msgInputResolve(caseID string, err error) string {
	return fmt.Sprintf("用例 %s 参数校验失败: %v", caseID, err)
}

func msgTargetNotFound(id string) string {
	return fmt.Sprintf("目标 %s 未在配置中找到", id)
}

func msgTargetBlocked(targetID, caseID string) string {
	return fmt.Sprintf("目标 %s 受保护，用例 %s 被跳过（如需执行请使用 --unlock）", targetID, caseID)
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
func connError(t config.Target, caseID string, start time.Time, errMsg string) CaseRun {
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
		},
		Status:  Error,
		Elapsed: time.Since(start),
	}
}

// RunCase executes a single case against a target and returns the structured result.
func (r *Runner) RunCase(ctx context.Context, t config.Target, c suite.Case, inputs map[string]string) CaseRun {
	return r.runCase(ctx, t, c, inputs, nil)
}

// runCase is RunCase plus the progress event stream. The exported signature is
// kept emitter-free: a caller that only wants the result should not have to
// know the stream exists. A nil emitter emits nothing.
func (r *Runner) runCase(ctx context.Context, t config.Target, c suite.Case, inputs map[string]string, em *emitter) CaseRun {
	start := time.Now()
	defaultTimeout := time.Duration(r.Cfg.DefaultTimeoutMS) * time.Millisecond

	// --- Protocol pre-check (cheapest, earliest fail) ---
	if err := ProtocolPrecheck(c, t); err != nil {
		return connError(t, c.ID, start, err.Error())
	}

	// --- Resolve inputs (pre-dial check: fail fast with user-facing message) ---
	resolvedInputs, err := c.ResolveInputs(inputs)
	if err != nil {
		return connError(t, c.ID, start, msgInputResolve(c.ID, err))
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
			return connError(t, c.ID, start, msgCredResolve(t.ID, t.Broker.CredentialRef, err))
		}
		username = cred.Username
		password = cred.Password
	}

	// --- Render and collect all wait topics that need pre-subscription ---
	subTopics, err := renderSubscribeTopics(c, scope)
	if err != nil {
		return connError(t, c.ID, start, err.Error())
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
		cr := connError(t, c.ID, start, msgDial(t.ID, err))
		cr.Connection.Elapsed = time.Since(connStart)
		em.emit(Event{Kind: Connected, TargetID: t.ID, CaseID: c.ID, Conn: &cr.Connection})
		return cr
	}
	defer client.Close()

	conn := ConnResult{
		TargetID:  t.ID,
		Connected: true,
	}

	// --- Pre-subscribe all rendered topics ---
	for _, topic := range subTopics {
		if err := client.Subscribe(ctx, topic, 0); err != nil {
			conn.Subscribed = false
			conn.Status = Error
			conn.Elapsed = time.Since(connStart)
			conn.Error = msgSubscribe(t.ID, topic, err)
			cr := CaseRun{
				TargetID:     t.ID,
				TargetLabels: t.Labels,
				CaseID:       c.ID,
				Connection:   conn,
				Status:       Error,
				Elapsed:      time.Since(start),
			}
			em.emit(Event{Kind: Connected, TargetID: t.ID, CaseID: c.ID, Conn: &cr.Connection})
			return cr
		}
	}

	conn.Subscribed = true
	conn.Status = Pass
	conn.Elapsed = time.Since(connStart)

	// 连接层已经定稿，先把它发出去：泳道可以立刻画出「连上了」，
	// 而不必等第一步跑完。这正是下面 result.Connection 里的那个值。
	em.emit(Event{Kind: Connected, TargetID: t.ID, CaseID: c.ID, Conn: &conn})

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
			StepIndex: i, Step: &steps[i],
		})
	}

	result := CaseRun{
		TargetID:     t.ID,
		TargetLabels: t.Labels,
		CaseID:       c.ID,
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
			return errors.New(msgProtocolPrecheck(c.ID, step.Name, t.ID))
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
			return nil, errors.New(msgRenderWaitTopic(c.ID, step.Name, err))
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
		sr.Error = msgRenderTopic(c.ID, step.Name, err)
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
		sr.Error = msgRenderWaitTopic(c.ID, step.Name, err)
		sr.Elapsed = time.Since(stepStart)
		return sr
	}
	wait := step.Wait
	wait.Topic = waitTopic

	// --- Render and encode payload ---
	payloadStr, err := vars.Render(step.Publish.Payload, *scope)
	if err != nil {
		sr.Status = Error
		sr.Error = msgRenderPayload(c.ID, step.Name, err)
		sr.Elapsed = time.Since(stepStart)
		return sr
	}

	enc, err := codec.Get(step.Publish.Codec)
	if err != nil {
		sr.Status = Error
		sr.Error = msgGetCodec(c.ID, step.Name, err)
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
		sr.Error = msgEncode(c.ID, step.Name, err)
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
		sr.Error = msgPublish(c.ID, step.Name, err)
		sr.Elapsed = time.Since(stepStart)
		return sr
	}

	// --- Verify (wait for response) ---
	v, err := verify.Get(wait.Verifier)
	if err != nil {
		sr.Status = Error
		sr.Error = msgGetVerifier(c.ID, step.Name, err)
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
		sr.Error = msgVerify(c.ID, step.Name, err)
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
			sr.Error = msgAssert(c.ID, step.Name, t.ID, aErr)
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
			sr.Error = msgTimeout(c.ID, step.Name, t.ID, waitTopic, timeout)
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
			sr.Error = msgAssert(c.ID, step.Name, t.ID, aErr)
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
