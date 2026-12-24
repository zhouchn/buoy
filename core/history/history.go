// Package history keeps the results of past runs in the data directory, one
// file a run: runs/<start time>.json.
//
// 一份存档是两半：Header 是「看哪一份」的列表要的，和当时矩阵的行列；Report 就是
// CLI 也写的那份 JSON 报告。行列要自己存：用例、环境以后会改名、会删，拿现在的
// 配置去画旧结果，格子就对不上，删掉的那些还会凭空消失。
package history

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/morn/buoy/core/engine"
	"github.com/morn/buoy/core/fsutil"
	"github.com/morn/buoy/core/report"
)

// Keep is how many runs are kept; saving one more drops the oldest.
const Keep = 50

const idLayout = "20060102T150405.000Z"

func msgUnreadable(name string, err error) string {
	return fmt.Sprintf("运行记录 %s 读不出来：%v", name, err)
}
func msgNotARecord() string { return "不是一份运行记录" }

// Header is what a run is listed by, and the scope it covered.
type Header struct {
	// ID is the file's name without .json; Save gives it.
	ID        string         `json:"-"`
	StartedAt time.Time      `json:"started_at"`
	Summary   engine.Summary `json:"summary"`
	PlanID    string         `json:"plan_id,omitempty"`
	PlanName  string         `json:"plan_name"`
	Cases     []Case         `json:"cases"`
	Envs      []Env          `json:"envs"`
}

// Case is a row, as it was called then.
type Case struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// Env is a column head as it was then.
type Env struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Group   string   `json:"group,omitempty"`
	Stage   string   `json:"stage,omitempty"`
	Host    string   `json:"host,omitempty"`
	Clients []string `json:"clients,omitempty"`
}

// record is the file. The header comes first, so that List reads no further.
type record struct {
	Header Header          `json:"header"`
	Report json.RawMessage `json:"report"`
}

func runsDir(dir string) string { return filepath.Join(dir, "runs") }

func path(dir, id string) string { return filepath.Join(runsDir(dir), id+".json") }

// Save writes a run and drops the oldest past Keep. It returns h with its
// ID, start and summary filled in from rep.
//
// 权限 0600：里面有收发的报文原文。
func Save(dir string, h Header, rep engine.RunReport) (Header, error) {
	h.StartedAt, h.Summary = rep.StartedAt, rep.Summary
	for at := rep.StartedAt.UTC(); ; at = at.Add(time.Millisecond) {
		h.ID = at.Format(idLayout)
		if _, err := os.Stat(path(dir, h.ID)); errors.Is(err, os.ErrNotExist) {
			break
		} else if err != nil {
			return h, err
		}
	}
	var b bytes.Buffer
	if err := report.WriteJSON(&b, rep, report.Attribute(rep)); err != nil {
		return h, err
	}
	data, err := json.Marshal(record{Header: h, Report: b.Bytes()})
	if err != nil {
		return h, err
	}
	if err := fsutil.WriteAtomic(path(dir, h.ID), data, 0o600); err != nil {
		return h, err
	}
	ids, err := list(dir)
	if err != nil {
		return h, err
	}
	for _, id := range ids[min(Keep, len(ids)):] {
		if err := Delete(dir, id); err != nil {
			return h, err
		}
	}
	return h, nil
}

// list is the IDs of the runs kept, newest first. 只认自己起的名字：别的文件
// 放在这个目录里，不列也不会被当成最旧的删掉。
func list(dir string) ([]string, error) {
	ents, err := os.ReadDir(runsDir(dir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range ents {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if _, err := time.Parse(idLayout, id); ok && err == nil {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	slices.Reverse(ids)
	return ids, nil
}

// List is the headers of the runs kept, newest first, and a warning for each
// file that could not be read.
func List(dir string) (hs []Header, warnings []string) {
	ids, err := list(dir)
	if err != nil {
		return nil, []string{msgUnreadable("runs", err)}
	}
	for _, id := range ids {
		h, err := readHeader(dir, id)
		if err != nil {
			warnings = append(warnings, msgUnreadable(id+".json", err))
			continue
		}
		hs = append(hs, h)
	}
	return hs, warnings
}

// readHeader reads the front of the file only: 一份报告可能有几 MB，列表要读
// 几十份。
func readHeader(dir, id string) (Header, error) {
	f, err := os.Open(path(dir, id))
	if err != nil {
		return Header{}, err
	}
	defer f.Close()
	d := json.NewDecoder(f)
	for _, want := range []json.Token{json.Delim('{'), "header"} {
		if got, err := d.Token(); err != nil {
			return Header{}, err
		} else if got != want {
			return Header{}, errors.New(msgNotARecord())
		}
	}
	h := Header{}
	err = d.Decode(&h)
	h.ID, h.StartedAt = id, h.StartedAt.Local()
	return h, err
}

// Load is the report of run id.
func Load(dir, id string) (engine.RunReport, error) {
	data, err := os.ReadFile(path(dir, id))
	if err != nil {
		return engine.RunReport{}, err
	}
	var r record
	if err := json.Unmarshal(data, &r); err != nil {
		return engine.RunReport{}, err
	}
	return report.ReadJSON(bytes.NewReader(r.Report))
}

// Delete removes run id; one already gone is fine.
func Delete(dir, id string) error {
	if err := os.Remove(path(dir, id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
