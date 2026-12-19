package app

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/fsx"
)

const (
	dockerTOMLExtension     = ".toml"
	dockerTOMLRefusal       = "Docker pin target must be an existing regular file"
	dockerTOMLNoImageFormat = "no TOML image string at %s"
	dockerTOMLChanged       = "Docker pin target changed while preparing edits"
)

func prepareDockerEdits(path string, edits []config.Edit) (func() error, error) {
	if !strings.EqualFold(filepath.Ext(path), dockerTOMLExtension) {
		prepared, err := config.PrepareKeys(path, edits)
		if err != nil {
			return nil, err
		}
		return prepared.Commit, nil
	}
	// The general config writer refuses TOML structural edits. A pin only
	// replaces one existing string token, leaving comments and key spelling intact.
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New(dockerTOMLRefusal)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	after, err := pinDockerTOML(before, edits)
	if err != nil {
		return nil, err
	}
	return func() error {
		current, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.Equal(current, before) {
			return errors.New(dockerTOMLChanged)
		}
		if err := fsx.WriteFileAtomic(path+config.BackupSuffix, before, info.Mode().Perm()); err != nil {
			return err
		}
		return fsx.WriteFileAtomic(path, after, info.Mode().Perm())
	}, nil
}

func pinDockerTOML(data []byte, edits []config.Edit) ([]byte, error) {
	var parser unstable.Parser
	parser.Reset(data)
	var table []string
	var out bytes.Buffer
	offset := 0
	remaining := slices.Clone(edits)
	var replace func(*unstable.Node, []string)
	replace = func(pair *unstable.Node, parent []string) {
		keys := slices.Concat(parent, dockerTOMLKeys(pair))
		value := pair.Value()
		switch value.Kind {
		case unstable.InlineTable:
			for children := value.Children(); children.Next(); {
				replace(children.Node(), keys)
			}
		case unstable.String:
			for i, edit := range remaining {
				if !slices.EqualFunc(keys, edit.KeyPath, strings.EqualFold) {
					continue
				}
				start := int(value.Raw.Offset)
				out.Write(data[offset:start])
				out.WriteString(strconv.Quote(edit.Value.(string)))
				offset = start + int(value.Raw.Length)
				remaining = slices.Delete(remaining, i, i+1)
				return
			}
		}
	}
	for parser.NextExpression() {
		expr := parser.Expression()
		switch expr.Kind {
		case unstable.Table, unstable.ArrayTable:
			table = dockerTOMLKeys(expr)
		case unstable.KeyValue:
			replace(expr, table)
		}
	}
	if err := parser.Error(); err != nil {
		return nil, err
	}
	if len(remaining) != 0 {
		return nil, fmt.Errorf(dockerTOMLNoImageFormat, strings.Join(remaining[0].KeyPath, dockerKeySeparator))
	}
	out.Write(data[offset:])
	var validate map[string]any
	if err := toml.Unmarshal(out.Bytes(), &validate); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func dockerTOMLKeys(node *unstable.Node) []string {
	var keys []string
	for it := node.Key(); it.Next(); {
		keys = append(keys, string(it.Node().Data))
	}
	return keys
}
