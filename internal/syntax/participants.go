package syntax

import (
	"regexp"
	"strings"
)

// SequenceParticipant records a Mermaid sequenceDiagram participant or actor declaration.
type SequenceParticipant struct {
	Alias     string
	Target    string
	HasTarget bool
	Line      int
}

var sequenceParticipantDecl = regexp.MustCompile(`^(?:participant|actor)\s+([A-Za-z_][A-Za-z0-9_]*)(?:\s+as\s+(.+))?$`)

// ParseSequenceParticipants extracts participant and actor declarations from a Mermaid
// sequenceDiagram block, rejecting malformed declarations and duplicate aliases.
func ParseSequenceParticipants(mermaid string, fenceLine int) ([]SequenceParticipant, error) {
	var participants []SequenceParticipant
	seen := make(map[string]bool)
	for offset, raw := range strings.Split(mermaid, "\n") {
		text := strings.TrimSpace(raw)
		if text == "" || strings.HasPrefix(text, "%%") {
			continue
		}
		if !isParticipantLine(text) {
			continue
		}
		line := Line{Text: text, Number: fenceLine + offset + 1}
		match := sequenceParticipantDecl.FindStringSubmatch(text)
		if match == nil {
			return nil, line.Errorf("malformed sequence participant declaration %q", text)
		}
		alias := match[1]
		if seen[alias] {
			return nil, line.Errorf("duplicate sequence participant alias %q", alias)
		}
		seen[alias] = true
		p := SequenceParticipant{Alias: alias, Line: line.Number}
		if match[2] != "" {
			target := strings.TrimSpace(match[2])
			if target == "" {
				return nil, line.Errorf("malformed sequence participant target %q", text)
			}
			p.Target, p.HasTarget = target, true
		}
		participants = append(participants, p)
	}
	return participants, nil
}

func attachSequenceParticipants(entry map[string]any, line Line) error {
	participants, err := ParseSequenceParticipants(line.Body, line.Number)
	if err != nil || len(participants) == 0 {
		return err
	}
	items := make([]map[string]any, 0, len(participants))
	for _, p := range participants {
		var target any
		if p.HasTarget {
			target = p.Target
		}
		items = append(items, map[string]any{"alias": p.Alias, "target": target})
	}
	entry["participants"] = items
	return nil
}

func isParticipantLine(text string) bool {
	return text == "participant" || text == "actor" ||
		strings.HasPrefix(text, "participant ") || strings.HasPrefix(text, "actor ")
}
