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
		"用例 %s 步骤 %q 需要的应答方式，环境 %s 不支持",
		caseID, stepName, targetID,
	)
}

func detailProtocolPrecheck(protocol string) string {
	return fmt.Sprintf("环境协议为 %s，该协议没有 correlation-data", protocol)
}

func msgCredResolve(targetID, alias string) string {
	return fmt.Sprintf("环境 %s 的凭证 %q 读取失败", targetID, alias)
}

func msgDial(targetID string) string {
	return fmt.Sprintf("环境 %s 连接失败", targetID)
}

func msgSubscribe(targetID string) string {
	return fmt.Sprintf("环境 %s 已连接，但无法开始接收回应", targetID)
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
	return fmt.Sprintf("用例 %s 步骤 %q 在环境 %s 上断言求值失败", caseID, stepName, targetID)
}

func msgTimeout(caseID, stepName, targetID string, timeout time.Duration) string {
	return fmt.Sprintf(
		"用例 %s 步骤 %q 在环境 %s 上等待回应超时（%v 内没有收到响应）",
		caseID, stepName, targetID, timeout,
	)
}

// detailWaitAddress 是超时那条结论的技术细节：具体在等哪个地址。
func detailWaitAddress(topic string) string {
	return fmt.Sprintf("等待地址：%s", topic)
}

func msgConnectParam(envID, key string) string {
	return fmt.Sprintf("环境 %s 的连接参数需要参数 %s，当前参数集没有给它值", envID, key)
}

func msgConnectEmpty(envID, tmpl string) string {
	return fmt.Sprintf("环境 %s 的连接参数 %s 渲染出来是空的", envID, tmpl)
}

// msgPasswordMissing names where the user name came from, which is where
// the password must be set.
func msgPasswordMissing(from paramset.Layer, set paramset.Set, t config.Environment) string {
	name := set.Name
	if name == "" {
		name = set.ID
	}
	switch from {
	case paramset.FromSet:
		return fmt.Sprintf("参数集 %s（所有环境）的用户名没有设置密码", name)
	case paramset.FromSetEnv:
		return fmt.Sprintf("参数集 %s 在环境 %s 的用户名没有设置密码", name, t.DisplayName())
	}
	return fmt.Sprintf("环境 %s 的用户名没有设置密码", t.DisplayName())
}

func msgPasswordRead(envID string) string {
	return fmt.Sprintf("环境 %s 的密码读取失败", envID)
}

func msgConnectRender(envID string) string {
	return fmt.Sprintf("环境 %s 的连接参数填写有误", envID)
}

func msgInputResolve(caseID string, err error) string {
	return fmt.Sprintf("用例 %s 参数校验失败: %v", caseID, err)
}

func msgEnvNotFound(id string) string {
	return fmt.Sprintf("环境 %s 未在配置中找到", id)
}

func msgEnvBlocked(targetID, caseID string) string {
	return fmt.Sprintf("环境 %s 受保护，用例 %s 未执行（需先解锁该环境）", targetID, caseID)
}

func msgCheckDial(targetID string, err error) string {
	return fmt.Sprintf("环境 %s 健康检查连接失败: %v", targetID, err)
}

func msgCheckPassword(envID string, err error) string {
	return fmt.Sprintf("环境 %s 健康检查读取密码失败: %v", envID, err)
}

func msgCheckCredResolve(targetID, alias string, err error) string {
	return fmt.Sprintf("环境 %s 健康检查解析凭证 %q 失败: %v", targetID, alias, err)
}

func msgCancelled(caseID, stepName string) string {
	return fmt.Sprintf("用例 %s 步骤 %q 被用户取消", caseID, stepName)
}

func msgEnvPanic(targetID string, rv any) string {
	return fmt.Sprintf("环境 %s 执行时发生内部错误: %v", targetID, rv)
}

// Runner executes test cases against MQTT targets.
type Runner struct {
	Cfg *config.Config
	// Creds resolves the old credential aliases (credentialRef, spec §7.12).
	Creds creds.Store
	// Passwords gives the password that goes with a user name, by the key
	// paramset.Identify names. Nil has none: a cell with a user name then
	// blocks.
	Passwords PasswordSource
}

// PasswordSource gives a password by key; a key it does not have is an error
// wrapping creds.ErrMiss. creds.Passwords is one.
type PasswordSource interface {
	Get(key string) (string, error)
}

// resolveTimeout returns the effective timeout for a wait step, applying
// the three-level override chain: step > target > config default.
func resolveTimeout(w suite.Wait, t config.Environment, def time.Duration) time.Duration {
	if w.TimeoutMS != nil {
		return time.Duration(*w.TimeoutMS) * time.Millisecond
	}
	return t.Timeout(def)
}

// connError builds a CaseRun with a connection-layer error and empty Steps.
// errMsg is the conclusion the user reads; detail is the technical text that
// only the "详细信息" fold (and the CLI) shows.
func connError(t config.Environment, caseID string, start time.Time, errMsg, detail string) CaseRun {
	targetID := t.ID
	return CaseRun{
		EnvID:     targetID,
		EnvLabels: t.Labels,
		EnvName:   t.DisplayName(),
		CaseID:    caseID,
		Connection: ConnResult{
			EnvID:   targetID,
			Status:  Error,
			Elapsed: time.Since(start),
			Error:   errMsg,
			Detail:  detail,
		},
		Status:  Error,
		Elapsed: time.Since(start),
	}
}

// RunCase executes a single case against an environment and returns the
// structured result. It runs exactly one cell, so it takes a plain parameter
// map — it plays the parameter set's shared layer — rather than a parameter
// set; the 用例 × 环境 × 参数集 三维展开归 Run。
func (r *Runner) RunCase(ctx context.Context, t config.Environment, c suite.Case, params map[string]string) CaseRun {
	return r.runCase(ctx, t, c, paramset.Set{Params: params}, nil)
}

// runCase is RunCase plus the progress event stream. The exported signature is
// kept emitter-free: a caller that only wants the result should not have to
// know the stream exists. A nil emitter emits nothing.
//
// 参数按 spec §7.11 的四层合并（低→高）：用例 inputs 默认值 → 环境 params →
// 参数集 params → 参数集里按这个环境给的值。默认值只填缺席的键，由 suite 的
// ResolveInputs 完成，必填检查也在那里。
func (r *Runner) runCase(ctx context.Context, t config.Environment, c suite.Case, set paramset.Set, em *emitter) CaseRun {
	start := time.Now()
	defaultTimeout := r.Cfg.DefaultTimeout()

	// --- Protocol pre-check (cheapest, earliest fail) ---
	if err := ProtocolPrecheck(c, t); err != nil {
		msg, detail := splitDetail(err)
		return connError(t, c.ID, start, msg, detail)
	}

	// --- Merge parameters (pre-dial check: fail fast with user-facing message) ---
	//
	// 缺必填参数记为 Blocked 而不是 Error：这一格确实没跑，但它不是故障，
	// 整轮其余格子照常跑完。Error 会让 summarize 和归因把它算成「被测系统
	// 出问题」，而真实原因只是这个参数集没给这个值。
	params := overlay(t.Params, set.For(t.ID))
	scope, err := CellScope(t, set, c)
	if err != nil {
		return blockedRun(t, c.ID, msgInputResolve(c.ID, err))
	}

	// --- Render the connect params that may name parameters ---
	//
	// 连接参数只看第 2–4 层（环境共用参数与参数集的值），不看用例的默认值：
	// 连 broker 用的身份属于环境和参数集，一条用例给 account 写的默认值不该
	// 变成连接身份（spec §7.11）。
	who := paramset.Identify(t, set)
	id, blocked := renderConnect(t, who, vars.Scope{Params: params, SysEnv: scope.SysEnv})
	if blocked != "" {
		return blockedRun(t, c.ID, blocked)
	}
	clientID := id.clientID
	if clientID == "" {
		clientID = mqttx.NewClientID(r.Cfg.ClientIDPrefix)
	}

	// --- Resolve credentials ---
	//
	// 密码跟着用户名走：用的是给出用户名的那一层存的密码（spec §7.12）。
	// 那一层没有密码就阻塞——匿名连上去会让一个本该带身份的用例报绿。
	username, password := id.username, ""
	switch {
	case username != "":
		pw, err := r.password(who.PasswordKey)
		if errors.Is(err, creds.ErrMiss) {
			return blockedRun(t, c.ID, msgPasswordMissing(who.UsernameFrom, set, t))
		}
		if err != nil {
			return connError(t, c.ID, start, msgPasswordRead(t.DisplayName()), err.Error())
		}
		password = pw
	case id.credRef != "":
		cred, err := r.Creds.Resolve(id.credRef)
		if err != nil {
			return connError(t, c.ID, start, msgCredResolve(t.DisplayName(), id.credRef), err.Error())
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
	id.clientID, id.username = clientID, username
	client, err := mqttx.Dial(ctx, dialOptions(t.Connect, id, password, r.Cfg.ConnectTimeout()))
	if err != nil {
		cr := connError(t, c.ID, start, msgDial(t.DisplayName()), err.Error())
		// 拨号确实发生了，只是失败了：Elapsed 是真花掉的时间，Dialed 是
		// 「这段时间花在哪」的那半句话。它和下面这条 Connected 事件是同一个
		// 判断——发事件的地方就是置位的地方。
		cr.Connection.Dialed = true
		cr.Connection.Elapsed = time.Since(connStart)
		em.emit(Event{
			Kind: Connected, EnvID: t.ID, CaseID: c.ID,
			ParamSetID: set.ID, Conn: &cr.Connection,
		})
		return cr
	}
	defer client.Close()

	// 拨号成功。Dialed 在这里置位，和下面两条 Connected 事件（订阅失败、
	// 连接层定稿）共用这一个值。
	conn := ConnResult{
		EnvID:     t.ID,
		Dialed:    true,
		Connected: true,
	}

	// --- Pre-subscribe all rendered topics ---
	for _, topic := range subTopics {
		if _, err := client.Subscribe(ctx, topic, 0); err != nil {
			conn.Subscribed = false
			conn.Status = Error
			conn.Elapsed = time.Since(connStart)
			conn.Error = msgSubscribe(t.DisplayName())
			conn.Detail = fmt.Sprintf("%s: %v", detailSubscribe(topic), err)
			cr := CaseRun{
				EnvID:      t.ID,
				EnvLabels:  t.Labels,
				EnvName:    t.DisplayName(),
				CaseID:     c.ID,
				Connection: conn,
				Status:     Error,
				Elapsed:    time.Since(start),
			}
			em.emit(Event{
				Kind: Connected, EnvID: t.ID, CaseID: c.ID,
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
		Kind: Connected, EnvID: t.ID, CaseID: c.ID,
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
			Kind: StepFinished, EnvID: t.ID, CaseID: c.ID,
			ParamSetID: set.ID, StepIndex: i, Step: &steps[i],
		})
	}

	result := CaseRun{
		EnvID:      t.ID,
		EnvLabels:  t.Labels,
		EnvName:    t.DisplayName(),
		CaseID:     c.ID,
		ParamSetID: set.ID,
		Connection: conn,
		Steps:      steps,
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
func ProtocolPrecheck(c suite.Case, t config.Environment) error {
	if t.Connect.Protocol != "3.1.1" {
		return nil
	}
	for _, step := range c.Steps {
		if step.Wait.Mode == "correlation" {
			return &DetailedError{
				Msg:    msgProtocolPrecheck(c.ID, step.Name, t.DisplayName()),
				Detail: detailProtocolPrecheck(t.Connect.Protocol),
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

// publishCodec is the codec name a publish to topic is encoded with: the
// step's own, else the topic's format, else "" (sent as written).
func (r *Runner) publishCodec(stepCodec, topic string) string {
	if stepCodec != "" {
		return stepCodec
	}
	return r.Cfg.CodecFor(topic)
}

// waitDecoder is how the wait decodes each message it sees: the step's codec
// for all of them when it names one, else each message's topic format, else
// json. 回包这一侧的兜底仍是 json，不是自动识别：断言按结构写，同一主题树上
// 别的用例留下的非 JSON 消息要被跳过（SkippedUndecodable），不能被认领成一段
// 文字。按消息的实际主题选，不按 wait.topic：它可以是带通配的过滤。
func (r *Runner) waitDecoder(stepCodec string) (func(topic string) (codec.Codec, error), error) {
	if stepCodec != "" {
		c, err := codec.Get(stepCodec)
		if err != nil {
			return nil, err
		}
		return func(string) (codec.Codec, error) { return c, nil }, nil
	}
	return func(t string) (codec.Codec, error) { return codec.Get(r.Cfg.CodecFor(t)) }, nil
}

// executeStep runs one publish-wait-assert cycle.
func (r *Runner) executeStep(
	ctx context.Context,
	client mqttx.Client,
	step suite.Step,
	c suite.Case,
	t config.Environment,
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

	// 发布的格式：用例写了就用用例的，否则按配置里的主题格式，都没有就原样
	// 发送（和工作台一样）。
	var payloadBytes []byte
	if name := r.publishCodec(step.Publish.Codec, topic); name == "" {
		payloadBytes = []byte(payloadStr)
	} else {
		enc, gerr := codec.Get(name)
		if gerr != nil {
			sr.Status = Error
			sr.Error = msgGetCodec(c.ID, step.Name)
			sr.Detail = gerr.Error()
			sr.Elapsed = time.Since(stepStart)
			return sr
		}
		payloadBytes, err = enc.Encode(payloadStr)
	}
	if err != nil {
		sr.Status = Error
		sr.Error = msgEncode(c.ID, step.Name)
		sr.Detail = err.Error()
		sr.Elapsed = time.Since(stepStart)
		return sr
	}

	// Body 只给报告和详情看，不影响线上字节：JSON 就是解析出的结构，否则是
	// 原文。
	var structured any
	if jsonErr := json.Unmarshal([]byte(payloadStr), &structured); jsonErr != nil {
		structured = payloadStr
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
	decoder, err := r.waitDecoder(wait.Codec)
	if err != nil {
		sr.Status = Error
		sr.Error = msgVerify(c.ID, step.Name)
		sr.Detail = err.Error()
		sr.Elapsed = time.Since(stepStart)
		return sr
	}
	outcome, err := v.Verify(ctx, verify.Request{
		Client:      client,
		Wait:        wait,
		Decoder:     decoder,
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
			sr.Error = msgAssert(c.ID, step.Name, t.DisplayName())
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
			sr.Error = msgTimeout(c.ID, step.Name, t.DisplayName(), timeout)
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
			sr.Error = msgAssert(c.ID, step.Name, t.DisplayName())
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

// overlay returns a new map holding base with top written over it.
func overlay(base, top map[string]string) map[string]string {
	out := make(map[string]string, len(base)+len(top))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range top {
		out[k] = v
	}
	return out
}

// rendered is a cell's identity with its templates rendered: credRef is the
// old credential alias, used only when no layer gives a user name.
type rendered struct {
	clientID, username, credRef string
	// willTopic and willPayload are the will's, rendered; "" with no will.
	willTopic, willPayload string
}

// renderConnect renders who — the identity paramset.Identify found — and the
// environment's old CredentialRef against scope. blocked is the note for a
// cell that must not dial: a referenced parameter has no value, or a
// template renders to "" — 那会匿名连上去、或悄悄换成自动生成的 clientId，
// 让一个本该带身份的用例报绿。
func renderConnect(t config.Environment, who paramset.Who, scope vars.Scope) (rendered, string) {
	render := func(tmpl string) (string, string) {
		for _, k := range vars.ParamRefs(tmpl) {
			if scope.Params[k] == "" {
				return "", msgConnectParam(t.DisplayName(), k)
			}
		}
		out, err := vars.Render(tmpl, scope)
		if err != nil {
			return "", msgConnectRender(t.DisplayName()) + ": " + err.Error()
		}
		if tmpl != "" && out == "" {
			return "", msgConnectEmpty(t.DisplayName(), tmpl)
		}
		return out, ""
	}
	var out rendered
	var blocked string
	if out.clientID, blocked = render(who.ClientID); blocked != "" {
		return rendered{}, blocked
	}
	if out.username, blocked = render(who.Username); blocked != "" {
		return rendered{}, blocked
	}
	if who.Username == "" {
		if out.credRef, blocked = render(t.Connect.CredentialRef); blocked != "" {
			return rendered{}, blocked
		}
	}
	// 遗嘱常带设备 SN：引用的参数缺了同样阻塞，不能不带遗嘱就连上去报绿。
	if w := t.Connect.Will; w != nil {
		if out.willTopic, blocked = render(w.Topic); blocked != "" {
			return rendered{}, blocked
		}
		if out.willPayload, blocked = render(w.Payload); blocked != "" {
			return rendered{}, blocked
		}
	}
	return out, ""
}

// password is key's password; with no Passwords nothing has one.
func (r *Runner) password(key string) (string, error) {
	if r.Passwords == nil {
		return "", creds.ErrMiss
	}
	return r.Passwords.Get(key)
}

// envMap returns current environment variables as a string map.
// CellScope is the template scope case c renders its steps with on
// environment e under set: e's parameters, then set's, then c's input
// defaults where neither gave one, and the process environment. 跑用例与
// 工作台复现用同一份，免得两边各算各的（desktop review I3）。
func CellScope(e config.Environment, set paramset.Set, c suite.Case) (vars.Scope, error) {
	params := overlay(e.Params, set.For(e.ID))
	resolved, err := c.ResolveInputs(params)
	if err != nil {
		return vars.Scope{}, err
	}
	return vars.Scope{Params: overlay(params, resolved), SysEnv: envMap()}, nil
}

// SysEnv is the process environment, for {{sysenv.X}}.
func SysEnv() map[string]string { return envMap() }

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
