package storeypole

import (
	"encoding/hex"
	"fmt"
	"go/constant"
	"path"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
	"golang.org/x/tools/go/ssa"
)

// The Go database boundary uses a dedicated os.Root and hex-encoded keys.
// The filesystem capability and database capability address distinct roots.
func storageRootCapability(path ssa.Value) capabilitySet {
	if value, ok := path.(*ssa.Const); ok && value.Value != nil && value.Value.Kind() == constant.String {
		switch constant.StringVal(value.Value) {
		case ".":
			return capFS
		case "db":
			return capDB
		}
	}
	return capFS | capDB
}

func fileReceiverCapability(value ssa.Value) capabilitySet {
	extract, ok := value.(*ssa.Extract)
	if !ok || extract.Index != 0 {
		return capFS | capDB
	}
	call, ok := extract.Tuple.(*ssa.Call)
	if !ok {
		return capFS | capDB
	}
	callee := call.Common().StaticCallee()
	if callee == nil || callee.Pkg == nil || callee.Pkg.Pkg.Path() != "os" || callee.Name() != "OpenRoot" ||
		len(call.Common().Args) != 1 {
		return capFS | capDB
	}
	return storageRootCapability(call.Common().Args[0])
}

func (h *virtualHost) storage(root *concreteFSRoot, raw string) (map[string]string, string, error) {
	if root.capability == capDB {
		key, err := decodeDBKey(raw)
		if err != nil {
			return nil, "", err
		}
		return h.db, key, nil
	}
	if !syntax.SafePath(raw, false) {
		return nil, "", fmt.Errorf("virtual filesystem path must stay inside its root")
	}
	return h.fs, path.Clean(raw), nil
}

func decodeDBKey(file string) (string, error) {
	normalized, ok := strings.CutPrefix(file, "k")
	if ok {
		file = normalized
	}
	if len(file) == 0 && !ok {
		return "", fmt.Errorf("empty database filename")
	}
	value, err := hex.DecodeString(file)
	if err != nil {
		return "", fmt.Errorf("database filename must be a hex-encoded key")
	}
	return string(value), nil
}
