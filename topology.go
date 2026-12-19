package storeypole

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/bradwestness/storeypole/internal/syntax"
)

type topologyPair struct {
	from, to string
}

var topologyEdge = regexp.MustCompile(`^([A-Za-z0-9_/-]+)\s*-->\|([^|]+)\|\s*([A-Za-z0-9_/-]+)$`)

func (w *dependencyWorkspace) checkTopologyAndCycles(report *Report) *Diagnostic {
	if d := w.checkImportCycles(); d != nil {
		return d
	}
	for _, path := range w.selected {
		if w.satisfiedNegative[path] {
			continue
		}
		file := w.files[path]
		if file.spec.dependencies.topology != "" {
			if err := w.checkTopology(file); err != nil {
				d := dependencyDiagnostic(path, file.spec.dependencies.topologyLine, err.Error())
				if file.spec.expectFailure.matches(d) {
					w.satisfiedNegative[path] = true
					report.Summary.Specs++
					continue
				}
				return d
			}
		}
	}
	return nil
}

func (w *dependencyWorkspace) checkImportCycles() *Diagnostic {
	visited := make(map[string]bool)
	var visit func(string, []string) *Diagnostic
	visit = func(path string, active []string) *Diagnostic {
		if visited[path] {
			return nil
		}
		active = append(active, path)
		for _, link := range w.cycleEdges(path) {
			if slices.Contains(active, link.target) {
				return cycleDiagnostic(path, link)
			}
			if d := visit(link.target, active); d != nil {
				return d
			}
		}
		visited[path] = true
		return nil
	}
	for _, path := range w.selected {
		if d := visit(path, nil); d != nil {
			return d
		}
	}
	return nil
}

func (w *dependencyWorkspace) cycleEdges(path string) []dependencyEdge {
	edges := slices.Clone(w.importGraph[path])
	targets := make([]string, 0, len(w.goImports[path]))
	for target := range w.goImports[path] {
		targets = append(targets, target.spec)
	}
	slices.Sort(targets)
	for _, target := range slices.Compact(targets) {
		edges = append(edges, dependencyEdge{target: target})
	}
	return edges
}

func cycleDiagnostic(path string, edge dependencyEdge) *Diagnostic {
	if edge.line == 0 {
		return dependencyDiagnostic(path, 0, fmt.Sprintf("cyclic Go dependency through %s", display(edge.target)))
	}
	return dependencyDiagnostic(path, edge.line, fmt.Sprintf("cyclic import of %s", display(edge.target)))
}

func (w *dependencyWorkspace) checkTopology(file specFile) error {
	declared := make(map[topologyPair]capabilitySet)
	for _, raw := range strings.Split(file.spec.dependencies.topology, "\n")[1:] {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		parts := topologyEdge.FindStringSubmatch(line)
		if parts == nil {
			return fmt.Errorf("invalid topology edge %q", line)
		}
		pair := topologyPair{parts[1], parts[3]}
		names, valid := syntax.Capabilities(parts[2])
		if _, exists := declared[pair]; exists || !valid {
			return fmt.Errorf("invalid or duplicate topology edge %q", line)
		}
		declared[pair] = capabilities(names)
	}
	actual := make(map[topologyPair]capabilitySet)
	w.collectTopology(file.path, file.spec.name, actual, make(map[string]bool))
	for _, pair := range sortedTopologyKeys(actual) {
		caps, found := declared[pair]
		if !found || caps != actual[pair] {
			return fmt.Errorf("topology must declare %s -->|%s| %s", pair.from, actual[pair], pair.to)
		}
	}
	for _, pair := range sortedTopologyKeys(declared) {
		if _, found := actual[pair]; !found {
			return fmt.Errorf("topology declares an undeclared dependency from %s to %s", pair.from, pair.to)
		}
	}
	return nil
}

func sortedTopologyKeys(edges map[topologyPair]capabilitySet) []topologyPair {
	keys := make([]topologyPair, 0, len(edges))
	for pair := range edges {
		keys = append(keys, pair)
	}
	slices.SortFunc(keys, func(a, b topologyPair) int {
		if n := strings.Compare(a.from, b.from); n != 0 {
			return n
		}
		return strings.Compare(a.to, b.to)
	})
	return keys
}

func (w *dependencyWorkspace) collectTopology(path, title string, edges map[topologyPair]capabilitySet, seen map[string]bool) {
	if seen[path] {
		return
	}
	seen[path] = true
	for _, link := range w.importGraph[path] {
		edges[topologyPair{title, link.name}] = link.caps
		w.collectTopology(link.target, link.name, edges, seen)
	}
}

func isWithin(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}
