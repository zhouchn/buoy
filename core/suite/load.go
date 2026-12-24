package suite

import (
	"errors"
	"os"

	goyaml "github.com/goccy/go-yaml"
)

// Load reads a YAML suite file and validates every case.
func Load(path string) (*Suite, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New(msgLoadRead(path, err))
	}
	return parse(path, data)
}

// parse is the suite data, the content of path, holds; every case validated.
func parse(path string, data []byte) (*Suite, error) {
	s := Suite{Path: path, Source: data}
	if err := goyaml.Unmarshal(data, &s); err != nil {
		return nil, errors.New(msgLoadParse(path, err))
	}
	for _, c := range s.Cases {
		if err := c.Validate(); err != nil {
			return nil, errors.New(msgLoadValidate(path, c.ID, err))
		}
	}
	return &s, nil
}
