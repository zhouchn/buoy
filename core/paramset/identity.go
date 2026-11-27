package paramset

import "github.com/morn/buoy/core/config"

// Identity is who connects: a client ID and a user name, each of which may
// read parameters ({{params.sn}}-buoy). The fields are named as in an
// environment's connect (spec §7.11「共用一份连接参数结构」). The password is
// never here: it is kept by key apart from everything that is shown or
// shared (spec §7.12).
type Identity struct {
	ClientID string `yaml:"clientId,omitempty"`
	Username string `yaml:"username,omitempty"`
}

// Layer is where an identity field's value came from.
type Layer int

const (
	FromNone   Layer = iota // nothing gave it
	FromEnv                 // the environment's connect
	FromSet                 // the set, on every environment
	FromSetEnv              // the set, on this environment
)

// Who is the identity a cell connects as, before its templates are
// rendered, and where each part came from.
type Who struct {
	ClientID     string
	ClientIDFrom Layer
	Username     string
	UsernameFrom Layer
	// PasswordKey is the key of the password that goes with Username: the
	// one kept for the layer that gave it. "" when anonymous.
	//
	// 密码跟着用户名走，不单独分层：参数集换了用户名、密码却落回环境那一层
	// 的，就是拿 A 的密码登 B。
	PasswordKey string
}

// EnvPasswordKey is the key of the password that goes with environment
// envID's user name.
func EnvPasswordKey(envID string) string { return "env/" + envID }

// SetPasswordKey is the key of the password that goes with set setID's user
// name on every environment.
func SetPasswordKey(setID string) string { return "set/" + setID }

// SetEnvPasswordKey is the key of the password that goes with set setID's
// user name on environment envID.
func SetEnvPasswordKey(setID, envID string) string { return "set/" + setID + "/" + envID }

// ConnPasswordKey is the key of the password that goes with a connection
// saved on the 连接 page (config.Connection).
func ConnPasswordKey(connID string) string { return "conn/" + connID }

// Identify is who s connects as on e. Each field is taken from the highest
// layer that gives it — the environment, then the set on every environment,
// then the set on e; a layer left empty gives nothing.
//
// 受保护环境不吃「所有环境」那一层：生产身份必须在环境上或按环境点名给，不能
// 被一个顺手填的「所有环境」用户名带过去；这也让它的密码只落在钥匙串里。
func Identify(e config.Environment, s Set) Who {
	w := Who{}
	take := func(from Layer, id Identity, key string) {
		if id.ClientID != "" {
			w.ClientID, w.ClientIDFrom = id.ClientID, from
		}
		if id.Username != "" {
			w.Username, w.UsernameFrom, w.PasswordKey = id.Username, from, key
		}
	}
	take(FromEnv, Identity{ClientID: e.Connect.ClientID, Username: e.Connect.Username}, EnvPasswordKey(e.ID))
	if !e.Protected {
		take(FromSet, s.Connect, SetPasswordKey(s.ID))
	}
	take(FromSetEnv, s.ConnectByEnv[e.ID], SetEnvPasswordKey(s.ID, e.ID))
	return w
}
