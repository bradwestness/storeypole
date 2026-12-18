package storeypole

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	coreInvariant  = regexp.MustCompile("^- `([^`]+)`:\\s*`([^`]+)`$")
	coreImplements = regexp.MustCompile("^- (?:`([^`]+)`\\s*:\\s*)?`([^`]+)`$")
	coreBinding    = regexp.MustCompile("^- `([^`]+)`\\s*=\\s*`([^`]+)`$")
	coreImport     = regexp.MustCompile("^- (?:`([^`]+)` from )?`([^`]+)`(?: \\(allow:\\s*`([^`]+)`\\))?$")
)

func coreDirectives(model *DocumentAST, section coreSection, kind string) error {
	seen := make(map[string]bool)
	for _, line := range section.lines {
		if line.fence != "" || !strings.HasPrefix(line.text, "- ") {
			return line.errorf("expected a %s directive", kind)
		}
		var err error
		switch kind {
		case "permissions":
			err = corePermission(&model.Permissions, line)
		case "limits", "expect failure":
			err = coreOptions(model, line, kind, seen)
		case "constants", "invariants":
			err = coreDeclarations(model, line, kind, seen)
		default:
			err = coreDependency(model, line, kind, seen)
		}
		if err != nil {
			return err
		}
	}
	if kind == "expect failure" && model.ExpectFailure["stage"] == "" {
		return section.heading.errorf("expected a failure stage")
	}
	return nil
}

func coreKeyValue(line coreLine) (string, string, bool) {
	key, value, ok := strings.Cut(strings.TrimPrefix(line.text, "- "), ":")
	return strings.ToLower(strings.TrimSpace(key)), backtickValue(value), ok
}

func coreCaps(value string) ([]string, bool) {
	var result []string
	for _, cap := range strings.Split(value, ",") {
		cap = backtickValue(cap)
		if !slices.Contains([]string{"pure", "alloc", "io", "clock", "rng", "async", "fs", "http", "db", "net"}, cap) {
			return nil, false
		}
		result = append(result, cap)
	}
	return result, true
}

func corePermission(permissions *PermissionAST, line coreLine) error {
	key, value, ok := coreKeyValue(line)
	caps, valid := coreCaps(value)
	if !ok || !valid {
		return line.errorf("unrecognized permission directive or capability %q", line.text)
	}
	switch key {
	case "only", "allow":
		if permissions.Mode == "only" || (key == "only" && permissions.Mode == "allow") {
			return line.errorf("conflicting Only and Allow permission directives")
		}
		permissions.Mode = key
		permissions.Capabilities = append(permissions.Capabilities, caps...)
	case "deny":
		if permissions.Mode == "unspecified" {
			permissions.Mode = "deny"
		}
		permissions.Denied = append(permissions.Denied, caps...)
	default:
		return line.errorf("unknown permission directive %q", key)
	}
	return nil
}

func coreOptions(model *DocumentAST, line coreLine, kind string, seen map[string]bool) error {
	key, value, ok := coreKeyValue(line)
	if !ok || value == "" || seen[key] {
		return line.errorf("malformed or duplicate %s directive %q", kind, line.text)
	}
	seen[key] = true
	if kind == "limits" {
		if key != "overflow" || !slices.Contains([]string{"checked", "unbounded", "bv"}, value) {
			return line.errorf("unrecognized Core limits directive %q", line.text)
		}
		model.Limits.Overflow = value
		return nil
	}
	if key != "stage" && key != "contains" {
		return line.errorf("unrecognized failure directive %q", key)
	}
	if key == "stage" && !slices.Contains([]string{"parse", "dependencies", "check", "capabilities", "export", "proof", "budget", "scenario", "simulate", "coverage", "mutation"}, value) {
		return line.errorf("unknown verification stage %q", value)
	}
	if model.ExpectFailure == nil {
		model.ExpectFailure = make(map[string]string)
	}
	model.ExpectFailure[key] = value
	return nil
}

func coreDeclarations(model *DocumentAST, line coreLine, kind string, seen map[string]bool) error {
	if kind == "constants" {
		parts := constantPattern.FindStringSubmatch(line.text)
		if parts == nil || parts[1] == "result" || seen[parts[1]] {
			return line.errorf("malformed, reserved, or duplicate constant %q", line.text)
		}
		seen[parts[1]] = true
		model.Constants = append(model.Constants, ConstantAST{Name: parts[1], Raw: parts[2], Line: line.line})
		return nil
	}
	parts := coreInvariant.FindStringSubmatch(line.text)
	if parts == nil {
		return line.errorf("malformed invariant %q", line.text)
	}
	model.Invariants = append(model.Invariants, map[string]any{"type_name": parts[1], "expression": parts[2], "line": line.line})
	return nil
}

func coreDependency(model *DocumentAST, line coreLine, kind string, seen map[string]bool) error {
	switch kind {
	case "imports":
		parts := coreImport.FindStringSubmatch(line.text)
		if parts == nil || !corePath(parts[2], true) {
			return line.errorf("malformed or unsafe import %q", line.text)
		}
		entry := map[string]any{"path": parts[2], "line": line.line}
		if parts[1] != "" {
			entry["alias"] = parts[1]
		}
		if parts[3] != "" {
			caps, ok := coreCaps(parts[3])
			if !ok {
				return line.errorf("invalid import capability list")
			}
			entry["allow"] = caps
		}
		model.Imports = append(model.Imports, entry)
	case "bindings":
		parts := coreBinding.FindStringSubmatch(line.text)
		if parts == nil || seen[parts[1]] {
			return line.errorf("malformed or duplicate interface binding %q", line.text)
		}
		seen[parts[1]] = true
		model.Bindings = append(model.Bindings, map[string]any{"interface": parts[1], "implementation": parts[2], "line": line.line})
	case "implements":
		parts := coreImplements.FindStringSubmatch(line.text)
		if parts == nil {
			return line.errorf("malformed implementation declaration %q", line.text)
		}
		entry := map[string]any{"interface": parts[2], "line": line.line}
		if parts[1] != "" {
			entry["target"] = parts[1]
		}
		model.Implements = append(model.Implements, entry)
	}
	return nil
}

func coreDiagram(model *DocumentAST, section coreSection, kind, name string) error {
	entry := make(map[string]any)
	if kind == "sequence" {
		_, label, _ := strings.Cut(name, ":")
		entry["label"] = strings.TrimSpace(label)
	}
	for _, line := range section.lines {
		if line.fence == "mermaid" && entry["mermaid"] == nil {
			entry["mermaid"] = line.body
			continue
		}
		key, value, ok := coreKeyValue(line)
		if !ok || value == "" {
			return line.errorf("expected a Mermaid block or diagram directive")
		}
		if err := coreDiagramOption(entry, key, value, kind); err != nil {
			return line.errorf("%s", err.Error())
		}
	}
	if entry["mermaid"] == nil {
		return section.heading.errorf("missing Mermaid block for %s", kind)
	}
	switch kind {
	case "state machine":
		model.StateMachines = append(model.StateMachines, entry)
	case "sequence":
		model.Sequences = append(model.Sequences, entry)
	case "topology":
		model.Topology = entry["mermaid"].(string)
	}
	return nil
}

func coreDiagramOption(entry map[string]any, key, value, kind string) error {
	if kind == "state machine" {
		if field := map[string]string{"verify": "target_method", "terminal check": "terminal_check", "accepted": "accepted_variant", "rejected": "rejected_variant"}[key]; field != "" {
			entry[field] = value
			return nil
		}
	}
	if kind == "sequence" && key == "seed" {
		seed, err := strconv.ParseUint(value, 10, 64)
		if err == nil {
			entry["seed"] = seed
			return nil
		}
	}
	return coreLine{}.errorf("unknown diagram directive %q", key)
}
