package creds

import (
	"fmt"
	"os"

	goyaml "github.com/goccy/go-yaml"
)

func msgFileNotFound(alias string) string {
	return fmt.Sprintf("凭证文件里没有别名 %q", alias)
}

// fileStore resolves credentials from a YAML file mapping alias to
// {username, password}.
type fileStore struct {
	entries map[string]Credential
}

// NewFileStore loads a credential file and returns a Store that resolves
// aliases from it. The YAML file maps each alias to an object with
// "username" and "password" fields.
func NewFileStore(path string) (Store, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("凭证文件 %q 读取失败: %w", path, err)
	}

	var raw map[string]struct {
		Username string `yaml:"username"`
		Password string `yaml:"password"`
	}
	if err := goyaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("凭证文件 %q 解析失败: %w", path, err)
	}

	entries := make(map[string]Credential, len(raw))
	for alias, v := range raw {
		entries[alias] = Credential{Username: v.Username, Password: v.Password}
	}
	return &fileStore{entries: entries}, nil
}

func (s *fileStore) Name() string { return "file" }

func (s *fileStore) Resolve(alias string) (Credential, error) {
	cred, ok := s.entries[alias]
	if !ok {
		return Credential{}, fmt.Errorf("%s: %w", msgFileNotFound(alias), ErrMiss)
	}
	return cred, nil
}
