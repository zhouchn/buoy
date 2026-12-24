package report

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"time"

	"github.com/morn/buoy/core/assert"
	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/message"
)

// ReadJSON reads a report WriteJSON wrote. What the format does not carry —
// times finer than it keeps, a message's QoS — comes back as zero. The divergences are not
// returned: Attribute works them out again from the cases.
func ReadJSON(r io.Reader) (engine.RunReport, error) {
	var jr jsonReport
	if err := json.NewDecoder(r).Decode(&jr); err != nil {
		return engine.RunReport{}, err
	}
	at, err := time.Parse(time.RFC3339, jr.StartedAt)
	if err != nil {
		return engine.RunReport{}, err
	}
	rep := engine.RunReport{
		StartedAt: at.Local(),
		Elapsed:   ms(jr.ElapsedMs),
		Summary: engine.Summary{Total: jr.Summary.Total, Passed: jr.Summary.Passed, Failed: jr.Summary.Failed,
			TimedOut: jr.Summary.TimedOut, Errored: jr.Summary.Errored, Blocked: jr.Summary.Blocked},
	}
	for _, c := range jr.Cases {
		cr := engine.CaseRun{
			EnvID: c.EnvID, EnvName: c.EnvName, EnvLabels: c.Labels, CaseID: c.CaseID,
			Client: c.Client, ClientName: c.ClientName, ClientRole: c.Role,
			Connection: engine.ConnResult{
				EnvID: c.EnvID, Dialed: c.Connection.Dialed, Connected: c.Connection.Connected,
				Subscribed: c.Connection.Subscribed, Elapsed: ms(c.Connection.ElapsedMs),
				Status: engine.Status(c.Connection.Status), Error: c.Connection.Error, Detail: c.Connection.Detail,
			},
			Status: engine.Status(c.Status), Elapsed: ms(c.ElapsedMs), Note: c.Note,
		}
		for _, s := range c.Steps {
			st := engine.StepRun{
				Name: s.Name, Elapsed: ms(s.ElapsedMs), Status: engine.Status(s.Status),
				Error: s.Error, Detail: s.Detail, SkippedUndecodable: s.SkippedUndecodable,
			}
			if st.Sent, err = s.Sent.message(); err != nil {
				return engine.RunReport{}, err
			}
			if st.Received, err = s.Received.message(); err != nil {
				return engine.RunReport{}, err
			}
			for _, a := range s.Assertions {
				st.Assertions = append(st.Assertions, assert.Result{
					Assertion: assert.Assertion{Path: a.Path, Kind: assert.Kind(a.Kind)},
					Passed:    a.Passed, Expected: a.Expected, Actual: a.Actual, Message: a.Message,
				})
			}
			cr.Steps = append(cr.Steps, st)
		}
		rep.Cases = append(rep.Cases, cr)
	}
	return rep, nil
}

func ms(n int64) time.Duration { return time.Duration(n) * time.Millisecond }

// message is toJSONMessage the other way round.
func (m *jsonMessage) message() (*message.Message, error) {
	if m == nil {
		return nil, nil
	}
	out := &message.Message{Topic: m.Topic, Body: m.Body, Properties: m.Properties}
	switch {
	case m.RawEncoding == "base64":
		raw, err := base64.StdEncoding.DecodeString(m.Raw)
		if err != nil {
			return nil, err
		}
		out.Raw = raw
	case m.Raw != "":
		out.Raw = []byte(m.Raw)
	}
	return out, nil
}
