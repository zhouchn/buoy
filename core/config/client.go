package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	goyaml "github.com/goccy/go-yaml"

	"github.com/morn/buoy/core/fsutil"
)

// ---------------------------------------------------------------------------
// User-facing message templates (centralized for future i18n)
// ---------------------------------------------------------------------------

func msgClientsRead(path string, err error) string {
	return fmt.Sprintf("读取客户端文件 %s 失败: %v", path, err)
}
func msgClientsParse(path string, err error) string {
	return fmt.Sprintf("解析客户端文件 %s 失败: %v", path, err)
}
func msgClientsSave(err error) string { return fmt.Sprintf("保存客户端失败: %v", err) }
func msgClientNoID(i int) string      { return fmt.Sprintf("第 %d 个客户端缺少 id", i) }
func msgClientBadID(id string) string {
	return fmt.Sprintf("客户端 id %q 只能用小写字母、数字和 -（CI 里按它找密码变量）", id)
}
func msgClientCertPlainEndpoint(ep string) string {
	return fmt.Sprintf("带双向 TLS 证书的客户端不能允许明文接入点 %s：证书在那里用不上", ep)
}
func msgClientTemplate() string {
	return "客户端里直接写值，不能用 {{…}}：设备自己的数据放在客户端的 params 里给用例用"
}
func msgClientDupID(id string) string { return fmt.Sprintf("客户端 id %q 重复了", id) }
func msgClientDupName(name string) string {
	return fmt.Sprintf("有两个客户端都叫 %q，名字要能分开它们", name)
}
func msgClientBad(name string, err error) string {
	return fmt.Sprintf("客户端 %s: %v", name, err)
}
func msgClientNoEndpoints() string { return "至少要允许连接一个接入点" }
func msgClientUnknownEndpoint(id string) string {
	return fmt.Sprintf("允许的接入点 %s 不存在", id)
}

// ClientsFile is where the clients are kept, in the data directory.
const ClientsFile = "clients.yaml"

// ClientTLS is the client's own certificate, for mutual TLS: it is who
// connects, so it belongs here and not on the Endpoint.
type ClientTLS struct {
	CertFile string `yaml:"certFile,omitempty"`
	KeyFile  string `yaml:"keyFile,omitempty"`
}

// Client is who connects: the identity and the session a CONNECT carries,
// and the endpoints it may connect to (spec 2026-12-22-endpoints-clients
// §5.3). ClientID, Username, Will.Topic and Will.Payload may read
// parameters.
//
// Password is the sealed text (creds.Seal) as the file has it; config never
// decrypts it.
type Client struct {
	// ID is made from the name when the client is created and never changes:
	// CI gives the password as BUOY_PASSWORD_<ID>.
	ID        string         `yaml:"id"`
	Name      string         `yaml:"name,omitempty"`
	Protocol  string         `yaml:"protocol"`
	ClientID  string         `yaml:"clientId,omitempty"`
	Username  string         `yaml:"username,omitempty"`
	Password  string         `yaml:"password,omitempty"`
	TLS       *ClientTLS     `yaml:"tlsCert,omitempty"`
	Session   *SessionParams `yaml:"session,omitempty"`
	Will      *WillParams    `yaml:"will,omitempty"`
	V5        *V5Params      `yaml:"v5,omitempty"`
	Endpoints []string       `yaml:"endpoints"`
	// Params are this client's own data — a device's SN, account — for the
	// cases it runs: they go over the environment's params of the same name.
	Params map[string]string `yaml:"params,omitempty"`
	Tags   Tags              `yaml:"tags,omitempty"`
}

// DisplayName is the client's name, or its ID when it has none.
func (c Client) DisplayName() string {
	if c.Name != "" {
		return c.Name
	}
	return c.ID
}

// Allows reports whether c may connect to the endpoint endpointID.
func (c Client) Allows(endpointID string) bool {
	return slices.Contains(c.Endpoints, endpointID)
}

// params is c's identity part as ConnectParams, on a stand-in address, so
// that the rules of ConnectParams.Validate can be reused.
func (c Client) params() ConnectParams {
	p := ConnectParams{Host: "x", Port: 1, Protocol: c.Protocol, ClientID: c.ClientID, Username: c.Username,
		Session: c.Session, Will: c.Will, V5: c.V5}
	if c.TLS != nil {
		p.Transport = TransportMQTTS
		p.TLS = &TLSParams{CertFile: c.TLS.CertFile, KeyFile: c.TLS.KeyFile}
	}
	return p
}

// Validate checks c against the endpoints there are.
func (c Client) Validate(endpoints []Endpoint) error {
	if err := c.params().Validate(false); err != nil {
		return err
	}
	// 客户端就是一台设备：值直接写，不再从别处的参数渲染。
	fields := [][2]string{{"clientId", c.ClientID}, {"username", c.Username}}
	if c.Will != nil {
		fields = append(fields, [2]string{"will.topic", c.Will.Topic}, [2]string{"will.payload", c.Will.Payload})
	}
	for _, f := range fields {
		if strings.Contains(f[1], "{{") {
			return fieldErr(f[0], msgClientTemplate())
		}
	}
	if len(c.Endpoints) == 0 {
		return fieldErr("endpoints", msgClientNoEndpoints())
	}
	for _, id := range c.Endpoints {
		i := slices.IndexFunc(endpoints, func(e Endpoint) bool { return e.ID == id })
		if i < 0 {
			return fieldErr("endpoints", msgClientUnknownEndpoint(id))
		}
		// 证书只在 TLS 上用得上：明文接入点会把它悄悄丢掉、匿名连上去。
		if c.TLS != nil && !endpoints[i].params().Secure() {
			return fieldErr("endpoints", msgClientCertPlainEndpoint(endpoints[i].DisplayName()))
		}
	}
	return c.Tags.validate()
}

type clientsFile struct {
	Clients []Client `yaml:"clients"`
}

// LoadClients reads dir/clients.yaml, checking it against endpoints. No
// file is no clients.
func LoadClients(dir string, endpoints []Endpoint) ([]Client, error) {
	path := filepath.Join(dir, ClientsFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New(msgClientsRead(path, err))
	}
	var f clientsFile
	if err := goyaml.Unmarshal(data, &f); err != nil {
		return nil, errors.New(msgClientsParse(path, err))
	}
	if err := checkClients(f.Clients, endpoints); err != nil {
		return nil, err
	}
	return f.Clients, nil
}

// SaveClients checks cs and writes them to dir/clients.yaml whole.
func SaveClients(dir string, cs []Client, endpoints []Endpoint) error {
	if err := checkClients(cs, endpoints); err != nil {
		return err
	}
	data, err := goyaml.Marshal(clientsFile{Clients: cs})
	if err != nil {
		return errors.New(msgClientsSave(err))
	}
	if err := fsutil.WriteAtomic(filepath.Join(dir, ClientsFile), data, 0o600); err != nil {
		return errors.New(msgClientsSave(err))
	}
	return nil
}

// clientIDRe is what a client ID may be: it names the client's password in
// CI (BUOY_PASSWORD_<ID>, - as _), so two IDs must never give one name.
var clientIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

func checkClients(cs []Client, endpoints []Endpoint) error {
	ids := make(map[string]bool, len(cs))
	names := make(map[string]bool, len(cs))
	for i, c := range cs {
		if c.ID == "" {
			return errors.New(msgClientNoID(i + 1))
		}
		if !clientIDRe.MatchString(c.ID) {
			return errors.New(msgClientBadID(c.ID))
		}
		if ids[c.ID] {
			return errors.New(msgClientDupID(c.ID))
		}
		ids[c.ID] = true
		if names[c.DisplayName()] {
			return errors.New(msgClientDupName(c.DisplayName()))
		}
		names[c.DisplayName()] = true
		if err := c.Validate(endpoints); err != nil {
			return errors.New(msgClientBad(c.DisplayName(), err))
		}
	}
	return nil
}

// NewClientID makes a client ID from its name: lower-case letters and
// digits, everything else one -, so CI can name its password
// (BUOY_PASSWORD_FW21_TEST_DEVICE). A name that gives fewer than three
// characters or no letter (a Chinese name) gets cl- and six random hex
// digits instead. A taken ID gets -2, -3 ….
func NewClientID(name string, taken func(string) bool) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if r < 128 && (r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		} else {
			dash = true
		}
	}
	slug := b.String()
	if len(slug) < 3 || !strings.ContainsFunc(slug, func(r rune) bool { return r >= 'a' && r <= 'z' }) {
		for {
			buf := make([]byte, 3)
			rand.Read(buf)
			if id := "cl-" + hex.EncodeToString(buf); !taken(id) {
				return id
			}
		}
	}
	id := slug
	for n := 2; taken(id); n++ {
		id = slug + "-" + strconv.Itoa(n)
	}
	return id
}
