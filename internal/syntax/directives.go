package syntax

import (
	"fmt"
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

func ReadDirectives(model *DocumentAST, section Section, kind string) error {
	seen := make(map[string]bool)
	for _, line := range section.Lines {
		if line.Fence != "" || !strings.HasPrefix(line.Text, "- ") {
			return line.Errorf("expected a %s directive", kind)
		}
		var err error
		switch kind {
		case "permissions":
			err = ReadPermission(&model.Permissions, line)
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
		return section.Heading.Errorf("expected a failure stage")
	}
	return nil
}

func Directive(line Line) (string, string, bool) {
	key, value, ok := strings.Cut(strings.TrimPrefix(line.Text, "- "), ":")
	return strings.ToLower(strings.TrimSpace(key)), UnwrapCode(value), ok
}

func Capabilities(value string) ([]string, bool) {
	var result []string
	for _, cap := range strings.Split(value, ",") {
		cap = UnwrapCode(cap)
		if !slices.Contains([]string{"pure", "alloc", "io", "clock", "rng", "async", "fs", "http", "db", "net", "proc"}, cap) {
			return nil, false
		}
		result = append(result, cap)
	}
	return result, true
}

func ReadPermission(permissions *PermissionAST, line Line) error {
	key, value, ok := Directive(line)
	caps, valid := Capabilities(value)
	if !ok || !valid {
		return line.Errorf("unrecognized permission directive or capability %q", line.Text)
	}
	switch key {
	case "only", "allow":
		if permissions.Mode == "only" || (key == "only" && permissions.Mode == "allow") {
			return line.Errorf("conflicting Only and Allow permission directives")
		}
		permissions.Mode = key
		permissions.Capabilities = append(permissions.Capabilities, caps...)
	case "deny":
		if permissions.Mode == "unspecified" {
			permissions.Mode = "deny"
		}
		permissions.Denied = append(permissions.Denied, caps...)
	default:
		return line.Errorf("unknown permission directive %q", key)
	}
	return nil
}

func coreOptions(model *DocumentAST, line Line, kind string, seen map[string]bool) error {
	key, value, ok := Directive(line)
	if !ok || value == "" || seen[key] {
		return line.Errorf("malformed or duplicate %s directive %q", kind, line.Text)
	}
	seen[key] = true
	if kind == "limits" {
		if key != "overflow" || !slices.Contains([]string{"checked", "unbounded", "bv"}, value) {
			return line.Errorf("unrecognized Core limits directive %q", line.Text)
		}
		model.Limits.Overflow = value
		return nil
	}
	if key != "stage" && key != "contains" {
		return line.Errorf("unrecognized failure directive %q", key)
	}
	if key == "stage" && !slices.Contains([]string{"parse", "dependencies", "check", "capabilities", "export", "proof", "budget", "scenario", "simulate", "vacuity", "coverage", "mutation"}, value) {
		return line.Errorf("unknown verification stage %q", value)
	}
	if model.ExpectFailure == nil {
		model.ExpectFailure = make(map[string]string)
	}
	model.ExpectFailure[key] = value
	return nil
}

func coreDeclarations(model *DocumentAST, line Line, kind string, seen map[string]bool) error {
	if kind == "constants" {
		parts := constantPattern.FindStringSubmatch(line.Text)
		if parts == nil || parts[1] == "result" || seen[parts[1]] {
			return line.Errorf("malformed, reserved, or duplicate constant %q", line.Text)
		}
		seen[parts[1]] = true
		model.Constants = append(model.Constants, ConstantAST{Name: parts[1], Raw: parts[2], Line: line.Number})
		return nil
	}
	parts := coreInvariant.FindStringSubmatch(line.Text)
	if parts == nil || !coreIdentifier.MatchString(parts[1]) {
		return line.Errorf("malformed invariant %q", line.Text)
	}
	if err := CheckExpr(line, parts[2], false); err != nil {
		return err
	}
	model.Invariants = append(model.Invariants, map[string]any{"type_name": parts[1], "expression": parts[2], "line": line.Number})
	return nil
}

func coreDependency(model *DocumentAST, line Line, kind string, seen map[string]bool) error {
	switch kind {
	case "imports":
		parts := coreImport.FindStringSubmatch(line.Text)
		if parts == nil || !SafePath(parts[2], true) {
			return line.Errorf("malformed or unsafe import %q", line.Text)
		}
		entry := map[string]any{"path": parts[2], "line": line.Number}
		if parts[1] != "" {
			entry["alias"] = parts[1]
		}
		if parts[3] != "" {
			caps, ok := Capabilities(parts[3])
			if !ok {
				return line.Errorf("invalid import capability list")
			}
			entry["allow"] = caps
		}
		model.Imports = append(model.Imports, entry)
	case "bindings":
		parts := coreBinding.FindStringSubmatch(line.Text)
		if parts == nil || seen[parts[1]] {
			return line.Errorf("malformed or duplicate interface binding %q", line.Text)
		}
		seen[parts[1]] = true
		model.Bindings = append(model.Bindings, map[string]any{"interface": parts[1], "implementation": parts[2], "line": line.Number})
	case "implements":
		parts := coreImplements.FindStringSubmatch(line.Text)
		if parts == nil {
			return line.Errorf("malformed implementation declaration %q", line.Text)
		}
		entry := map[string]any{"interface": parts[2], "line": line.Number}
		if parts[1] != "" {
			entry["target"] = parts[1]
		}
		model.Implements = append(model.Implements, entry)
	}
	return nil
}

func ReadDiagram(model *DocumentAST, section Section, kind, name string) error {
	entry := make(map[string]any)
	if kind == "sequence" {
		_, label, _ := strings.Cut(name, ":")
		entry["label"] = strings.TrimSpace(label)
	}
	for _, line := range section.Lines {
		if line.Fence == "mermaid" && entry["mermaid"] == nil {
			if err := readDiagramFence(entry, line, kind); err != nil {
				return err
			}
			continue
		}
		if err := readDiagramDirective(entry, section, line, kind); err != nil {
			return err
		}
	}
	if entry["mermaid"] == nil {
		return section.Heading.Errorf("missing Mermaid block for %s", kind)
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

func readDiagramFence(entry map[string]any, line Line, kind string) error {
	if !coreDiagramHeader(kind, line.Body) {
		return line.Errorf("invalid Mermaid header for %s", kind)
	}
	if kind == "sequence" {
		if err := attachSequenceParticipants(entry, line); err != nil {
			return err
		}
	}
	entry["mermaid"] = line.Body
	return nil
}

func readDiagramDirective(entry map[string]any, section Section, line Line, kind string) error {
	if !strings.HasPrefix(line.Text, "- ") {
		return line.Errorf("expected a Mermaid block or diagram directive")
	}
	key, value, ok := Directive(line)
	if !ok || value == "" {
		return line.Errorf("expected a Mermaid block or diagram directive")
	}
	if err := coreDiagramOption(entry, key, value, kind, strings.HasPrefix(section.Heading.Text, "#### ")); err != nil {
		return line.Errorf("%v", err)
	}
	return nil
}

func coreDiagramHeader(kind, body string) bool {
	header, _, _ := strings.Cut(strings.TrimSpace(body), "\n")
	switch kind {
	case "state machine":
		return strings.TrimSpace(header) == "stateDiagram-v2"
	case "sequence":
		return strings.TrimSpace(header) == "sequenceDiagram"
	default:
		parts := strings.Fields(header)
		return len(parts) == 2 && parts[0] == "flowchart" && slices.Contains([]string{"LR", "RL", "TB", "TD", "BT"}, parts[1])
	}
}

func coreDiagramOption(entry map[string]any, key, value, kind string, nested bool) error {
	if kind == "state machine" {
		fields := map[string]string{"verify": "target_method"}
		if nested {
			fields = map[string]string{"terminal check": "terminal_check", "accepted": "accepted_variant", "rejected": "rejected_variant"}
		}
		if field := fields[key]; field != "" && entry[field] == nil && coreIdentifier.MatchString(value) {
			entry[field] = value
			return nil
		}
	}
	if kind == "sequence" && key == "seed" && entry["seed"] == nil {
		seed, err := strconv.ParseUint(value, 10, 64)
		if err == nil {
			entry["seed"] = seed
			return nil
		}
	}
	return fmt.Errorf("invalid or duplicate diagram directive %q", key)
}
