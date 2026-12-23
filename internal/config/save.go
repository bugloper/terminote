package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Set changes one setting, such as "editor.vim", in the file at path and
// returns the resulting configuration. Comments and other settings are kept.
// The file is replaced only if the result is valid.
func Set(path, key, value string) (Config, error) {
	body, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Config{}, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, HeadComment: strings.TrimSpace(string(body)),
			Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	node := doc.Content[0]
	for _, part := range strings.Split(key, ".") {
		if node.Kind != yaml.MappingNode { // for example "editor:" with nothing after it
			*node = yaml.Node{Kind: yaml.MappingNode}
		}
		node = child(node, part)
	}
	node.Kind, node.Tag, node.Style, node.Value, node.Content = yaml.ScalarNode, "", 0, value, nil

	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := errors.Join(enc.Encode(&doc), enc.Close()); err != nil {
		return Config{}, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return Config{}, err
	}
	// Write next to the file, check the result, then swap it in atomically.
	tmp, err := os.CreateTemp(filepath.Dir(path), "config-*.yaml")
	if err != nil {
		return Config{}, err
	}
	_, err = tmp.Write(out.Bytes())
	err = errors.Join(err, tmp.Sync(), tmp.Close())
	var cfg Config
	if err == nil {
		cfg, err = Load(tmp.Name(), true)
	}
	if err == nil {
		target := path
		if real, linkErr := filepath.EvalSymlinks(path); linkErr == nil {
			target = real // keep a symlinked dotfile a symlink
		}
		err = os.Rename(tmp.Name(), target)
	}
	if err != nil {
		return Config{}, errors.Join(err, os.Remove(tmp.Name()))
	}
	cfg.path = path
	return cfg, nil
}

func child(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	v := &yaml.Node{Kind: yaml.ScalarNode}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, v)
	return v
}
