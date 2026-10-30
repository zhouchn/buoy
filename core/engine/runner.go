package engine

import (
	"context"
	"encoding/json"
	"fmt"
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

// RunCase executes a single case against a target and returns the structured result.
func (r *Runner) RunCase(ctx context.Context, t config.Target, c suite.Case, inputs map[string]string) CaseRun {
	start := time.Now()
	defaultTimeout := time.Duration(r.Cfg.DefaultTimeoutMS) * time.Millisecond

	result := CaseRun{
		TargetID: t.ID,
		CaseID:   c.ID,
	}

	// --- Protocol pre-check (cheapest, earliest fail) ---
	if err := protocolPrecheck(c, t); err != nil {
		result.Connection = ConnResult{
			TargetID: t.ID,
			Status:   Error,
			Elapsed:  time.Since(start),
			Error:    err.Error(),
		}
		result.Status = Error
		result.Elapsed = time.Since(start)
		return result
	}

	// --- Resolve credentials ---
	var username, password string
	if t.Broker.CredentialRef != "" {
		cred, err := r.Creds.Resolve(t.Broker.CredentialRef)
		if err != nil {
			result.Connection = ConnResult{
				TargetID: t.ID,
				Status:   Error,
				Elapsed:  time.Since(start),
				Error:    msgCredResolve(t.ID, t.Broker.CredentialRef, err),
			}
			result.Status = Error
			result.Elapsed = time.Since(start)
			return result
		}
		username = cred.Username
		password = cred.Password
	}

	// --- Dial ---
	connStart := time.Now()
	client, err := mqttx.Dial(ctx, mqttx.Options{
		Host:     t.Broker.Host,
		Port:     t.Broker.Port,
		TLS:      t.Broker.TLS,
		Protocol: t.Broker.Protocol,
		ClientID: mqttx.NewClientID(r.Cfg.ClientIDPrefix),
		Username: username,
		Password: password,
	})
	if err != nil {
		result.Connection = ConnResult{
			TargetID: t.ID,
			Status:   Error,
			Elapsed:  time.Since(connStart),
			Error:    msgDial(t.ID, err),
		}
		result.Status = Error
		result.Elapsed = time.Since(start)
		return result
	}
	defer client.Close()

	result.Connection = ConnResult{
		TargetID:  t.ID,
		Connected: true,
	}

	// --- Pre-subscribe all "subscribe" mode topics ---
	subscribeTopics := collectSubscribeTopics(c)
	for _, topic := range subscribeTopics {
		if err := client.Subscribe(ctx, topic, 0); err != nil {
			errMsg := msgSubscribe(t.ID, topic, err)
			result.Connection.Subscribed = false
			result.Connection.Status = Error
			result.Connection.Elapsed = time.Since(connStart)
			result.Connection.Error = errMsg
			result.Status = Error
			result.Elapsed = time.Since(start)
			return result
		}
	}

	result.Connection.Subscribed = true
	result.Connection.Status = Pass
	result.Connection.Elapsed = time.Since(connStart)

	// --- Build scope ---
	resolvedInputs, err := c.ResolveInputs(inputs)
	if err != nil {
		resolvedInputs = inputs
	}
	scope := vars.Scope{
		Inputs: resolvedInputs,
		Env:    envMap(),
	}

	// --- Execute steps ---
	result.Steps = make([]StepRun, len(c.Steps))
	failed := false
	for i, step := range c.Steps {
		if failed {
			result.Steps[i] = StepRun{Name: step.Name, Status: Skipped}
			continue
		}
		sr := r.executeStep(ctx, client, step, c, t, defaultTimeout, &scope)
		result.Steps[i] = sr
		if sr.Status != Pass {
			failed = true
		}
	}

	// --- Derive CaseRun.Status ---
	result.Status = deriveCaseStatus(result)
	result.Elapsed = time.Since(start)
	return result
}

// protocolPrecheck checks that no step uses correlation mode on a 3.1.1 target.
func protocolPrecheck(c suite.Case, t config.Target) error {
	if t.Broker.Protocol != "3.1.1" {
		return nil
	}
	for _, step := range c.Steps {
		if step.Wait.Mode == "correlation" {
			return fmt.Errorf("%s", msgProtocolPrecheck(c.ID, step.Name, t.ID))
		}
	}
	return nil
}

// collectSubscribeTopics returns the deduplicated list of topics that need
// pre-subscription (subscribe-mode steps only).
func collectSubscribeTopics(c suite.Case) []string {
	seen := map[string]bool{}
	var topics []string
	for _, step := range c.Steps {
		if step.Wait.Mode == "subscribe" && step.Wait.Topic != "" {
			if !seen[step.Wait.Topic] {
				seen[step.Wait.Topic] = true
				topics = append(topics, step.Wait.Topic)
			}
		}
	}
	return topics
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

	// --- Render topic ---
	topic, err := vars.Render(step.Publish.Topic, *scope)
	if err != nil {
		sr.Status = Error
		sr.Error = msgRenderTopic(c.ID, step.Name, err)
		sr.Elapsed = time.Since(stepStart)
		return sr
	}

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

	// Decode the rendered payload string as JSON, then re-encode through
	// the configured codec to get canonical wire bytes.
	var structured any
	if jsonErr := json.Unmarshal([]byte(payloadStr), &structured); jsonErr != nil {
		// Not valid JSON — send as raw string.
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

	// --- Publish ---
	if err := client.Publish(ctx, mqttx.PublishMsg{
		Topic:   topic,
		Payload: payloadBytes,
		QoS:     step.Publish.QoS,
		Retain:  step.Publish.Retain,
	}); err != nil {
		sr.Status = Error
		sr.Error = msgPublish(c.ID, step.Name, err)
		sr.Elapsed = time.Since(stepStart)
		return sr
	}

	// --- Verify (wait for response) ---
	v, err := verify.Get(step.Wait.Verifier)
	if err != nil {
		sr.Status = Error
		sr.Error = msgGetVerifier(c.ID, step.Name, err)
		sr.Elapsed = time.Since(stepStart)
		return sr
	}

	timeout := resolveTimeout(step.Wait, t, defaultTimeout)
	outcome, err := v.Verify(ctx, verify.Request{
		Client:  client,
		Wait:    step.Wait,
		Scope:   *scope,
		Timeout: timeout,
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
	if step.Wait.ExpectNone {
		noMsgAssertion := assert.Assertion{Kind: assert.NoMessage}
		res, aErr := assert.Evaluate(noMsgAssertion, outcome.Message, *scope)
		if aErr != nil {
			sr.Status = Error
			sr.Error = aErr.Error()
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

	// --- Timeout ---
	if outcome.TimedOut {
		sr.Status = Timeout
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
			sr.Error = aErr.Error()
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

// envMap returns current environment variables as a map.
// Placeholder — full env support added later.
func envMap() map[string]string {
	return map[string]string{}
}
