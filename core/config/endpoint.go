package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	goyaml "github.com/goccy/go-yaml"

	"github.com/morn/buoy/core/fsutil"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgEndpointsRead(path string, err error) string {
	return fmt.Sprintf("读取接入点文件 %s 失败: %v", path, err)
}
func msgEndpointsParse(path string, err error) string {
	return fmt.Sprintf("解析接入点文件 %s 失败: %v", path, err)
}
func msgEndpointsSave(err error) string     { return fmt.Sprintf("保存接入点失败: %v", err) }
func msgEndpointNoID(i int) string          { return fmt.Sprintf("第 %d 个接入点缺少 id", i) }
func msgEndpointDupID(id string) string     { return fmt.Sprintf("接入点 id %q 重复了", id) }
func msgEndpointDupName(name string) string { return fmt.Sprintf("有两个接入点都叫 %q，名字要能分开它们", name) }
func msgEndpointBad(name string, err error) string {
	return fmt.Sprintf("接入点 %s: %v", name, err)
}
func msgHostEmpty() string { return "地址必填" }
func msgBadTagKey(k string) string {
	return fmt.Sprintf("tag 名 %q 不合法：只能用小写字母、数字、- 和 _，并以字母或数字开头", k)
}
func msgEmptyTagValue(k string) string { return fmt.Sprintf("tag %s 的值不能为空", k) }

// EndpointsFile is where the endpoints are kept, in the data directory.
const EndpointsFile = "endpoints.yaml"

// Tags are an endpoint's or a client's labels: region, stage, or whatever a
// team wants to group by. 区域只是一个约定俗成的键，不是主键，也不写死取值。
type Tags map[string]string

// Keys are t's keys, sorted.
func (t Tags) Keys() []string {
	out := make([]string, 0, len(t))
	for k := range t {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var tagKeyRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

func (t Tags) validate() error {
	for _, k := range t.Keys() {
		if !tagKeyRe.MatchString(k) {
			return fieldErr("tags", msgBadTagKey(k))
		}
		if t[k] == "" {
			return fieldErr("tags", msgEmptyTagValue(k))
		}
	}
	return nil
}

// ServerTLS is how an endpoint's certificate is checked. The client's own
// certificate (mutual TLS) is who connects, and belongs to the Client.
type ServerTLS struct {
	CAFile   string `yaml:"caFile,omitempty"`
	Insecure bool   `yaml:"insecure,omitempty"`
}

// Endpoint is where to connect: a broker's address and how to reach it. It
// knows nothing about who connects or who refers to it (spec
// 2026-12-22-endpoints-clients §5.2).
type Endpoint struct {
	ID        string `yaml:"id"`
	Name      string `yaml:"name,omitempty"`
	Transport string `yaml:"transport,omitempty"`
	Host      string `yaml:"host"`
	Port      int    `yaml:"port"`
	// Path is the WebSocket path, for ws and wss only.
	Path string     `yaml:"path,omitempty"`
	TLS  *ServerTLS `yaml:"tlsOptions,omitempty"`
	// Protected endpoints are production: publishing or running against one
	// needs an explicit unlock.
	Protected bool `yaml:"protected,omitempty"`
	Tags      Tags `yaml:"tags,omitempty"`
}

// DisplayName is the endpoint's name, or its ID when it has none.
func (e Endpoint) DisplayName() string {
	if e.Name != "" {
		return e.Name
	}
	return e.ID
}

// params is e's address part as ConnectParams, the protocol filled in so
// that the address rules of ConnectParams.Validate can be reused.
func (e Endpoint) params() ConnectParams {
	p := ConnectParams{Transport: e.Transport, Host: e.Host, Port: e.Port, Path: e.Path, Protocol: "5"}
	if e.TLS != nil {
		p.TLS = &TLSParams{CAFile: e.TLS.CAFile, Insecure: e.TLS.Insecure}
	}
	return p
}

// Validate checks e on its own. Every field is a value: an endpoint never
// reads a parameter.
func (e Endpoint) Validate() error {
	if e.Host == "" {
		return fieldErr("host", msgHostEmpty())
	}
	if err := e.params().Validate(true); err != nil {
		return err
	}
	return e.Tags.validate()
}

type endpointsFile struct {
	Endpoints []Endpoint `yaml:"endpoints"`
}

// LoadEndpoints reads dir/endpoints.yaml. No file is no endpoints.
func LoadEndpoints(dir string) ([]Endpoint, error) {
	path := filepath.Join(dir, EndpointsFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New(msgEndpointsRead(path, err))
	}
	var f endpointsFile
	if err := goyaml.Unmarshal(data, &f); err != nil {
		return nil, errors.New(msgEndpointsParse(path, err))
	}
	if err := checkEndpoints(f.Endpoints); err != nil {
		return nil, err
	}
	return f.Endpoints, nil
}

// SaveEndpoints checks eps and writes them to dir/endpoints.yaml whole.
func SaveEndpoints(dir string, eps []Endpoint) error {
	if err := checkEndpoints(eps); err != nil {
		return err
	}
	data, err := goyaml.Marshal(endpointsFile{Endpoints: eps})
	if err != nil {
		return errors.New(msgEndpointsSave(err))
	}
	if err := fsutil.WriteAtomic(filepath.Join(dir, EndpointsFile), data, 0o644); err != nil {
		return errors.New(msgEndpointsSave(err))
	}
	return nil
}

func checkEndpoints(eps []Endpoint) error {
	ids := make(map[string]bool, len(eps))
	names := make(map[string]bool, len(eps))
	for i, e := range eps {
		if e.ID == "" {
			return errors.New(msgEndpointNoID(i + 1))
		}
		if ids[e.ID] {
			return errors.New(msgEndpointDupID(e.ID))
		}
		ids[e.ID] = true
		if names[e.DisplayName()] {
			return errors.New(msgEndpointDupName(e.DisplayName()))
		}
		names[e.DisplayName()] = true
		if err := e.Validate(); err != nil {
			return errors.New(msgEndpointBad(e.DisplayName(), err))
		}
	}
	return nil
}

// NewEndpointID is a fresh endpoint ID that taken says is free.
func NewEndpointID(taken func(string) bool) string {
	for {
		b := make([]byte, 3)
		rand.Read(b)
		if id := "ep-" + hex.EncodeToString(b); !taken(id) {
			return id
		}
	}
}
