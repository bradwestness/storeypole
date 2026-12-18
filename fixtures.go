package storeypole

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
)

type fixtureReader func(string) ([]byte, error)

func readGoSpec(path string) (specification, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return specification{}, err
	}
	defer func() { _ = root.Close() }()
	input, err := root.Open(filepath.Base(path))
	if err != nil {
		return specification{}, err
	}
	defer func() { _ = input.Close() }()
	cache := make(map[string][]byte)
	return parseGoSpec(input, func(name string) ([]byte, error) {
		if data, found := cache[name]; found {
			return data, nil
		}
		info, err := root.Stat(name)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("expected a regular fixture file")
		}
		data, err := root.ReadFile(name)
		if err == nil {
			cache[name] = data
		}
		return data, err
	})
}

func fixturePath(cell string) (string, bool) {
	if text, ok := syntax.Code(cell); ok {
		cell = text
	}
	return syntax.FileReference(cell)
}

func (d *document) exampleLiteral(cell, typ string) (string, error) {
	if name, fixture := fixturePath(cell); fixture {
		if !syntax.SafePath(name, false) {
			return "", d.errorf("unsafe @file fixture path %q", name)
		}
		if typ != "string" && typ != "[]byte" {
			return "", d.errorf("@file fixture requires a string or bytes example column")
		}
		if d.fixtures == nil {
			return "", d.errorf("@file fixture requires a specification file path")
		}
		data, err := d.fixtures(filepath.FromSlash(strings.ReplaceAll(name, "\\", "/")))
		if err != nil {
			return "", d.errorf("read @file fixture %q: %v", name, err)
		}
		if typ == "[]byte" {
			return bytesGoLiteral(string(data)), nil
		}
		return strconv.Quote(string(data)), nil
	}
	value, valid := goLiteral(cell, typ)
	if !valid {
		return "", d.errorf("invalid %s example value %q", typ, cell)
	}
	return value, nil
}

func parseGoSpec(r io.Reader, fixtures fixtureReader) (specification, error) {
	doc, err := readDocument(r)
	if err != nil {
		return specification{}, err
	}
	doc.fixtures = fixtures
	return doc.behavior()
}
